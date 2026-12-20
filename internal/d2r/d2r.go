// Package d2r finds the player's Diablo II: Resurrected install and builds
// the start of a server's D2R client (docs/SPEC.md section 7.3).
//
// The client is the server's own program, shipped by its manifests. It reads
// its art from the player's D2R install, which the launcher never changes,
// and signs in to the realm with a single-use ticket from the server's login
// service, handed over on its standard input.
package d2r

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/diablo2org/launcher/internal/launch"
)

// Exe is D2R's own program, which marks its install.
const Exe = "D2R.exe"

// FolderName is the folder Battle.net installs D2R into by default.
const FolderName = "Diablo II Resurrected"

// SteamApp is D2R's Steam app id (Diablo II: Resurrected – Infernal
// Edition): Steam installs it under a library's steamapps\common.
const SteamApp = "2536520"

// ErrUnsupported is a D2R server on macOS: the clients built on Diablo II:
// Resurrected run on Windows, and on Linux under Wine, only.
var ErrUnsupported = errors.New("Diablo II: Resurrected servers can't be played on macOS")

// Supported reports whether this system can start a D2R client: natively on
// Windows, and under Wine on Linux (docs/SPEC.md section 7.3).
func Supported() bool {
	return runtime.GOOS == "windows" || runtime.GOOS == "linux"
}

// ErrNoFolder is a D2R server played before the player chose, or the launcher
// found, their D2R install.
var ErrNoFolder = errors.New("choose your Diablo II: Resurrected folder in Settings, General")

// Check reports whether dir is a D2R install the client can read: D2R.exe,
// its Data folder (the game's CASC storage) and .build.info beside them,
// which names the installed build, or for Steam's install D2R.exe and
// data\.build.config (Steam's static storage).
func Check(dir string) error {
	if dir == "" {
		return ErrNoFolder
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		return fmt.Errorf("the Diablo II: Resurrected folder %s doesn't exist", dir)
	}
	if fi, err := os.Stat(filepath.Join(dir, Exe)); err != nil || fi.IsDir() {
		return fmt.Errorf("%s has no %s: choose the folder Diablo II: Resurrected is installed in (Battle.net or Steam)", dir, Exe)
	}
	// Steam's install: its static storage is named by data\.build.config
	// instead of .build.info.
	if IsSteam(dir) {
		return nil
	}
	if fi, err := os.Stat(filepath.Join(dir, "Data")); err != nil || !fi.IsDir() {
		return fmt.Errorf("%s has no Data folder: repair Diablo II: Resurrected in Battle.net, or choose another folder", dir)
	}
	if fi, err := os.Stat(filepath.Join(dir, ".build.info")); err != nil || fi.IsDir() {
		return fmt.Errorf("%s has no .build.info: repair Diablo II: Resurrected in Battle.net, or choose another folder", dir)
	}
	return nil
}

// SteamBuildConfig is the file that marks Steam's static storage, under the
// install's data folder, where a Battle.net install has .build.info.
const SteamBuildConfig = ".build.config"

// IsSteam reports whether dir holds Steam's static storage: data\.build.config
// (the folder is "data" on Steam, "Data" on Battle.net; Windows doesn't care).
func IsSteam(dir string) bool {
	for _, d := range []string{"data", "Data"} {
		if fi, err := os.Stat(filepath.Join(dir, d, SteamBuildConfig)); err == nil && !fi.IsDir() {
			return true
		}
	}
	return false
}

// searchDepth is how many folders down Resolve looks for the install under
// the folder the player chose.
const searchDepth = 2

// Resolve returns the D2R install at dir or, when dir isn't one, the first
// install up to two folders below it (a Steam library, steamapps\common, or
// a parent of the game's folder), so choosing a folder near the game still
// works. When there is none it returns dir's own Check error.
func Resolve(dir string) (string, error) {
	err := Check(dir)
	if err == nil || dir == "" {
		return dir, err
	}
	if found := search(dir, searchDepth); found != "" {
		return found, nil
	}
	return dir, err
}

// search looks breadth-first, depth folders down from dir, for a folder that
// passes Check, skipping the game's own Data folder.
func search(dir string, depth int) string {
	level := []string{dir}
	for ; depth > 0 && len(level) > 0; depth-- {
		var next []string
		for _, d := range level {
			entries, err := os.ReadDir(d)
			if err != nil {
				continue
			}
			for _, e := range entries {
				if !e.IsDir() || strings.EqualFold(e.Name(), "Data") {
					continue
				}
				sub := filepath.Join(d, e.Name())
				if Check(sub) == nil {
					return sub
				}
				next = append(next, sub)
			}
		}
		level = next
	}
	return ""
}

// steamLibraries is Steam's libraries: each of steamRoots (Steam's own
// folders) and those its libraryfolders.vdf lists.
func steamLibraries(steamRoots []string) []string {
	var libs []string
	for _, root := range steamRoots {
		if root == "" {
			continue
		}
		libs = append(libs, root)
		if b, err := os.ReadFile(filepath.Join(root, "steamapps", "libraryfolders.vdf")); err == nil {
			libs = append(libs, vdfValues(string(b), "path")...)
		}
	}
	return libs
}

// steamGames is where Steam may have installed D2R: in each library of
// steamRoots, the folder the app's manifest names, else steamapps\common's
// Diablo II folders.
func steamGames(steamRoots []string) []string {
	var out []string
	for _, lib := range steamLibraries(steamRoots) {
		common := filepath.Join(lib, "steamapps", "common")
		if b, err := os.ReadFile(filepath.Join(lib, "steamapps", "appmanifest_"+SteamApp+".acf")); err == nil {
			for _, dir := range vdfValues(string(b), "installdir") {
				out = append(out, filepath.Join(common, dir))
			}
		}
		if m, err := filepath.Glob(filepath.Join(common, "Diablo II*")); err == nil {
			out = append(out, m...)
		}
	}
	return out
}

// vdfValues returns every value of key in a Steam VDF text, unescaped.
func vdfValues(text, key string) []string {
	var out []string
	for _, m := range vdfPair.FindAllStringSubmatch(text, -1) {
		if strings.EqualFold(m[1], key) {
			out = append(out, strings.ReplaceAll(m[2], `\\`, `\`))
		}
	}
	return out
}

var vdfPair = regexp.MustCompile(`"([^"]+)"[ \t]+"((?:[^"\\]|\\.)*)"`)

// candidates is where D2R may be installed, in order: the install locations
// the system records (on Linux, those in Wine prefixes and Windows drives),
// then the default folders under Program Files. getenv reads the
// environment.
func candidates(registered []string, getenv func(string) string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(dir string) {
		if dir == "" {
			return
		}
		dir = filepath.Clean(dir)
		if !seen[dir] {
			seen[dir] = true
			out = append(out, dir)
		}
	}

	for _, dir := range registered {
		add(dir)
	}
	for _, v := range []string{"ProgramFiles(x86)", "ProgramFiles", "ProgramW6432"} {
		if root := getenv(v); root != "" {
			add(filepath.Join(root, FolderName))
		}
	}
	return out
}

// Detect returns the first D2R install, from the registry (Battle.net's and
// Steam's) or on Linux the Wine prefixes and Windows drives, the default
// folders and Steam's libraries, or "" when there is none.
func Detect() string {
	return detect(candidates(append(systemInstalls(), steamGames(steamRoots())...), os.Getenv))
}

func detect(dirs []string) string {
	for _, dir := range dirs {
		if found, err := Resolve(dir); err == nil {
			return found
		}
	}
	return ""
}

// Variables the client must never inherit from the launcher's own
// environment: a realm password, and a tunnel the launcher didn't hand over.
var inherited = []string{
	"D2R_REALM_PASSWORD",
	"D2R_REALM_GAME_PASSWORD",
	"D2R_TUNNEL",
	"D2R_TUNNEL_URL",
	"D2R_TUNNEL_TOKEN",
}

// Launch is everything one start of a D2R client needs.
type Launch struct {
	// Client is the client's program, in the server's folder.
	Client string
	// Game is the player's D2R install.
	Game string
	// ModArchive is the mod's archive, "" for none.
	ModArchive string
	// ClassicDir is a Diablo II 1.14d folder the client may read the
	// classic tables from, such as the mod's server folder; "" for none.
	ClassicDir string
	// Realm is the realm's logon address, host or host:port.
	Realm string
	// Tunnel is the relay's wss:// URL; "" connects directly.
	Tunnel string
	// Account, Ticket and TunnelToken are the login: never logged, and
	// never on the command line.
	Account, Ticket, TunnelToken string
	// Log is the file the client's output goes to; "" for none.
	Log string
	// GamePath, when set, is a host path as the client sees it, such as on
	// Wine's drive Z:; nil passes paths on as they are.
	GamePath func(string) string
	// Prefix is the Wine prefix the client runs in on Linux (FindPrefix);
	// "" for Windows.
	Prefix string
}

// gamePath is host as the client sees it.
func (l Launch) gamePath(host string) string {
	if l.GamePath == nil {
		return host
	}
	return l.GamePath(host)
}

// Args is the client's command line: its realm window, signing in at once
// with the account and ticket it reads from its standard input.
func Args(realm string) []string {
	return []string{"realm", "--server", realm, "--ticket-stdin"}
}

// The login service's account names, and what a ticket or tunnel token may
// hold: one line each, so nothing can add a line to what the client reads.
var (
	accountPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,31}$`)
	tokenPattern   = regexp.MustCompile(`^[\x21-\x7e]{1,128}$`)
	realmPattern   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.-]{0,252}(:[0-9]{1,5})?$`)
)

// Env is what the client gets in its environment: where D2R is installed,
// the mod's archive (or "0", D2R's own tables), the classic folder, each as
// the client sees it, and the tunnel when there is one with a token.
func (l Launch) Env() []string {
	mod := "0"
	if l.ModArchive != "" {
		mod = l.gamePath(l.ModArchive)
	}
	env := []string{
		"D2R_GAME=" + l.gamePath(l.Game),
		"D2R_MOD_MPQ=" + mod,
		// The checked realm window, as the client's own Play.cmd starts it.
		"D2R_CLIENT_CHECKED_WINDOW1300=1",
	}
	if l.ClassicDir != "" {
		env = append(env, "D2R_CLASSIC_DIR="+l.gamePath(l.ClassicDir))
	}
	if l.Tunnel != "" && l.TunnelToken != "" {
		env = append(env, "D2R_TUNNEL_URL="+l.Tunnel, "D2R_TUNNEL_TOKEN="+l.TunnelToken)
	}
	if os.Getenv("RUST_BACKTRACE") == "" {
		env = append(env, "RUST_BACKTRACE=1")
	}
	return env
}

// Box is the client's start. It refuses a login that isn't one line of the
// expected characters each.
func (l Launch) Box() (launch.Box, error) {
	if !realmPattern.MatchString(l.Realm) {
		return launch.Box{}, fmt.Errorf("the realm address %q isn't one the client takes", l.Realm)
	}
	if !accountPattern.MatchString(l.Account) {
		return launch.Box{}, errors.New("the login service gave an account name the client can't take")
	}
	if !tokenPattern.MatchString(l.Ticket) {
		return launch.Box{}, errors.New("the login service gave a ticket the client can't take")
	}
	if l.TunnelToken != "" && !tokenPattern.MatchString(l.TunnelToken) {
		return launch.Box{}, errors.New("the login service gave a tunnel token the client can't take")
	}

	return launch.Box{
		Exe:         l.Client,
		Args:        Args(l.Realm),
		Dir:         filepath.Dir(l.Client),
		Env:         l.Env(),
		Drop:        inherited,
		Stdin:       l.Account + "\n" + l.Ticket + "\n",
		Output:      l.Log,
		NoConsole:   true,
		Resurrected: true,
		Prefix:      l.Prefix,
	}, nil
}
