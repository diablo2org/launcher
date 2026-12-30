//go:build darwin

package wine

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/diablo2org/launcher/internal/launch"
)

func writeBin(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func fakeBottle(t *testing.T, dir string) string {
	t.Helper()
	os.MkdirAll(filepath.Join(dir, "drive_c"), 0o755)
	os.WriteFile(filepath.Join(dir, "system.reg"), []byte("WINE REGISTRY Version 2\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "user.reg"), []byte("WINE REGISTRY Version 2\n"), 0o644)
	return dir
}

func TestBottleKind(t *testing.T) {
	root := t.TempDir()
	cx := fakeBottle(t, filepath.Join(root, "Library", "Application Support", "CrossOver", "Bottles", "Battle.net"))
	os.WriteFile(filepath.Join(cx, "cxbottle.conf"), []byte("[Bottle]\n"), 0o644)
	if got := bottleKind(cx); got != "crossover" {
		t.Errorf("CrossOver bottle = %q", got)
	}
	whisky := fakeBottle(t, filepath.Join(root, "Library", "Containers", "com.isaacmarovitz.Whisky", "Bottles", "D2R"))
	os.WriteFile(filepath.Join(whisky, "Metadata.plist"), []byte("plist"), 0o644)
	if got := bottleKind(whisky); got != "whisky" {
		t.Errorf("Whisky bottle = %q", got)
	}
	plain := fakeBottle(t, filepath.Join(root, ".wine"))
	if got := bottleKind(plain); got != "" {
		t.Errorf("plain prefix = %q", got)
	}
}

func TestClientRuntime(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	apps := filepath.Join(root, "Applications")
	cxWine := filepath.Join(apps, "CrossOver.app", "Contents", "SharedSupport", "CrossOver", "bin", "wine")
	writeBin(t, cxWine)
	whiskyWine := filepath.Join(home, "Library", "Application Support", "com.isaacmarovitz.Whisky", "Libraries", "Wine", "bin", "wine64")
	writeBin(t, whiskyWine)
	gptk := filepath.Join(root, "gptk")
	writeBin(t, filepath.Join(gptk, "bin", "wine64"))
	os.MkdirAll(filepath.Join(gptk, "lib", "external", "D3DMetal.framework"), 0o755)

	s := clientSearchPaths{home: home, apps: []string{apps}, gptk: []string{gptk}, path: ""}

	cx := fakeBottle(t, filepath.Join(home, "Library", "Application Support", "CrossOver", "Bottles", "Battle.net"))
	os.WriteFile(filepath.Join(cx, "cxbottle.conf"), []byte("[Bottle]\n"), 0o644)
	c, err := clientRuntime(cx, s)
	if err != nil {
		t.Fatal(err)
	}
	if c.Wine != cxWine || c.Kind != "crossover" || !slices.Equal(c.Args, []string{"--bottle", "Battle.net"}) {
		t.Errorf("CrossOver runtime = %+v", c)
	}

	whisky := fakeBottle(t, filepath.Join(home, "Library", "Containers", "com.isaacmarovitz.Whisky", "Bottles", "D2R"))
	c, err = clientRuntime(whisky, s)
	if err != nil {
		t.Fatal(err)
	}
	if c.Wine != whiskyWine || c.Kind != "whisky" {
		t.Errorf("Whisky runtime = %+v", c)
	}

	plain := fakeBottle(t, filepath.Join(home, ".wine"))
	c, err = clientRuntime(plain, s)
	if err != nil {
		t.Fatal(err)
	}
	if c.Kind != "gptk" || c.Wine != filepath.Join(gptk, "bin", "wine64") {
		t.Errorf("plain prefix runtime = %+v", c)
	}

	env := ClientEnv([]string{"HOME=" + home, "WINEPREFIX=/tmp/other", "D2R_GAME=Z:\\game"}, plain, "", c)
	for _, want := range []string{
		"WINEPREFIX=" + plain,
		"CX_ACTIVE_GRAPHICS_BACKEND=d3dmetal",
	} {
		if !slices.Contains(env, want) {
			t.Errorf("env %q lacks %s", env, want)
		}
	}
	if slices.Contains(env, "WINEPREFIX=/tmp/other") {
		t.Errorf("kept the player's WINEPREFIX: %q", env)
	}
	foundLib := false
	for _, kv := range env {
		if strings.HasPrefix(kv, "DYLD_FALLBACK_LIBRARY_PATH=") && strings.Contains(kv, filepath.Join(gptk, "lib", "external")) {
			foundLib = true
		}
	}
	if !foundLib {
		t.Errorf("D3DMetal isn't on DYLD_FALLBACK_LIBRARY_PATH: %q", env)
	}

	// CrossOver env names the bottle.
	c, _ = clientRuntime(cx, s)
	env = ClientEnv([]string{"HOME=" + home}, cx, "", c)
	for _, want := range []string{"CX_BOTTLE=Battle.net", "WINEPREFIX=" + cx, "CX_ROOT=" + filepath.Join(apps, "CrossOver.app", "Contents", "SharedSupport", "CrossOver")} {
		if !slices.Contains(env, want) {
			t.Errorf("CrossOver env %q lacks %s", env, want)
		}
	}

	// Command construction: wine --bottle, then the client, never Game.exe's -w.
	b := launch.Box{Exe: "/games/d2r-client.exe", Args: []string{"realm", "--server", "hf-realm.diablo2.org", "--ticket-stdin"}, Resurrected: true, Prefix: cx}
	args, overrides := startArgs(b)
	if !slices.Equal(args, b.Args) || len(overrides) != 0 {
		t.Errorf("D2R startArgs = %q %q", args, overrides)
	}
	cmd := append(append([]string{}, c.Args...), append([]string{b.Exe}, args...)...)
	want := []string{"--bottle", "Battle.net", b.Exe, "realm", "--server", "hf-realm.diablo2.org", "--ticket-stdin"}
	if !slices.Equal(cmd, want) {
		t.Errorf("command = %q, want %q", cmd, want)
	}
}

func TestClientRuntimeMissing(t *testing.T) {
	s := clientSearchPaths{home: t.TempDir(), apps: []string{t.TempDir()}, gptk: nil, path: ""}
	cx := fakeBottle(t, filepath.Join(t.TempDir(), "CrossOver", "Bottles", "Battle.net"))
	os.WriteFile(filepath.Join(cx, "cxbottle.conf"), []byte("[Bottle]\n"), 0o644)
	if _, err := clientRuntime(cx, s); err == nil || !strings.Contains(err.Error(), "CrossOver isn't installed") {
		t.Errorf("missing CrossOver = %v", err)
	}
	plain := fakeBottle(t, filepath.Join(t.TempDir(), "wine"))
	if _, err := clientRuntime(plain, s); err != ErrNoClientWine {
		t.Errorf("no Wine = %v", err)
	}
}
