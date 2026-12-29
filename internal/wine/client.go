package wine

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// A D2R client on Linux runs in the prefix Battle.net runs D2R in
// (launch.Box.Prefix), which may be Proton's: there it runs with the same
// Proton's Wine, as Proton sets it up, so it shares the prefix's wineserver
// with a Battle.net that may be running, and gets Direct3D 12 from the
// vkd3d-proton and DXVK that Proton put in the prefix. Proton's own launcher
// (proton run) would start it through steam.exe, which gives a console
// program a console of its own: the client's login, on its standard input,
// would never reach it.

// command is the wine to start a box with, its environment and where Wine's
// output goes: in the host's prefix, or in prefix with the Wine it needs,
// Proton's for a Proton prefix, else the host's.
func (h *Host) command(prefix string, parent, overrides []string) (wine string, env []string, log io.Writer, err error) {
	if prefix == "" {
		p, err := h.Prefix()
		if err != nil {
			return "", nil, nil, err
		}
		return p.Runtime.Wine, Env(parent, p.Dir, h.debugOr(p.Debug), overrides...), p.log(), nil
	}

	proton, err := ProtonOf(prefix)
	if err != nil {
		return "", nil, nil, err
	}
	overrides = append(overrides, nativeOverrides(prefix)...)
	log = h.Setup.Log
	if log == nil {
		log = io.Discard
	}
	if proton == "" {
		p, err := h.Prefix()
		if err != nil {
			return "", nil, nil, err
		}
		env = Env(parent, prefix, h.debugOr(p.Debug), overrides...)
		return p.Runtime.Wine, h.quietGraphics(env), log, nil
	}
	env = protonEnv(Env(parent, prefix, h.debugOr(h.Setup.Debug), overrides...), proton)
	return filepath.Join(proton, "bin", "wine"), h.quietGraphics(env), log, nil
}

// UsesProton reports whether a box in prefix runs with Proton's Wine, so it
// doesn't need the launcher's own set up.
func UsesProton(prefix string) bool {
	p, err := ProtonOf(prefix)
	return err == nil && p != ""
}

// ProtonOf returns the files folder of the Proton that made prefix, when
// prefix is Proton's (compatdata's pfx, whose config_info names that Proton),
// or "" for another prefix. It's an error when that Proton is gone.
func ProtonOf(prefix string) (string, error) {
	if prefix == "" || filepath.Base(prefix) != "pfx" {
		return "", nil
	}
	data, err := os.ReadFile(filepath.Join(filepath.Dir(prefix), "config_info"))
	if err != nil {
		return "", nil
	}
	// The first line is the prefix's version; the second, the fonts folder
	// of the Proton that made it, <Proton>/files/share/fonts/.
	lines := strings.Split(string(data), "\n")
	if len(lines) < 2 {
		return "", nil
	}
	fonts := strings.TrimRight(strings.TrimSpace(lines[1]), "/")
	files, ok := strings.CutSuffix(fonts, "/share/fonts")
	if !ok || !filepath.IsAbs(files) {
		return "", nil
	}
	if fi, err := os.Stat(filepath.Join(files, "bin", "wine")); err != nil || fi.IsDir() {
		return "", fmt.Errorf("the Proton that made the Wine prefix %s isn't installed any more (%s): install it again in Steam, or play Diablo II: Resurrected from Battle.net once to update the prefix", prefix, filepath.Dir(files))
	}
	return files, nil
}

// protonEnv is env, for prefix's Wine, with what Proton gives the games it
// runs: its own libraries and DLLs first, and fsync, as the rest of the
// prefix's programs have it (PROTON_NO_FSYNC=1 turns it off, as for Proton).
func protonEnv(env []string, proton string) []string {
	lib := filepath.Join(proton, "lib")
	ld := filepath.Join(lib, "x86_64-linux-gnu") + ":" + filepath.Join(lib, "i386-linux-gnu")
	if old := getenv(env, "LD_LIBRARY_PATH"); old != "" {
		ld += ":" + old
	}
	env = setenv(env, "LD_LIBRARY_PATH", ld)
	env = setenv(env, "WINEDLLPATH", filepath.Join(lib, "vkd3d")+":"+filepath.Join(lib, "wine"))
	if getenv(env, "PROTON_NO_FSYNC") == "1" {
		return unsetenv(env, "WINEFSYNC")
	}
	return setenv(env, "WINEFSYNC", "1")
}

// quietGraphics turns off DXVK's and vkd3d-proton's logging, as Proton
// does, unless Wine trace is on or the player set them.
func (h *Host) quietGraphics(env []string) []string {
	if h.tracing() {
		return env
	}
	for _, k := range []string{"DXVK_LOG_LEVEL", "VKD3D_DEBUG", "VKD3D_SHADER_DEBUG"} {
		if getenv(env, k) == "" {
			env = append(env, k+"=none")
		}
	}
	return env
}

// graphicsDLLs are the Direct3D DLLs DXVK and vkd3d-proton replace.
var graphicsDLLs = []string{"dxgi", "d3d11", "d3d10core", "d3d12", "d3d12core"}

// nativeOverrides has the prefix's own Direct3D DLLs win over Wine's, for
// those of graphicsDLLs it holds that aren't Wine's builtins: DXVK and
// vkd3d-proton, which Proton, Lutris or the player put there. Proton turns
// them on with WINEDLLOVERRIDES when it runs a game, not in the registry,
// and Wine's own d3d12 finds no adapter for the client.
func nativeOverrides(prefix string) []string {
	var native []string
	for _, dll := range graphicsDLLs {
		if isNative(filepath.Join(prefix, "drive_c", "windows", "system32", dll+".dll")) {
			native = append(native, dll)
		}
	}
	if len(native) == 0 {
		return nil
	}
	return []string{strings.Join(native, ",") + "=n"}
}

// builtinMark is what Wine writes into the DOS header of its own PE DLLs.
var builtinMark = []byte("Wine builtin DLL")

// isNative reports whether path is a DLL that isn't one of Wine's builtins.
func isNative(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()

	head := make([]byte, 0x40+len(builtinMark))
	if _, err := io.ReadFull(f, head); err != nil {
		return false
	}
	return bytes.HasPrefix(head, []byte("MZ")) && !bytes.Equal(head[0x40:], builtinMark)
}

func getenv(env []string, key string) string {
	for i := len(env) - 1; i >= 0; i-- {
		if k, v, ok := strings.Cut(env[i], "="); ok && k == key {
			return v
		}
	}
	return ""
}

func unsetenv(env []string, key string) []string {
	return slices.DeleteFunc(env, func(kv string) bool {
		k, _, _ := strings.Cut(kv, "=")
		return k == key
	})
}

func setenv(env []string, key, value string) []string {
	return append(unsetenv(env, key), key+"="+value)
}
