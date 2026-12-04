package wine

import (
	"slices"
	"strings"
)

// DefaultDebug turns off Wine's trace, fixme and warning output, which is
// noisy and slow, but keeps its error lines (an unhandled exception, a DLL
// that won't load), so wine.log can say why a game closed.
const DefaultDebug = "-all,err+all"

// TraceDebug is WINEDEBUG with Wine trace on, for a game that hangs with
// nothing in wine.log: on top of DefaultDebug, every exception and how it
// was handled (seh), each DLL loaded or unloaded (loaddll, module), process
// and thread starts and ends (process, thread), and the time on every line
// (timestamp), so the last lines show where it stopped.
const TraceDebug = DefaultDebug + ",+seh,+loaddll,+module,+process,+thread,+timestamp"

// baseOverrides stops Wine offering to install Mono and Gecko: neither is
// needed by the game, and the prompts would appear on first run.
const baseOverrides = "mscoree,mshtml="

// Env is the environment every Wine call runs with: the parent's, minus any
// Wine variables of the player's own, plus the prefix and the launcher's
// settings. debug "" means DefaultDebug; overrides are added to the base
// DLL overrides, such as "ddraw=n,b".
func Env(parent []string, prefix, debug string, overrides ...string) []string {
	if debug == "" {
		debug = DefaultDebug
	}

	env := slices.DeleteFunc(slices.Clone(parent), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		switch name {
		case "WINEPREFIX", "WINEDEBUG", "WINEDLLOVERRIDES", "WINEARCH", "WINELOADER", "WINESERVER", "MVK_CONFIG_LOG_LEVEL":
			return true
		}
		return false
	})

	dlls := append([]string{baseOverrides}, overrides...)
	return append(env,
		"WINEPREFIX="+prefix,
		"WINEDEBUG="+debug,
		"WINEDLLOVERRIDES="+strings.Join(dlls, ";"),
		// macOS Wine's MoltenVK otherwise lists every Vulkan extension to
		// stderr on each start, which would fill the log.
		"MVK_CONFIG_LOG_LEVEL=0",
	)
}
