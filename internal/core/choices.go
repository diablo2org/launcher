package core

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/diablo2org/launcher/internal/install"
	"github.com/diablo2org/launcher/internal/launch"
	"github.com/diablo2org/launcher/internal/settings"
	"github.com/diablo2org/launcher/internal/spec"
	"github.com/diablo2org/launcher/internal/store"
)

// CustomVersion is the component "version" for the player's own files: a
// maphack build they're testing, say. The launcher doesn't install, update,
// repair or remove anything that component could hold. It isn't supported by
// the server; the launcher says so when it's chosen.
const CustomVersion = "custom"

// Choices is what the player has picked for a server.
type Choices struct {
	Channel    string            `json:"channel"`
	Components map[string]string `json:"components"`
	Instances  int               `json:"instances"`
	SplitD2GL  bool              `json:"splitD2gl"`

	D2GLMainResolution   string   `json:"d2glMainResolution"`
	D2GLLoaderResolution string   `json:"d2glLoaderResolution"`
	D2GLResolutions      []string `json:"d2glResolutions"`
}

// Choices returns the player's current picks, with defaults filled in.
func (m *Manager) Choices(ctx context.Context, id string) (Choices, error) {
	p, err := m.Profile(ctx, id)
	if err != nil {
		return Choices{}, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	srv := m.state.Server(id)
	channel := srv.Channel
	if channel == "" {
		channel = p.Channels[0].ID
	}

	return Choices{
		Channel:    channel,
		Components: enabled(p, srv, m.preferD2GL),
		Instances:  instances(p, srv),
		SplitD2GL:  srv.SplitD2GL,

		D2GLMainResolution:   srv.D2GLMainResolution,
		D2GLLoaderResolution: srv.D2GLLoaderResolution,
		D2GLResolutions:      D2GLResolutions,
	}, nil
}

// SetChannel switches release channel.
func (m *Manager) SetChannel(ctx context.Context, id, channel string) error {
	p, err := m.Profile(ctx, id)
	if err != nil {
		return err
	}

	for _, c := range p.Channels {
		if c.ID == channel {
			m.mu.Lock()
			defer m.mu.Unlock()
			m.state.Server(id).Channel = channel
			return m.save()
		}
	}

	return fmt.Errorf("unknown channel %q", channel)
}

// SetComponent turns a component on at a version, on with the player's own
// files (CustomVersion), or off with "". Takes effect on the next update.
func (m *Manager) SetComponent(ctx context.Context, id, comp, version string) error {
	p, err := m.Profile(ctx, id)
	if err != nil {
		return err
	}

	if err := canChoose(p, comp, version); err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	srv := m.state.Server(id)
	choose(p, srv.Components, comp, version)
	m.dropDue(p, srv)

	return m.save()
}

// canChoose checks that comp can be set to version.
func canChoose(p *spec.Profile, comp, version string) error {
	c := component(p, comp)
	switch {
	case c == nil:
		return fmt.Errorf("unknown component %q", comp)
	case version == "" && c.Required:
		return fmt.Errorf("%s is required by %s and can't be turned off", c.Name, p.Name)
	case version == "" || version == CustomVersion:
		return nil
	}

	_, err := componentManifestURL(p, comp, version)
	return err
}

// choose sets comp to version in chosen, the player's saved choices, and
// turns off what that conflicts with.
func choose(p *spec.Profile, chosen map[string]string, comp, version string) {
	chosen[comp] = version
	turnOffConflicts(p, chosen, comp, version)
}

// instances is how many boxes to start: the player's choice, or the profile's
// limit when it's now lower than what they chose.
func instances(p *spec.Profile, srv *store.Server) int {
	max := p.Launch.InstanceLimit()
	if srv.Instances > max {
		return max
	}
	return srv.Instances
}

// SetInstances sets how many boxes to start.
func (m *Manager) SetInstances(ctx context.Context, id string, n int, splitD2GL bool) error {
	p, err := m.Profile(ctx, id)
	if err != nil {
		return err
	}

	max := p.Launch.InstanceLimit()
	if n < 1 || n > max {
		return fmt.Errorf("%s allows 1 to %d boxes", p.Name, max)
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	srv := m.state.Server(id)
	srv.Instances = n
	srv.SplitD2GL = splitD2GL
	return m.save()
}

// SettingValue is one declared setting with its current value.
type SettingValue struct {
	Setting   spec.Setting `json:"setting"`
	Value     interface{}  `json:"value"`
	Available bool         `json:"available"`
	Reason    string       `json:"reason"`
}

// Settings returns every setting the server declares, with its value. File
// settings are read from the file itself, so changes made in game show up.
func (m *Manager) Settings(ctx context.Context, id string) ([]SettingValue, error) {
	p, err := m.Profile(ctx, id)
	if err != nil {
		return nil, err
	}

	dir, err := m.serverDir(id)
	if err != nil {
		return nil, err
	}

	m.mu.Lock()
	srv := m.state.Server(id)
	on := enabled(p, srv, m.preferD2GL)
	flags := map[string]bool{}
	for _, f := range srv.Flags {
		flags[f] = true
	}
	m.mu.Unlock()

	out := make([]SettingValue, 0, len(p.Settings))
	for _, s := range p.Settings {
		v := SettingValue{Setting: s, Available: true}

		switch {
		case s.Component != "" && on[s.Component] == "":
			v.Available = false
			v.Reason = "Turn on " + componentName(p, s.Component) + " to change this."
		case s.Target.Flag != "":
			v.Value = flags[s.Target.Flag]
		default:
			value, err := settings.Read(dir, s)
			switch {
			case errors.Is(err, settings.ErrFileMissing) && d2glSetting(p, s):
				// d2gl writes its ini on its first start; until then it's
				// running on its defaults, and the launcher creates the file
				// when the setting changes.
				v.Value = settings.Default(s)
			case errors.Is(err, settings.ErrFileMissing):
				v.Available = false
				v.Reason = "Install or update " + p.Name + " to change this."
			case err != nil:
				v.Available = false
				v.Reason = err.Error()
			default:
				v.Value = value
			}
		}

		out = append(out, v)
	}

	return out, nil
}

func componentName(p *spec.Profile, id string) string {
	for _, c := range p.Components {
		if c.ID == id {
			return c.Name
		}
	}

	return id
}

// SetSetting changes one setting. File settings are written straight to the
// file; flag settings are stored and passed at launch.
func (m *Manager) SetSetting(ctx context.Context, id, settingID string, value interface{}) error {
	p, err := m.Profile(ctx, id)
	if err != nil {
		return err
	}

	s := setting(p, settingID)
	if s == nil {
		return fmt.Errorf("unknown setting %q", settingID)
	}

	if s.Target.Flag == "" {
		m.mu.Lock()
		defer m.mu.Unlock()

		if err := writeFileSetting(p, install.ServerDir(m.state.BasePath, id), *s, value); err != nil {
			return err
		}
		// A choice made now wins over a recommended one still due.
		srv := m.state.Server(id)
		if _, due := srv.Due[s.ID]; !due {
			return nil
		}
		delete(srv.Due, s.ID)
		return m.save()
	}

	on, ok := value.(bool)
	if !ok {
		return fmt.Errorf("setting %q needs true or false", s.ID)
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	srv := m.state.Server(id)
	if s.Target.Flag == launch.WindowedFlag && !on && slices.Contains(srv.Flags, launch.WindowedFlag) {
		if err := clearD2GLWindowed(install.ServerDir(m.state.BasePath, id)); err != nil {
			return err
		}
	}
	flags := []string{}
	for _, f := range srv.Flags {
		if f != s.Target.Flag {
			flags = append(flags, f)
		}
	}
	if on {
		flags = append(flags, s.Target.Flag)
	}
	srv.Flags = flags

	return m.save()
}

// writeFileSetting writes a file setting, creating d2gl's file if it's one of
// its settings.
func writeFileSetting(p *spec.Profile, dir string, s spec.Setting, value interface{}) error {
	if d2glSetting(p, s) && s.Target.Format == "ini" {
		if err := ensureD2GLINI(dir, s.Target.File); err != nil {
			return err
		}
	}
	return settings.Write(dir, s, value)
}

func setting(p *spec.Profile, id string) *spec.Setting {
	for i := range p.Settings {
		if p.Settings[i].ID == id {
			return &p.Settings[i]
		}
	}
	return nil
}

func component(p *spec.Profile, id string) *spec.Component {
	for i := range p.Components {
		if p.Components[i].ID == id {
			return &p.Components[i]
		}
	}
	return nil
}

// d2glSetting reports whether s belongs to a d2gl component.
func d2glSetting(p *spec.Profile, s spec.Setting) bool {
	for _, c := range p.Components {
		if c.ID == s.Component {
			return c.Kind == "d2gl"
		}
	}
	return false
}

// turnOffConflicts turns off whatever comp, just set to version, conflicts
// with, whichever side declared the conflict. Conflicts are between the files
// the server ships, so they don't apply to Custom, where the player brings
// their own files: choosing Custom turns nothing off, and a Custom component
// stays as it is when a conflicting one is turned on.
func turnOffConflicts(p *spec.Profile, chosen map[string]string, comp, version string) {
	if version == "" || version == CustomVersion {
		return
	}
	off := func(id string) {
		if chosen[id] != CustomVersion {
			chosen[id] = ""
		}
	}
	for _, c := range p.Components {
		for _, other := range c.Conflicts {
			switch {
			case c.ID == comp:
				off(other)
			case other == comp:
				off(c.ID)
			}
		}
	}
}
