package core

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/diablo2org/launcher/internal/basegame"
)

func TestBaseSetupUnavailable(t *testing.T) {
	h := newHarness(t)

	s := h.m.BaseSetup()
	if s.Available || s.Unavailable == "" {
		t.Errorf("no installer, but %+v", s)
	}
	if s.DefaultVersion != "1.14d" || len(s.Versions) == 0 {
		t.Errorf("versions %q, default %q", s.Versions, s.DefaultVersion)
	}

	if _, err := h.m.InstallBase(context.Background(), basegame.Options{}, nil); err == nil {
		t.Error("installed with no installer")
	}
}

func TestInstallBase(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in legacy-dl is a shell script")
	}
	h := newHarness(t)

	// Writes the archives into --game, relative to where it's run.
	exe := filepath.Join(t.TempDir(), "blizzard-legacy-dl")
	script := `#!/bin/sh
while [ $# -gt 0 ]; do [ "$1" = --game ] && game="$2"; shift; done
mkdir -p "$game"
for a in d2data d2sfx d2speech d2exp; do echo mpq > "$game/$a.mpq"; done
echo "the game is in $game" >&2
`
	if err := os.WriteFile(exe, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	root := t.TempDir()
	h.m.SetBaseInstaller(BaseInstaller{
		Installer:  basegame.Installer{Exe: exe, CacheDir: filepath.Join(root, "cache", "legacy-dl")},
		DefaultDir: filepath.Join(root, "Diablo II"),
	})

	s := h.m.BaseSetup()
	if !s.Available || s.DefaultDir != suggestDir(h.m.Base(), filepath.Join(root, "Diablo II")) || s.Owner == "" {
		t.Fatalf("setup %+v", s)
	}

	base := filepath.Join(root, "Diablo II")
	o := basegame.Options{BaseDir: base, ClassicKey: "BCDE2467FGHJ89KM", ExpansionKey: "PRTVWX246789BCDEFGHJKMNPRT"}
	if _, err := h.m.InstallBase(context.Background(), o, nil); err != nil {
		t.Fatal(err)
	}
	if h.m.Base() != base {
		t.Errorf("base = %q, want the new install", h.m.Base())
	}
	if r, _, err := h.m.CheckBase(); err != nil || !r.OK() {
		t.Errorf("new base: %+v, %v", r, err)
	}

	// The choice is saved.
	state, err := h.store.Load()
	if err != nil || state.BasePath != base {
		t.Errorf("saved base %q, %v", state.BasePath, err)
	}
}

// An install whose folder can't be saved is still the Diablo II folder for
// now, and says so, rather than reading as a failed install.
func TestInstallBaseNotSaved(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in legacy-dl is a shell script")
	}
	h := newHarness(t)

	exe := filepath.Join(t.TempDir(), "blizzard-legacy-dl")
	script := `#!/bin/sh
while [ $# -gt 0 ]; do [ "$1" = --game ] && game="$2"; shift; done
mkdir -p "$game"
for a in d2data d2sfx d2speech d2exp; do echo mpq > "$game/$a.mpq"; done
`
	os.WriteFile(exe, []byte(script), 0o755)
	root := t.TempDir()
	h.m.SetBaseInstaller(BaseInstaller{Installer: basegame.Installer{Exe: exe, CacheDir: filepath.Join(root, "cache")}})

	// The data folder can't be written.
	os.Chmod(h.store.Dir(), 0o555)
	t.Cleanup(func() { os.Chmod(h.store.Dir(), 0o755) })

	base := filepath.Join(root, "Diablo II")
	_, err := h.m.InstallBase(context.Background(), basegame.Options{BaseDir: base, ClassicKey: "BCDE2467FGHJ89KM", ExpansionKey: "PRTVWX246789BCDEFGHJKMNPRT"}, nil)
	if !errors.Is(err, ErrBaseNotSaved) {
		t.Fatalf("err = %v, want ErrBaseNotSaved", err)
	}
	if h.m.Base() != base {
		t.Errorf("base = %q, want the new install kept", h.m.Base())
	}
}

func TestSuggestDir(t *testing.T) {
	if got := suggestDir("", "/data/Diablo II"); got != "/data/Diablo II" {
		t.Errorf("no base: %s", got)
	}
	games := t.TempDir()
	base := filepath.Join(games, "Diablo II")
	beside := filepath.Join(games, "Diablo II (Launcher)")
	// A chosen folder that's missing or empty can take the install (arolds).
	if got := suggestDir(base, "/data/Diablo II"); got != base {
		t.Errorf("missing base: %s, want %s", got, base)
	}
	os.MkdirAll(base, 0o755)
	if got := suggestDir(base, "/data/Diablo II"); got != base {
		t.Errorf("empty base: %s, want %s", got, base)
	}
	// One holding a game, or anything else, gets a new folder beside it.
	os.WriteFile(filepath.Join(base, "d2data.mpq"), nil, 0o644)
	if got := suggestDir(base, "/data/Diablo II"); got != beside {
		t.Errorf("base with a game: %s, want %s", got, beside)
	}
	os.Remove(filepath.Join(base, "d2data.mpq"))
	os.WriteFile(filepath.Join(base, "notes.txt"), nil, 0o644)
	if got := suggestDir(base, "/data/Diablo II"); got != beside {
		t.Errorf("base with other files: %s, want %s", got, beside)
	}
	os.WriteFile(filepath.Join(base, ".launcher-installing"), nil, 0o644)
	if got := suggestDir(base, "/data/Diablo II"); got != base {
		t.Errorf("unfinished install: %s, want %s", got, base)
	}
}
