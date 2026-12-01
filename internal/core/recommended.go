package core

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"sort"

	"github.com/diablo2org/launcher/internal/settings"
	"github.com/diablo2org/launcher/internal/spec"
	"github.com/diablo2org/launcher/internal/store"
)

// Recommended is how a server's recommended settings stand for this player.
type Recommended struct {
	// InUse is set when there is nothing left to apply: everything matches,
	// is due, or is left alone.
	InUse bool `json:"inUse"`
	// Due are the labels of settings that wait for their files to be
	// installed.
	Due []string `json:"due"`
	// LeftAlone is what isn't changed, and why: components with the player's
	// own files, and settings of components that are off.
	LeftAlone []string `json:"leftAlone"`
	// TurnedOff names components that went off as what was applied conflicts
	// with them. Only set by ApplyRecommended.
	TurnedOff []string `json:"turnedOff"`
}

var errNothingRecommended = errors.New("this server doesn't recommend any settings")

// Recommended reports how a server's recommended settings stand.
func (m *Manager) Recommended(ctx context.Context, id string) (Recommended, error) {
	p, dir, dep, err := m.recommendation(ctx, id)
	if err != nil {
		return Recommended{}, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	r := p.Recommended
	srv := m.state.Server(id)
	on := enabled(p, srv, m.preferD2GL)
	out := Recommended{
		InUse:     !dep && (r.Instances == 0 || r.Instances == instances(p, srv)),
		Due:       []string{},
		LeftAlone: []string{},
		TurnedOff: []string{},
	}

	for _, c := range p.Components {
		want, named := r.Components[c.ID]
		switch {
		case !named:
		case on[c.ID] == CustomVersion:
			out.LeftAlone = append(out.LeftAlone, c.Name+" (your own files)")
		case on[c.ID] != want:
			out.InUse = false
		}
	}

	for _, s := range p.Settings {
		want, named := r.Settings[s.ID]
		if !named {
			continue
		}
		if s.Component != "" && on[s.Component] == "" {
			out.LeftAlone = append(out.LeftAlone, fmt.Sprintf("%s (%s is off)", s.Label, componentName(p, s.Component)))
			continue
		}

		due, isDue := srv.Due[s.ID]
		if isDue && sameValue(due, want) {
			out.Due = append(out.Due, s.Label)
			continue
		}
		v, err := m.currentValue(p, srv, dir, s)
		if err != nil || !sameValue(v, want) {
			out.InUse = false
		}
	}

	return out, nil
}

// ApplyRecommended sets a server up as it recommends, changing only what it
// names. Components the player has on Custom are left alone. Component
// changes are installed on the next update, as ever; a file setting whose
// file or component isn't installed yet is remembered as due, and written
// after that update. Running it again carries on where a failure stopped it.
func (m *Manager) ApplyRecommended(ctx context.Context, id string) (Recommended, error) {
	m.mu.Lock()
	if m.busy[id] {
		m.mu.Unlock()
		return Recommended{}, errors.New("already updating")
	}
	m.busy[id] = true
	m.mu.Unlock()

	defer func() {
		m.mu.Lock()
		delete(m.busy, id)
		m.mu.Unlock()
	}()

	// The profile's check has been through every name and value, so what can
	// fail from here is reading and writing. Read everything first.
	p, dir, dep, err := m.recommendation(ctx, id)
	if err != nil {
		return Recommended{}, err
	}
	r := p.Recommended

	before, err := m.Choices(ctx, id)
	if err != nil {
		return Recommended{}, err
	}
	for _, s := range p.Settings {
		if _, named := r.Settings[s.ID]; !named || s.Target.Flag != "" {
			continue
		}
		if _, err := settings.Read(dir, s); err != nil && !errors.Is(err, settings.ErrFileMissing) {
			return Recommended{}, err
		}
	}

	// Off first, so nothing is turned on beside what it conflicts with. A
	// component already as recommended isn't touched, so one following the
	// server's default goes on following it.
	for _, off := range []bool{true, false} {
		for _, c := range p.Components {
			want, named := r.Components[c.ID]
			if !named || (want == "") != off {
				continue
			}
			now, err := m.Choices(ctx, id)
			if err != nil {
				return Recommended{}, err
			}
			if v := now.Components[c.ID]; v == want || v == CustomVersion {
				continue
			}
			if err := m.SetComponent(ctx, id, c.ID, want); err != nil {
				return Recommended{}, err
			}
		}
	}

	if r.Instances != 0 && r.Instances != before.Instances {
		if err := m.SetInstances(ctx, id, r.Instances, before.SplitD2GL); err != nil {
			return Recommended{}, err
		}
	}

	if err := m.applyRecommendedSettings(ctx, id, p, dir); err != nil {
		return Recommended{}, err
	}

	if dep {
		if err := m.TurnOffDEP(ctx, id); err != nil {
			return Recommended{}, err
		}
	}

	out, err := m.Recommended(ctx, id)
	if err != nil {
		return Recommended{}, err
	}
	after, err := m.Choices(ctx, id)
	if err != nil {
		return Recommended{}, err
	}
	for _, c := range p.Components {
		if _, named := r.Components[c.ID]; !named && before.Components[c.ID] != "" && after.Components[c.ID] == "" {
			out.TurnedOff = append(out.TurnedOff, c.Name)
		}
	}
	return out, nil
}

// recommendation returns a server's profile and folder, and whether its
// recommendation still has DEP to turn off.
func (m *Manager) recommendation(ctx context.Context, id string) (p *spec.Profile, dir string, dep bool, err error) {
	if p, err = m.Profile(ctx, id); err != nil {
		return nil, "", false, err
	}
	if p.Recommended == nil {
		return nil, "", false, errNothingRecommended
	}
	if dir, err = m.serverDir(id); err != nil {
		return nil, "", false, err
	}
	if p.Recommended.DEP {
		// The flag is kept by path, so the exe needn't be installed yet.
		d, err := m.DEP(ctx, id)
		if err != nil {
			return nil, "", false, err
		}
		dep = d.Supported && !d.Off
	}
	return p, dir, dep, nil
}

// applyRecommendedSettings sets what can be set now and records the rest as
// due.
func (m *Manager) applyRecommendedSettings(ctx context.Context, id string, p *spec.Profile, dir string) error {
	later := map[string]bool{}
	for _, s := range p.Settings {
		want, named := p.Recommended.Settings[s.ID]
		if !named {
			continue
		}

		m.mu.Lock()
		srv := m.state.Server(id)
		on := enabled(p, srv, m.preferD2GL)
		off := s.Component != "" && on[s.Component] == ""
		installed := s.Component == "" || on[s.Component] == CustomVersion || srv.Applied[s.Component] == on[s.Component]
		v, err := m.currentValue(p, srv, dir, s)
		m.mu.Unlock()

		if off {
			continue
		}
		if s.Target.Flag == "" {
			_, ferr := settings.Read(dir, s)
			missing := errors.Is(ferr, settings.ErrFileMissing)
			_, derr := os.Stat(dir)
			now := !missing || d2glSetting(p, s) && installed && derr == nil

			// An update that brings the component may replace the file, so
			// a setting written now is written again after it.
			later[s.ID] = !now || !installed
			if !now {
				continue
			}
		}
		if err == nil && sameValue(v, want) {
			continue
		}
		if err := m.SetSetting(ctx, id, s.ID, want); err != nil {
			return err
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	srv := m.state.Server(id)
	for settingID, due := range later {
		if !due {
			delete(srv.Due, settingID)
			continue
		}
		if srv.Due == nil {
			srv.Due = map[string]interface{}{}
		}
		srv.Due[settingID] = p.Recommended.Settings[settingID]
	}
	return m.save()
}

// currentValue is a setting's value now. A d2gl file not written yet has its
// defaults. m.mu must be held.
func (m *Manager) currentValue(p *spec.Profile, srv *store.Server, dir string, s spec.Setting) (interface{}, error) {
	if s.Target.Flag != "" {
		return contains(srv.Flags, s.Target.Flag), nil
	}
	v, err := settings.Read(dir, s)
	if errors.Is(err, settings.ErrFileMissing) && d2glSetting(p, s) {
		return settings.Default(s), nil
	}
	return v, err
}

// applyDue writes the recommended settings that were waiting for their files,
// now that they may be there, and reports whether that changed what is due.
// One that still can't be written stays due. m.mu must be held.
func (m *Manager) applyDue(p *spec.Profile, id, dir string) bool {
	srv := m.state.Server(id)
	if len(srv.Due) == 0 {
		return false
	}

	before := len(srv.Due)
	m.dropDue(p, srv)
	on := enabled(p, srv, m.preferD2GL)

	ids := make([]string, 0, len(srv.Due))
	for settingID := range srv.Due {
		ids = append(ids, settingID)
	}
	sort.Strings(ids)

	for _, settingID := range ids {
		s := setting(p, settingID)
		if s.Component != "" && on[s.Component] != CustomVersion {
			if v, recorded := srv.Applied[s.Component]; recorded && v != on[s.Component] {
				// Changed again since; the next update installs it.
				continue
			}
		}
		err := writeFileSetting(p, dir, *s, srv.Due[settingID])
		switch {
		case err == nil:
			delete(srv.Due, settingID)
		case !errors.Is(err, settings.ErrFileMissing):
			slog.Warn("recommended setting", "server", id, "setting", settingID, "err", err)
		}
	}
	return len(srv.Due) != before
}

// dropDue forgets due settings that no longer apply: their component is off,
// or the server no longer declares them as file settings. m.mu must be held.
func (m *Manager) dropDue(p *spec.Profile, srv *store.Server) {
	if len(srv.Due) == 0 {
		return
	}
	on := enabled(p, srv, m.preferD2GL)
	for settingID := range srv.Due {
		s := setting(p, settingID)
		if s == nil || s.Target.Flag != "" || s.Component != "" && on[s.Component] == "" {
			delete(srv.Due, settingID)
		}
	}
}

// sameValue compares setting values, where a whole number from JSON is a
// float64 and one from a file an int.
func sameValue(a, b interface{}) bool {
	number := func(v interface{}) interface{} {
		if n, ok := v.(int); ok {
			return float64(n)
		}
		return v
	}
	return number(a) == number(b)
}
