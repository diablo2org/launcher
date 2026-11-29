package install

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/diablo2org/launcher/internal/spec"
)

func sum(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

func TestPlaceBaseFiles(t *testing.T) {
	base := t.TempDir()
	server := filepath.Join(base, "hellforged")
	os.WriteFile(filepath.Join(base, "Game.exe"), []byte("game 1.14d"), 0o644)
	os.WriteFile(filepath.Join(base, "Patch_D2.mpq"), []byte("patch 1.14d"), 0o644)

	files := []spec.BaseFile{
		{Path: "Game.exe", SHA256: sum("game 1.14d")},
		// The install names it Patch_D2.mpq; found whatever the case.
		{Path: "patch_d2.mpq", SHA256: sum("patch 1.14d")},
	}
	if err := PlaceBaseFiles(base, server, files); err != nil {
		t.Fatal(err)
	}
	src, _ := os.Stat(filepath.Join(base, "Game.exe"))
	dst, err := os.Stat(filepath.Join(server, "Game.exe"))
	if err != nil || !os.SameFile(src, dst) {
		t.Errorf("Game.exe not linked: %v", err)
	}
	if data, _ := os.ReadFile(filepath.Join(server, "patch_d2.mpq")); string(data) != "patch 1.14d" {
		t.Errorf("patch_d2.mpq = %q", data)
	}

	// Again: already in place, nothing to do.
	if err := PlaceBaseFiles(base, server, files); err != nil {
		t.Errorf("second run: %v", err)
	}

	// Another version in the install is refused, naming the file.
	os.Remove(filepath.Join(base, "Game.exe"))
	os.WriteFile(filepath.Join(base, "Game.exe"), []byte("game 1.14b"), 0o644)
	var be *BaseFileError
	if err := PlaceBaseFiles(base, server, files); !errors.As(err, &be) || be.Path != "Game.exe" || be.Missing {
		t.Errorf("wrong version err = %v", err)
	}

	// No file at all.
	os.Remove(filepath.Join(base, "Game.exe"))
	if err := PlaceBaseFiles(base, server, files); !errors.As(err, &be) || !be.Missing {
		t.Errorf("missing err = %v", err)
	}
}

func TestPlaceBaseFilesReplacesOddNames(t *testing.T) {
	base := t.TempDir()
	server := filepath.Join(base, "hf")
	os.MkdirAll(server, 0o755)
	os.WriteFile(filepath.Join(base, "Game.exe"), []byte("game 1.14d"), 0o644)
	files := []spec.BaseFile{{Path: "Game.exe", SHA256: sum("game 1.14d")}}

	// A symlink, even one to a file with the right content, is replaced by
	// a real file.
	elsewhere := filepath.Join(t.TempDir(), "Game.exe")
	os.WriteFile(elsewhere, []byte("game 1.14d"), 0o644)
	if err := os.Symlink(elsewhere, filepath.Join(server, "Game.exe")); err != nil {
		t.Skip("no symlinks here:", err)
	}
	if err := PlaceBaseFiles(base, server, files); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(filepath.Join(server, "Game.exe")); err != nil || !fi.Mode().IsRegular() {
		t.Errorf("Game.exe after placing: %v, %v", fi, err)
	}

	// Already in place: nothing to do.
	if todo, err := BaseFilesToPlace(base, server, files); err != nil || len(todo) != 0 {
		t.Errorf("to place = %v, %v", todo, err)
	}
	os.Remove(filepath.Join(server, "Game.exe"))
	if todo, _ := BaseFilesToPlace(base, server, files); len(todo) != 1 {
		t.Errorf("to place after removal = %v", todo)
	}

	// Another version in the install can't be fixed by an update.
	os.WriteFile(filepath.Join(base, "Game.exe"), []byte("game 1.13c"), 0o644)
	var be *BaseFileError
	if _, err := BaseFilesToPlace(base, server, files); !errors.As(err, &be) {
		t.Errorf("wrong version err = %v", err)
	}
}

func TestBaseFileOtherErrorsKeepTheName(t *testing.T) {
	// A base folder that can't be read isn't reported as the file missing.
	_, err := BaseFilesToPlace(filepath.Join(t.TempDir(), "gone"), t.TempDir(), []spec.BaseFile{{Path: "Game.exe", SHA256: sum("x")}})
	var be *BaseFileError
	if errors.As(err, &be) && !be.Missing {
		t.Errorf("err = %v", err)
	}
	if err == nil {
		t.Error("no error for an unreadable base")
	}
}

// A file the server accepts in more than one build (patch_d2.mpq as each
// installer rebuilds it) is placed from any of them, and nothing else.
func TestPlaceBaseFilesAlso(t *testing.T) {
	base := t.TempDir()
	server := filepath.Join(base, "hellforged")
	os.WriteFile(filepath.Join(base, "Patch_D2.mpq"), []byte("patch 1.14d, legacy-dl's build"), 0o644)

	files := []spec.BaseFile{{Path: "patch_d2.mpq", SHA256: sum("patch 1.14d, Blizzard's build"), Also: []string{sum("patch 1.14d, legacy-dl's build")}}}
	if err := PlaceBaseFiles(base, server, files); err != nil {
		t.Fatalf("an accepted build was refused: %v", err)
	}
	if todo, err := BaseFilesToPlace(base, server, files); err != nil || len(todo) != 0 {
		t.Errorf("after placing: %q, %v", todo, err)
	}

	os.WriteFile(filepath.Join(base, "Patch_D2.mpq"), []byte("patch 1.13c"), 0o644)
	var be *BaseFileError
	if err := PlaceBaseFiles(base, server, files); !errors.As(err, &be) {
		t.Errorf("another version: %v, want a BaseFileError", err)
	}
}
