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
