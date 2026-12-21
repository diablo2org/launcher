//go:build darwin

package wine

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/diablo2org/launcher/internal/launch"
)

// A D2R client on macOS runs in the CrossOver, Whisky or Wine bottle
// Battle.net runs D2R in (launch.Box.Prefix). The launcher's own Wine is
// for 1.14d's Game.exe and has no Direct3D 12; D2R needs CrossOver,
// Whisky/GPTK with D3DMetal, or another 64-bit Wine that can.

// ErrNoClientWine is a D2R client started without a Wine that can run it.
var ErrNoClientWine = fmt.Errorf("install CrossOver or Whisky, with Game Porting Toolkit's D3DMetal, to play Diablo II: Resurrected clients on this Mac")

// Client is the Wine a D2R client starts with in a bottle.
type Client struct {
	// Wine is the wine or wine64 binary.
	Wine string
	// Args are placed before the client's program, such as CrossOver's
	// --bottle.
	Args []string
	// Kind is crossover, whisky, gptk or wine, for the environment.
	Kind string
	// Root is CrossOver's SharedSupport/CrossOver folder, or Whisky's or
	// GPTK's Wine folder.
	Root string
}

// clientSearch is where ClientRuntime looks. Tests replace it.
var clientSearch = defaultClientSearch

type clientSearchPaths struct {
	home string
	apps []string
	gptk []string
	path string
}

func defaultClientSearch() clientSearchPaths {
	home, _ := os.UserHomeDir()
	apps := []string{"/Applications"}
	if home != "" {
		apps = append(apps, filepath.Join(home, "Applications"))
	}
	return clientSearchPaths{
		home: home,
		apps: apps,
		gptk: []string{
			"/usr/local/opt/game-porting-toolkit",
			"/opt/homebrew/opt/game-porting-toolkit",
			"/usr/local/game-porting-toolkit",
		},
		path: os.Getenv("PATH"),
	}
}

// CheckClientRuntime reports whether a D2R client can start in prefix.
func CheckClientRuntime(prefix string) error {
	_, err := ClientRuntime(prefix)
	return err
}

// resurrectedCommand is the Wine, arguments and environment for a D2R
// client in b.Prefix.
func (h *Host) resurrectedCommand(b launch.Box, parent []string) (wine string, extra []string, env []string, log io.Writer, err error) {
	if b.Prefix == "" {
		return "", nil, nil, nil, fmt.Errorf("choose the Wine prefix or bottle you run Diablo II: Resurrected in from Battle.net, in Settings, General")
	}
	c, err := ClientRuntime(b.Prefix)
	if err != nil {
		return "", nil, nil, nil, err
	}
	log = h.Setup.Log
	if log == nil {
		log = io.Discard
	}
	debug := DefaultDebug
	if h.tracing() {
		debug = TraceDebug
	}
	return c.Wine, c.Args, ClientEnv(parent, b.Prefix, debug, c), log, nil
}

// ClientRuntime is the Wine to start a D2R client with in prefix.
func ClientRuntime(prefix string) (Client, error) {
	return clientRuntime(prefix, clientSearch())
}

func clientRuntime(prefix string, s clientSearchPaths) (Client, error) {
	switch bottleKind(prefix) {
	case "crossover":
		if c, ok := crossoverClient(prefix, s); ok {
			return c, nil
		}
		return Client{}, fmt.Errorf("CrossOver isn't installed, so the bottle %s can't start a Diablo II: Resurrected client: install CrossOver, or choose another bottle in Settings, General", prefix)
	case "whisky":
		if c, ok := whiskyClient(s); ok {
			return c, nil
		}
		return Client{}, fmt.Errorf("Whisky isn't installed, so the bottle %s can't start a Diablo II: Resurrected client: install Whisky and Game Porting Toolkit, or choose another bottle in Settings, General", prefix)
	}
	if c, ok := gptkClient(s); ok {
		return c, nil
	}
	if c, ok := whiskyClient(s); ok {
		return c, nil
	}
	if c, ok := crossoverClient(prefix, s); ok {
		return c, nil
	}
	if c, ok := pathClient(s); ok {
		return c, nil
	}
	return Client{}, ErrNoClientWine
}

// bottleKind is crossover or whisky when prefix is that app's bottle, else "".
func bottleKind(prefix string) string {
	if prefix == "" {
		return ""
	}
	if fileExists(filepath.Join(prefix, "cxbottle.conf")) {
		return "crossover"
	}
	clean := filepath.ToSlash(prefix)
	switch {
	case strings.Contains(clean, "/CrossOver/Bottles/"):
		return "crossover"
	case strings.Contains(clean, "/Whisky/Bottles/"),
		strings.Contains(clean, "/com.isaacmarovitz.Whisky/Bottles/"):
		return "whisky"
	}
	if fileExists(filepath.Join(prefix, "Metadata.plist")) && fileExists(filepath.Join(prefix, "drive_c")) {
		return "whisky"
	}
	return ""
}

func crossoverClient(prefix string, s clientSearchPaths) (Client, bool) {
	for _, app := range s.apps {
		for _, name := range []string{"CrossOver.app", "CrossOver Preview.app"} {
			root := filepath.Join(app, name, "Contents", "SharedSupport", "CrossOver")
			wine := filepath.Join(root, "bin", "wine")
			if !fileExists(wine) {
				continue
			}
			c := Client{Wine: wine, Kind: "crossover", Root: root}
			if bottle := filepath.Base(prefix); bottle != "" && bottle != "." && bottle != string(filepath.Separator) {
				c.Args = []string{"--bottle", bottle}
			}
			return c, true
		}
	}
	// cxstart starts a bottle the same way when wine isn't beside it.
	for _, app := range s.apps {
		cxstart := filepath.Join(app, "CrossOver.app", "Contents", "SharedSupport", "CrossOver", "bin", "cxstart")
		if fileExists(cxstart) {
			c := Client{Wine: cxstart, Kind: "crossover", Root: filepath.Dir(filepath.Dir(cxstart))}
			if bottle := filepath.Base(prefix); bottle != "" {
				c.Args = []string{"--bottle", bottle}
			}
			return c, true
		}
	}
	return Client{}, false
}

func whiskyClient(s clientSearchPaths) (Client, bool) {
	if s.home == "" {
		return Client{}, false
	}
	roots := []string{
		filepath.Join(s.home, "Library", "Application Support", "com.isaacmarovitz.Whisky", "Libraries", "Wine"),
		filepath.Join(s.home, "Library", "Application Support", "Whisky", "Libraries", "Wine"),
	}
	for _, root := range roots {
		for _, name := range []string{"wine64", "wine"} {
			wine := filepath.Join(root, "bin", name)
			if fileExists(wine) {
				return Client{Wine: wine, Kind: "whisky", Root: root}, true
			}
		}
	}
	return Client{}, false
}

func gptkClient(s clientSearchPaths) (Client, bool) {
	for _, root := range s.gptk {
		for _, name := range []string{"wine64", "wine"} {
			wine := filepath.Join(root, "bin", name)
			if fileExists(wine) {
				return Client{Wine: wine, Kind: "gptk", Root: root}, true
			}
		}
	}
	return Client{}, false
}

func pathClient(s clientSearchPaths) (Client, bool) {
	if s.path == "" {
		return Client{}, false
	}
	for _, dir := range filepath.SplitList(s.path) {
		for _, name := range []string{"wine64", "wine"} {
			wine := filepath.Join(dir, name)
			if fileExists(wine) {
				return Client{Wine: wine, Kind: "wine", Root: filepath.Dir(dir)}, true
			}
		}
	}
	// LookPath uses the process PATH; tests pass their own.
	if wine, err := exec.LookPath("wine64"); err == nil && s.path == os.Getenv("PATH") {
		return Client{Wine: wine, Kind: "wine", Root: filepath.Dir(filepath.Dir(wine))}, true
	}
	return Client{}, false
}

// ClientEnv is the environment a D2R client runs with in prefix: the
// parent's, minus Wine variables of the player's own, plus the bottle and
// the runtime's libraries. D2R_* secrets in parent must already be dropped.
func ClientEnv(parent []string, prefix, debug string, c Client) []string {
	if debug == "" {
		debug = DefaultDebug
	}
	env := Env(parent, prefix, debug)
	switch c.Kind {
	case "crossover":
		env = setenv(env, "CX_ROOT", c.Root)
		env = setenv(env, "CX_BOTTLE", filepath.Base(prefix))
		if dir := crossoverBottles(prefix); dir != "" {
			env = setenv(env, "CX_BOTTLE_PATH", dir)
		}
	case "whisky", "gptk":
		env = appendLibraryPath(env, filepath.Join(c.Root, "lib"))
		env = appendLibraryPath(env, filepath.Join(c.Root, "lib", "external"))
	}
	if d3d := d3dMetal(c); d3d != "" {
		env = appendLibraryPath(env, d3d)
		if getenv(env, "CX_ACTIVE_GRAPHICS_BACKEND") == "" {
			env = setenv(env, "CX_ACTIVE_GRAPHICS_BACKEND", "d3dmetal")
		}
	}
	return env
}

func crossoverBottles(prefix string) string {
	clean := filepath.Clean(prefix)
	if filepath.Base(filepath.Dir(clean)) == "Bottles" {
		return filepath.Dir(clean)
	}
	return ""
}

// d3dMetal is the folder holding D3DMetal.framework beside Wine, or "".
func d3dMetal(c Client) string {
	candidates := []string{
		filepath.Join(c.Root, "lib", "external"),
		filepath.Join(c.Root, "lib"),
		filepath.Join(filepath.Dir(c.Wine), "..", "lib", "external"),
		filepath.Join(filepath.Dir(c.Wine), "..", "lib"),
	}
	for _, dir := range candidates {
		if fileExists(filepath.Join(dir, "D3DMetal.framework")) {
			return dir
		}
	}
	return ""
}

func appendLibraryPath(env []string, dir string) []string {
	if dir == "" || !fileExists(dir) {
		return env
	}
	old := getenv(env, "DYLD_FALLBACK_LIBRARY_PATH")
	if old == "" {
		return setenv(env, "DYLD_FALLBACK_LIBRARY_PATH", dir)
	}
	if strings.Contains(old, dir) {
		return env
	}
	return setenv(env, "DYLD_FALLBACK_LIBRARY_PATH", dir+":"+old)
}

func getenv(env []string, key string) string {
	for i := len(env) - 1; i >= 0; i-- {
		if k, v, ok := strings.Cut(env[i], "="); ok && k == key {
			return v
		}
	}
	return ""
}

func setenv(env []string, key, value string) []string {
	out := make([]string, 0, len(env)+1)
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		if k != key {
			out = append(out, kv)
		}
	}
	return append(out, key+"="+value)
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
