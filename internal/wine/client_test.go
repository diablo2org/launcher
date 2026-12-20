package wine

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/diablo2org/launcher/internal/launch"
)

// fakeProtonPrefix makes a Proton compatdata with its pfx, made by a Proton
// whose wine is the script given, and returns the pfx and Proton's files
// folder.
func fakeProtonPrefix(t *testing.T, wineScript string) (prefix, files string) {
	t.Helper()
	files = filepath.Join(t.TempDir(), "Proton - Experimental", "files")
	os.MkdirAll(filepath.Join(files, "bin"), 0o755)
	os.WriteFile(filepath.Join(files, "bin", "wine"), []byte(wineScript), 0o755)

	compat := filepath.Join(t.TempDir(), "compatdata")
	prefix = filepath.Join(compat, "pfx")
	os.MkdirAll(filepath.Join(prefix, "drive_c", "windows", "system32"), 0o755)
	os.WriteFile(filepath.Join(compat, "config_info"), []byte("11.0-100\n"+files+"/share/fonts/\n"+files+"/lib/\n"), 0o644)
	return prefix, files
}

// dll writes a PE DLL into the prefix's system32: Wine's builtin or not.
func dll(t *testing.T, prefix, name string, builtin bool) {
	t.Helper()
	data := make([]byte, 0x200)
	copy(data, "MZ")
	if builtin {
		copy(data[0x40:], builtinMark)
	} else {
		// DXVK's dxgi has the words in its code, not its header.
		copy(data[0x100:], builtinMark)
	}
	os.WriteFile(filepath.Join(prefix, "drive_c", "windows", "system32", name+".dll"), data, 0o644)
}

func TestProtonOf(t *testing.T) {
	prefix, files := fakeProtonPrefix(t, "#!/bin/sh\n")
	if got, err := ProtonOf(prefix); err != nil || got != files {
		t.Errorf("ProtonOf = %q, %v, want %q", got, err, files)
	}
	if !UsesProton(prefix) {
		t.Error("UsesProton = false")
	}

	// A prefix that isn't Proton's.
	plain := filepath.Join(t.TempDir(), "wine")
	os.MkdirAll(filepath.Join(plain, "drive_c"), 0o755)
	if got, err := ProtonOf(plain); got != "" || err != nil {
		t.Errorf("ProtonOf(plain) = %q, %v", got, err)
	}
	if got, err := ProtonOf(""); got != "" || err != nil {
		t.Errorf("ProtonOf(\"\") = %q, %v", got, err)
	}

	// The Proton that made it was removed.
	os.RemoveAll(files)
	if got, err := ProtonOf(prefix); got != "" || err == nil || !strings.Contains(err.Error(), "isn't installed any more") {
		t.Errorf("ProtonOf without its Proton = %q, %v", got, err)
	}
	if UsesProton(prefix) {
		t.Error("UsesProton with its Proton gone")
	}
}

// Only the prefix's own Direct3D DLLs that aren't Wine's builtins are made
// native.
func TestNativeOverrides(t *testing.T) {
	prefix, _ := fakeProtonPrefix(t, "#!/bin/sh\n")
	if got := nativeOverrides(prefix); got != nil {
		t.Errorf("no DLLs: %q", got)
	}
	dll(t, prefix, "dxgi", false)
	dll(t, prefix, "d3d12", false)
	dll(t, prefix, "d3d12core", false)
	dll(t, prefix, "d3d11", true)
	os.WriteFile(filepath.Join(prefix, "drive_c", "windows", "system32", "d3d10core.dll"), []byte("MZ"), 0o644)
	if got := nativeOverrides(prefix); !slices.Equal(got, []string{"dxgi,d3d12,d3d12core=n"}) {
		t.Errorf("nativeOverrides = %q", got)
	}
}

func TestProtonEnv(t *testing.T) {
	env := protonEnv([]string{"PATH=/usr/bin", "LD_LIBRARY_PATH=/opt/lib", "WINEDLLPATH=/old"}, "/p/files")
	want := []string{
		"PATH=/usr/bin",
		"LD_LIBRARY_PATH=/p/files/lib/x86_64-linux-gnu:/p/files/lib/i386-linux-gnu:/opt/lib",
		"WINEDLLPATH=/p/files/lib/vkd3d:/p/files/lib/wine",
		"WINEFSYNC=1",
	}
	if !slices.Equal(env, want) {
		t.Errorf("protonEnv =\n%q\nwant\n%q", env, want)
	}
	env = protonEnv([]string{"PROTON_NO_FSYNC=1", "WINEFSYNC=1"}, "/p/files")
	if getenv(env, "WINEFSYNC") != "" {
		t.Errorf("PROTON_NO_FSYNC=1 kept fsync: %q", env)
	}
}

// A box with its own Proton prefix starts there with that Proton's Wine,
// and needs nothing of the host's set up.
func TestStartInProtonPrefix(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in wine is a shell script")
	}
	prefix, files := fakeProtonPrefix(t, `#!/bin/sh
echo "wine=$0 $*"
read account
echo "account=$account prefix=$WINEPREFIX fsync=$WINEFSYNC dlls=$WINEDLLOVERRIDES dllpath=$WINEDLLPATH dxvk=$DXVK_LOG_LEVEL"
exit 0
`)
	dll(t, prefix, "dxgi", false)
	dll(t, prefix, "d3d12", false)
	t.Setenv("WINEFSYNC", "")
	t.Setenv("DXVK_LOG_LEVEL", "")

	h := &Host{}
	dir := t.TempDir()
	out := filepath.Join(dir, "d2r-client.log")
	ended := make(chan struct{})
	err := h.Start(launch.Box{
		Exe: filepath.Join(dir, "d2r-client.exe"), Args: []string{"realm"}, Dir: dir,
		Stdin: "dc42\nt1\n", Output: out, Resurrected: true, Prefix: prefix,
		Ended: func(uint32) { close(ended) },
	})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-ended:
	case <-time.After(10 * time.Second):
		t.Fatal("the client never ended")
	}

	data, _ := os.ReadFile(out)
	want := "wine=" + filepath.Join(files, "bin", "wine") + " " + filepath.Join(dir, "d2r-client.exe") + " realm\n" +
		"account=dc42 prefix=" + prefix + " fsync=1 dlls=" + baseOverrides + ";dxgi,d3d12=n" +
		" dllpath=" + files + "/lib/vkd3d:" + files + "/lib/wine dxvk=none\n"
	if string(data) != want {
		t.Errorf("d2r-client.log =\n%s\nwant\n%s", data, want)
	}

	// A plain prefix needs the host's Wine.
	plain := filepath.Join(t.TempDir(), "wine")
	if err := h.Start(launch.Box{Exe: "x.exe", Dir: dir, Prefix: plain}); err != ErrNotReady {
		t.Errorf("plain prefix without the host's Wine = %v", err)
	}
}
