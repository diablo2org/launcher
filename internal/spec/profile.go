package spec

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/diablo2org/launcher/internal/paths"
)

// Profile is a server profile. See docs/SPEC.md section 3.
type Profile struct {
	Schema      int         `json:"schema"`
	ID          string      `json:"id"`
	Name        string      `json:"name"`
	Summary     string      `json:"summary,omitempty"`
	Version     int         `json:"version"`
	MinLauncher string      `json:"minLauncher,omitempty"`
	Links       Links       `json:"links,omitempty"`
	Branding    Branding    `json:"branding,omitempty"`
	Hosts       []string    `json:"hosts"`
	Game        Game        `json:"game"`
	Gateways    []Gateway   `json:"gateways"`
	Channels    []Channel   `json:"channels"`
	Components  []Component `json:"components,omitempty"`
	Settings    []Setting   `json:"settings,omitempty"`
	// Recommended is what the server recommends, applied by one button.
	Recommended *Recommended `json:"recommended,omitempty"`
	Launch      Launch       `json:"launch,omitempty"`
	Auth        *Auth        `json:"auth,omitempty"`
	Report      Report       `json:"report,omitempty"`
	News        string       `json:"news,omitempty"`
	Ladder      string       `json:"ladder,omitempty"`
	Signing     *Signing     `json:"signing,omitempty"`
}

// Links are opened in the player's browser, as buttons on the server's launch
// page.
type Links struct {
	Website  string `json:"website,omitempty"`
	Discord  string `json:"discord,omitempty"`
	Forum    string `json:"forum,omitempty"`
	Trade    string `json:"trade,omitempty"`
	Wiki     string `json:"wiki,omitempty"`
	Register string `json:"register,omitempty"`
	Support  string `json:"support,omitempty"`
	Donate   string `json:"donate,omitempty"`
}

// Branding is how the server's tab looks.
type Branding struct {
	Logo *Asset `json:"logo,omitempty"`
	// Icon is a square mark for small places (the server bar, the catalog);
	// without one they show the logo.
	Icon       *Asset `json:"icon,omitempty"`
	Background *Asset `json:"background,omitempty"`
	Accent     string `json:"accent,omitempty"`
	// BackgroundHasLogo means the background art already shows the logo, so
	// the launch screen doesn't draw it again.
	BackgroundHasLogo bool `json:"backgroundHasLogo,omitempty"`
}

// Asset is an image the launcher downloads and caches.
type Asset struct {
	URL    string `json:"url"`
	SHA256 string `json:"sha256,omitempty"`
}

// Game describes the game the server runs.
type Game struct {
	Version      string `json:"version"`
	Expansion    *bool  `json:"expansion,omitempty"`
	BaseArchives string `json:"baseArchives"`
	Saves        string `json:"saves,omitempty"`
	// BaseFiles are files the server uses straight from the player's own
	// install, such as 1.14d's Game.exe, instead of shipping them: linked
	// into the server folder like the base archives, and only when the
	// player's copy is exactly the one named.
	BaseFiles []BaseFile `json:"baseFiles,omitempty"`
}

// BaseFile is one file taken from the player's install.
type BaseFile struct {
	// Path is the file's name in the install's top folder.
	Path string `json:"path"`
	// SHA256 is the copy the server accepts, in hex.
	SHA256 string `json:"sha256"`
	// Also lists other copies the server accepts, such as the same patch
	// archive rebuilt by another installer.
	Also []string `json:"also,omitempty"`
}

// Accepts reports whether a file with this SHA-256 is one the server takes.
func (f BaseFile) Accepts(sum string) bool {
	if strings.EqualFold(sum, f.SHA256) {
		return true
	}
	for _, a := range f.Also {
		if strings.EqualFold(sum, a) {
			return true
		}
	}
	return false
}

// NeedsExpansion reports whether d2exp.mpq is required. It defaults to true.
func (g Game) NeedsExpansion() bool {
	return g.Expansion == nil || *g.Expansion
}

// Gateway is a Battle.net gateway written to the registry at launch.
type Gateway struct {
	Name     string `json:"name"`
	Host     string `json:"host"`
	Timezone int    `json:"timezone,omitempty"`
	Realm    string `json:"realm,omitempty"`
}

// Channel is a release channel, such as live or a test realm.
type Channel struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Manifest string `json:"manifest"`
}

// Component is an optional layer the player turns on per server.
type Component struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Kind      string   `json:"kind,omitempty"`
	Default   string   `json:"default,omitempty"`
	Flags     []string `json:"flags,omitempty"`
	Conflicts []string `json:"conflicts,omitempty"`
	// Required components are always on: the player picks a version or
	// Custom, never off. Such a component needs a default and can't conflict
	// with anything.
	Required bool               `json:"required,omitempty"`
	Versions []ComponentVersion `json:"versions"`
}

// ComponentVersion is one installable version of a component.
type ComponentVersion struct {
	ID       string `json:"id"`
	Manifest string `json:"manifest"`
}

// Setting is a player-facing option declared by the server.
type Setting struct {
	ID          string        `json:"id"`
	Label       string        `json:"label"`
	Description string        `json:"description,omitempty"`
	Group       string        `json:"group,omitempty"`
	Component   string        `json:"component,omitempty"`
	Type        string        `json:"type"`
	Default     interface{}   `json:"default,omitempty"`
	Options     []Option      `json:"options,omitempty"`
	Min         *int          `json:"min,omitempty"`
	Max         *int          `json:"max,omitempty"`
	MaxLength   int           `json:"maxLength,omitempty"`
	Target      SettingTarget `json:"target"`
}

// Option is one choice of a choice setting.
type Option struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// SettingTarget is where a setting's value lives: a key in a file, or a
// launch flag.
type SettingTarget struct {
	File    string `json:"file,omitempty"`
	Format  string `json:"format,omitempty"`
	Section string `json:"section,omitempty"`
	Key     string `json:"key,omitempty"`
	Flag    string `json:"flag,omitempty"`
}

// Recommended is the setup a server recommends to its players. Only what it
// names is changed. See docs/SPEC.md section 6.1.
type Recommended struct {
	// Components maps component ids to a version; "" is off.
	Components map[string]string `json:"components,omitempty"`
	// Settings maps setting ids to a value of the setting's type.
	Settings map[string]interface{} `json:"settings,omitempty"`
	// Instances is how many boxes to start; 0 recommends nothing.
	Instances int `json:"instances,omitempty"`
	// DEP turns DEP off for the server's exe, on Windows.
	DEP bool `json:"dep,omitempty"`
}

// Launch controls how the game is started.
type Launch struct {
	Exe          string   `json:"exe,omitempty"`
	DefaultFlags []string `json:"defaultFlags,omitempty"`
	AllowedFlags []string `json:"allowedFlags,omitempty"`
	MaxInstances int      `json:"maxInstances,omitempty"`
	// SetGateways is false for a server whose own game code sets the
	// gateway, so the launcher leaves the Battle.net registry values alone.
	SetGateways *bool `json:"setGateways,omitempty"`
}

// InstanceLimit is the most boxes a player may start. It defaults to 1.
func (l Launch) InstanceLimit() int {
	if l.MaxInstances < 1 {
		return 1
	}

	return l.MaxInstances
}

// SetsGateways reports whether the launcher writes the gateway registry
// values at launch. It defaults to true.
func (l Launch) SetsGateways() bool {
	return l.SetGateways == nil || *l.SetGateways
}

// Auth is how players log in to a server whose realm issues single-use
// tickets instead of taking typed passwords. "authd" is the login service of
// jaenster's d2up realm stack: the player logs in once through Discord in the
// browser, the launcher keeps the refresh token, and before every box it asks
// for a fresh ticket and hands it to the game in the environment.
type Auth struct {
	// Type is the login service. Only "authd" so far.
	Type string `json:"type"`
	// URL is the service's base URL, on one of the profile's hosts.
	URL string `json:"url"`
	// Realm is the realm's logon address, host or host:port, handed to the
	// game as D2UP_REALM.
	Realm string `json:"realm"`
	// Tunnel is the relay's wss:// base URL, handed to the game as
	// D2UP_TUNNEL with the tunnel token from each grant. Empty connects
	// directly.
	Tunnel string `json:"tunnel,omitempty"`
	// Channel is the release channel the game reports to the realm.
	Channel string `json:"channel,omitempty"`
	// Protocol is the client protocol version the realm accepts.
	Protocol int `json:"protocol,omitempty"`
}

// Report is what the server wants in a bug report beyond the launcher's own
// logs and the game's crash logs.
type Report struct {
	// Files are patterns for files in the server folder, such as the logs
	// the server's own game code writes.
	Files []string `json:"files,omitempty"`
	// URL is where the launcher sends this server's bug reports. Without
	// one, a report is only saved.
	URL string `json:"url,omitempty"`
	// MaxBytes is the largest report the URL accepts.
	MaxBytes int `json:"maxBytes,omitempty"`
}

// DefaultReportBytes is a report's size limit when the profile gives none.
const DefaultReportBytes = 8 << 20

// Limit is the largest report the server accepts.
func (r Report) Limit() int {
	if r.MaxBytes == 0 {
		return DefaultReportBytes
	}

	return r.MaxBytes
}

// ExePath is the executable to start, defaulting to Game.exe.
func (l Launch) ExePath() string {
	if l.Exe == "" {
		return "Game.exe"
	}

	return l.Exe
}

// ParseProfile checks a server profile against the schema and the rules in
// docs/SPEC.md, returning every problem found.
func ParseProfile(data []byte) (*Profile, error) {
	var p Profile
	if err := decode(profileSchemaID, data, &p); err != nil {
		return nil, err
	}

	if err := p.check(); err != nil {
		return nil, err
	}

	return &p, nil
}

func (p *Profile) check() error {
	var problems Problems

	// Every download, and the bug report upload, must use a host the
	// profile declares.
	urls := map[string]string{"news": p.News, "ladder": p.Ladder, "report.url": p.Report.URL}
	if p.Branding.Logo != nil {
		urls["branding.logo"] = p.Branding.Logo.URL
	}
	if p.Branding.Background != nil {
		urls["branding.background"] = p.Branding.Background.URL
	}
	for _, c := range p.Channels {
		urls["channel "+c.ID] = c.Manifest
	}
	seenBase := map[string]bool{}
	for _, f := range p.Game.BaseFiles {
		if err := paths.Check(f.Path); err != nil {
			problems.add("game.baseFiles: %v", err)
			continue
		}
		name := strings.ToLower(f.Path)
		if seenBase[name] {
			problems.add("game.baseFiles: %s is listed twice", f.Path)
		}
		seenBase[name] = true
		if baseArchive(name) {
			problems.add("game.baseFiles: %s is a base archive, which game.baseArchives already places", f.Path)
		}
	}
	if p.Auth != nil {
		// The login service gets the player's refresh token, so it is held
		// to the same hosts as every download.
		urls["auth.url"] = p.Auth.URL
		// The relay gets each box's tunnel token, so it too must be a host
		// the profile declares.
		if p.Auth.Tunnel != "" && !allowedWSS(p.Auth.Tunnel, p.Hosts) {
			problems.add("auth.tunnel: %s is not wss:// on one of the profile's hosts", p.Auth.Tunnel)
		}
		if p.Launch.SetsGateways() {
			problems.add("auth: a server with its own login sets the realm itself, so launch.setGateways must be false")
		}
	}
	for _, c := range p.Components {
		for _, v := range c.Versions {
			urls[fmt.Sprintf("component %s %s", c.ID, v.ID)] = v.Manifest
		}
	}
	for where, u := range urls {
		if u != "" && !allowedHost(u, p.Hosts) {
			problems.add("%s: %s is not on one of the profile's hosts", where, u)
		}
	}

	channels := make(map[string]bool, len(p.Channels))
	for _, c := range p.Channels {
		if channels[c.ID] {
			problems.add("channel %q is declared twice", c.ID)
		}
		channels[c.ID] = true
	}

	components := make(map[string]bool, len(p.Components))
	for _, c := range p.Components {
		if components[c.ID] {
			problems.add("component %q is declared twice", c.ID)
		}
		components[c.ID] = true
	}

	for _, c := range p.Components {
		versions := make(map[string]bool, len(c.Versions))
		for _, v := range c.Versions {
			if versions[v.ID] {
				problems.add("component %q: version %q is declared twice", c.ID, v.ID)
			}
			if strings.EqualFold(v.ID, "custom") {
				problems.add("component %q: \"custom\" is reserved for players' own files", c.ID)
			}
			versions[v.ID] = true
		}

		if c.Default != "" && !versions[c.Default] {
			problems.add("component %q: default %q is not one of its versions", c.ID, c.Default)
		}

		if c.Required {
			if c.Default == "" {
				problems.add("component %q is required, so it needs a default", c.ID)
			}
			if len(c.Conflicts) > 0 {
				problems.add("component %q is required, so it can't conflict with anything", c.ID)
			}
		}

		for _, other := range c.Conflicts {
			if other != c.ID && requiredComponent(p, other) {
				problems.add("component %q conflicts with %q, which is required", c.ID, other)
			}
			switch {
			case other == c.ID:
				problems.add("component %q conflicts with itself", c.ID)
			case !components[other]:
				problems.add("component %q conflicts with unknown component %q", c.ID, other)
			}
		}
	}

	allowed := make(map[string]bool, len(p.Launch.AllowedFlags))
	for _, f := range p.Launch.AllowedFlags {
		allowed[f] = true
	}

	if err := paths.Check(p.Launch.ExePath()); err != nil {
		problems.add("launch.exe: %v", err)
	}

	for _, f := range p.Report.Files {
		if err := paths.CheckPattern(f); err != nil {
			problems.add("report.files: %v", err)
		}
	}

	settings := make(map[string]bool, len(p.Settings))
	for _, s := range p.Settings {
		if settings[s.ID] {
			problems.add("setting %q is declared twice", s.ID)
		}
		settings[s.ID] = true

		if s.Component != "" && !components[s.Component] {
			problems.add("setting %q: unknown component %q", s.ID, s.Component)
		}

		if s.Target.Flag != "" && !allowed[s.Target.Flag] {
			problems.add("setting %q: flag %s is not in launch.allowedFlags", s.ID, s.Target.Flag)
		}

		if s.Target.File != "" {
			if err := paths.Check(s.Target.File); err != nil {
				problems.add("setting %q: %v", s.ID, err)
			}
			if s.Target.Format == "ini" && s.Target.Section == "" {
				problems.add("setting %q: ini settings need a section", s.ID)
			}
		}

		if msg := s.checkDefault(); msg != "" {
			problems.add("setting %q: %s", s.ID, msg)
		}
	}

	p.checkRecommended(&problems)

	if _, err := p.ManifestKeys(); err != nil {
		problems.add("signing: %v", err)
	}

	return problems.err()
}

// checkRecommended makes sure everything recommended can be applied, so
// nothing has to be refused when a player asks for it.
func (p *Profile) checkRecommended(problems *Problems) {
	r := p.Recommended
	if r == nil {
		return
	}

	known := map[string]bool{}
	for _, c := range p.Components {
		v, named := r.Components[c.ID]
		known[c.ID] = named
		if !named {
			continue
		}

		if v == "" {
			if c.Required {
				problems.add("recommended.components: %q is required, so it can't be off", c.ID)
			}
			continue
		}

		found := false
		for _, cv := range c.Versions {
			found = found || cv.ID == v
		}
		if !found {
			problems.add("recommended.components: %q has no version %q", c.ID, v)
		}

		for _, other := range c.Conflicts {
			if other != c.ID && r.Components[other] != "" {
				problems.add("recommended.components: %q conflicts with %q", c.ID, other)
			}
		}
	}
	for id := range r.Components {
		if !known[id] {
			problems.add("recommended.components: unknown component %q", id)
		}
	}

	known = map[string]bool{}
	for _, s := range p.Settings {
		value, named := r.Settings[s.ID]
		known[s.ID] = named
		if !named {
			continue
		}

		if msg := s.checkValue("value", value); msg != "" {
			problems.add("recommended.settings: %q: %s", s.ID, msg)
		}
		if text, ok := value.(string); ok && s.Type == "string" {
			if s.MaxLength > 0 && len(text) > s.MaxLength {
				problems.add("recommended.settings: %q: value is longer than %d characters", s.ID, s.MaxLength)
			}
			if strings.ContainsAny(text, "\r\n;") || strings.Contains(text, "//") {
				problems.add("recommended.settings: %q: value contains a line break or comment marker", s.ID)
			}
		}
		if v, set := r.Components[s.Component]; set && v == "" {
			problems.add("recommended.settings: %q belongs to %q, which is recommended off", s.ID, s.Component)
		}
	}
	for id := range r.Settings {
		if !known[id] {
			problems.add("recommended.settings: unknown setting %q", id)
		}
	}

	if max := p.Launch.InstanceLimit(); r.Instances > max {
		problems.add("recommended.instances: %d is more than launch.maxInstances (%d)", r.Instances, max)
	}
}

// checkDefault makes sure a default matches the setting's type.
func (s Setting) checkDefault() string {
	if s.Default == nil {
		return ""
	}

	return s.checkValue("default", s.Default)
}

// checkValue makes sure a value from the profile matches the setting's type;
// what names the value in the message.
func (s Setting) checkValue(what string, value interface{}) string {
	switch s.Type {
	case "bool":
		if _, ok := value.(bool); !ok {
			return what + " must be true or false"
		}
	case "int":
		n, ok := value.(float64)
		if !ok || n != float64(int(n)) {
			return what + " must be a whole number"
		}
		if (s.Min != nil && int(n) < *s.Min) || (s.Max != nil && int(n) > *s.Max) {
			return what + " is outside min/max"
		}
	case "string":
		if _, ok := value.(string); !ok {
			return what + " must be a string"
		}
	case "choice":
		v, ok := value.(string)
		if !ok {
			return what + " must be one of the option values"
		}
		for _, o := range s.Options {
			if o.Value == v {
				return ""
			}
		}
		return fmt.Sprintf("%s %q is not one of the options", what, v)
	}

	return ""
}

// baseArchive reports whether name (lower case) is one of the base archives,
// which never come from a server.
func baseArchive(name string) bool {
	switch name {
	case "d2char.mpq", "d2data.mpq", "d2exp.mpq", "d2music.mpq", "d2sfx.mpq",
		"d2speech.mpq", "d2video.mpq", "d2xmusic.mpq", "d2xtalk.mpq", "d2xvideo.mpq":
		return true
	}
	return false
}

// allowedWSS reports whether rawURL is wss on one of hosts.
func allowedWSS(rawURL string, hosts []string) bool {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "wss" || u.User != nil {
		return false
	}
	for _, h := range hosts {
		if strings.EqualFold(u.Hostname(), h) {
			return true
		}
	}
	return false
}

func requiredComponent(p *Profile, id string) bool {
	for _, c := range p.Components {
		if c.ID == id {
			return c.Required
		}
	}
	return false
}
