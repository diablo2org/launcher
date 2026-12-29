package core

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/diablo2org/launcher/internal/d2r"
	"github.com/diablo2org/launcher/internal/install"
	"github.com/diablo2org/launcher/internal/launch"
	"github.com/diablo2org/launcher/internal/spec"
	"github.com/diablo2org/launcher/internal/wine"
)

// d2rSupported and detectD2R are d2r's, replaced in tests.
var (
	d2rSupported  = d2r.Supported
	detectD2R     = d2r.Detect
	findD2RPrefix = d2r.FindPrefix
)

// D2RLog is the file in a D2R server's folder the client's output goes to,
// replaced on each start.
const D2RLog = "d2r-client.log"

// D2RFolder is the Diablo II: Resurrected folder setting, as Settings shows
// it.
type D2RFolder struct {
	// Needed is set when one of the player's servers is played with a D2R
	// client; Settings only shows the folder then.
	Needed bool `json:"needed"`
	// Supported is false on macOS, where D2R clients don't run.
	Supported bool   `json:"supported"`
	Path      string `json:"path"`
	// Error is what's wrong with Path, or that there is none.
	Error string `json:"error"`
	// PrefixNeeded is set where the client runs under Wine (Linux): in the
	// Wine prefix Battle.net runs D2R in, Prefix, which the player chose
	// (PrefixChosen) or the launcher found.
	PrefixNeeded bool   `json:"prefixNeeded"`
	Prefix       string `json:"prefix"`
	PrefixChosen bool   `json:"prefixChosen"`
	// PrefixError is what's wrong with Prefix, or that there is none.
	PrefixError string `json:"prefixError"`
}

// D2RPath is the player's Diablo II: Resurrected folder.
func (m *Manager) D2RPath() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state.D2RPath
}

// SetD2RPath changes the Diablo II: Resurrected folder after checking it.
// A folder near the install (a Steam library or the game's parent folder)
// is taken as the install below it.
func (m *Manager) SetD2RPath(dir string) error {
	dir, err := d2r.Resolve(dir)
	if err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.state.D2RPath = dir
	return m.save()
}

// d2rPrefix is the Wine prefix to play D2R clients in, and whether the
// player chose it: their choice, else the one Battle.net ran D2R in, found.
// It's "" where the client doesn't run under Wine.
func (m *Manager) d2rPrefix() (dir string, chosen bool) {
	if m.wineHost() == nil {
		return "", false
	}
	m.mu.Lock()
	dir, game := m.state.D2RPrefix, m.state.D2RPath
	m.mu.Unlock()
	if dir != "" {
		return dir, true
	}
	return findD2RPrefix(game), false
}

// SetD2RPrefix chooses the Wine prefix to play D2R clients in, after
// checking it: the prefix itself, or Proton's compatdata folder holding it.
// "" finds it again.
func (m *Manager) SetD2RPrefix(dir string) error {
	if dir != "" && d2r.CheckPrefix(dir) != nil && d2r.CheckPrefix(filepath.Join(dir, "pfx")) == nil {
		dir = filepath.Join(dir, "pfx")
	}
	if dir != "" {
		if err := d2r.CheckPrefix(dir); err != nil {
			return err
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.state.D2RPrefix = dir
	return m.save()
}

// prefixProblem is what keeps a D2R client from playing in the prefix dir,
// or "".
func prefixProblem(dir string) string {
	if err := d2r.CheckPrefix(dir); err != nil {
		return err.Error()
	}
	if !d2r.HasLaunchRecord(dir) {
		return fmt.Sprintf("Battle.net hasn't started Diablo II: Resurrected in the Wine prefix %s: start it there once from Battle.net and sign in, or choose the prefix Battle.net runs it in, in Settings, General", dir)
	}
	if _, err := wine.ProtonOf(dir); err != nil {
		return err.Error()
	}
	return ""
}

// DetectD2R fills in the Diablo II: Resurrected folder from Battle.net's
// or Steam's install, when the player hasn't chosen one and a server needs it.
func (m *Manager) DetectD2R(servers []ServerInfo) {
	if !d2rSupported() || !needsD2R(servers) || m.D2RPath() != "" {
		return
	}
	dir := detectD2R()
	if dir == "" {
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.state.D2RPath != "" {
		return
	}
	m.state.D2RPath = dir
	if err := m.save(); err != nil {
		slog.Warn("d2r folder", "err", err)
		return
	}
	slog.Info("d2r folder found", "dir", dir)
}

// D2RFolder reports on the Diablo II: Resurrected folder for Settings.
func (m *Manager) D2RFolder(servers []ServerInfo) D2RFolder {
	f := D2RFolder{Needed: needsD2R(servers), Supported: d2rSupported(), Path: m.D2RPath()}
	if f.Needed && f.Supported {
		if err := d2r.Check(f.Path); err != nil {
			f.Error = err.Error()
		}
		if m.wineHost() != nil {
			f.PrefixNeeded = true
			f.Prefix, f.PrefixChosen = m.d2rPrefix()
			f.PrefixError = prefixProblem(f.Prefix)
		}
	}
	return f
}

func needsD2R(servers []ServerInfo) bool {
	for _, s := range servers {
		if s.Profile != nil && s.Profile.D2R != nil {
			return true
		}
	}
	return false
}

// Fixes for a server that can't be played yet, for the frontend to offer.
const (
	// FixD2RFolder: choose the D2R folder in Settings, General.
	FixD2RFolder = "d2r-folder"
	// FixServer: install the server Status.Needs names.
	FixServer = "server"
)

// d2rBlocked says why a D2R server can't be played yet though its files are
// in place, what fixes it, and the server it needs installed, if that's it.
func (m *Manager) d2rBlocked(ctx context.Context, p *spec.Profile) (problem, fix, needs string) {
	if !d2rSupported() {
		return m.d2rUnsupported(ctx, p).Error(), "", ""
	}
	if err := d2r.Check(m.D2RPath()); err != nil {
		return err.Error(), FixD2RFolder, ""
	}
	if m.wineHost() != nil {
		dir, _ := m.d2rPrefix()
		if problem := prefixProblem(dir); problem != "" {
			return problem, FixD2RFolder, ""
		}
	}
	if p.D2R.ModServer == "" {
		return "", "", ""
	}
	if _, err := os.Stat(m.modArchive(p)); err == nil {
		return "", "", ""
	}
	name := p.D2R.ModServer
	if mp, err := m.Profile(ctx, p.D2R.ModServer); err == nil {
		name = mp.Name
	}
	return fmt.Sprintf("Install %s too: this client plays with %s's game files.", name, name), FixServer, p.D2R.ModServer
}

// d2rUnsupported is ErrUnsupported in the player's terms: a D2R client of a
// listed mod server is that server's Resurrected client, and its Legacy one
// still plays here.
func (m *Manager) d2rUnsupported(ctx context.Context, p *spec.Profile) error {
	if p.D2R.ModServer != "" {
		if mp, err := m.Profile(ctx, p.D2R.ModServer); err == nil {
			return unsupportedError(fmt.Sprintf("%s using Resurrected can't be played on macOS", mp.Name))
		}
	}
	return d2r.ErrUnsupported
}

// unsupportedError is d2r.ErrUnsupported with its own wording.
type unsupportedError string

func (e unsupportedError) Error() string { return string(e) }
func (e unsupportedError) Unwrap() error { return d2r.ErrUnsupported }

// modArchive is where a D2R server's mod archive is: in its mod server's
// folder.
func (m *Manager) modArchive(p *spec.Profile) string {
	return filepath.Join(install.ServerDir(m.Base(), p.D2R.ModServer), filepath.FromSlash(p.D2R.ModArchive))
}

// loginID is the server whose saved login a server uses: a D2R server shares
// its mod server's, when both log in through the same service, so the player
// logs in once for both. Otherwise it's the server's own.
func (m *Manager) loginID(ctx context.Context, p *spec.Profile, id string) string {
	if p == nil || p.D2R == nil || p.D2R.ModServer == "" || p.Auth == nil {
		return id
	}
	mp, err := m.Profile(ctx, p.D2R.ModServer)
	if err != nil || mp.Auth == nil || mp.Auth.Type != p.Auth.Type || mp.Auth.URL != p.Auth.URL {
		return id
	}
	return p.D2R.ModServer
}

// playD2R starts a D2R server's client: signed in with a fresh ticket from
// the login service, with the player's D2R install and the mod's archive.
// It needs no registry values, so it runs alongside any Game.exe boxes. On
// Linux it runs under Wine in the prefix Battle.net runs D2R in, with
// Proton's Wine for a Proton prefix, else the launcher's, and is given its
// paths on Wine's drive Z:.
func (m *Manager) playD2R(ctx context.Context, p *spec.Profile, id, base string) error {
	if !d2rSupported() {
		return m.d2rUnsupported(ctx, p)
	}
	if problem, _, _ := m.d2rBlocked(ctx, p); problem != "" {
		return errors.New(problem)
	}
	if p.Auth == nil {
		return errors.New("this server has no login service")
	}
	prefix, _ := m.d2rPrefix()
	if h := m.wineHost(); h != nil {
		// Proton's Wine needs nothing of the launcher's set up.
		if !wine.UsesProton(prefix) && !h.Ready(ctx) {
			return ErrWineNotReady
		}
		h.SetTrace(m.WineTrace())
	}

	login := m.loginID(ctx, p, id)
	if _, err := m.currentLogin(p, login); err != nil {
		return err
	}

	dir := install.ServerDir(base, id)
	l := d2r.Launch{
		Client: filepath.Join(dir, filepath.FromSlash(p.Launch.ExePath())),
		Game:   m.D2RPath(),
		Realm:  p.Auth.Realm,
		Tunnel: p.Auth.Tunnel,
		Log:    filepath.Join(dir, D2RLog),
		// The client reads these itself, so under Wine they're Windows
		// paths.
		GamePath: m.launcher.Paths().ToGame,
		Prefix:   prefix,
	}
	if p.D2R.ModServer != "" {
		l.ModArchive = m.modArchive(p)
		// The mod's own 1.14d folder, for the classic tables the client
		// reads beside the mod's.
		l.ClassicDir = install.ServerDir(base, p.D2R.ModServer)
	}

	slog.Info("play", "server", id, "client", "d2r", "login", login)
	return m.launcher.StartAlone(ctx, l.Client, p.Launch.InstanceLimit(), func(ctx context.Context) (launch.Box, error) {
		g, _, err := m.freshLogin(ctx, p, login, "")
		if err != nil {
			return launch.Box{}, fmt.Errorf("logging in: %w", err)
		}
		l.Account, l.Ticket = g.Account, g.Ticket
		if p.Auth.Tunnel != "" {
			l.TunnelToken = g.Tunnel
		}
		b, err := l.Box()
		if err == nil {
			b.Started, b.Ended = m.perfRun(p, id, g.Account, l.Client)
		}
		return b, err
	})
}
