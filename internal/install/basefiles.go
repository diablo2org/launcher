package install

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/diablo2org/launcher/internal/spec"
)

// BaseFileError is a file a server takes from the player's install that
// isn't there, or isn't the copy the server needs.
type BaseFileError struct {
	Path    string
	Missing bool
}

func (e *BaseFileError) Error() string {
	if e.Missing {
		return fmt.Sprintf("your Diablo II folder has no %s", e.Path)
	}
	return fmt.Sprintf("your Diablo II folder's %s is not the version this server needs", e.Path)
}

// PlaceBaseFiles puts the files a server takes from the player's install
// (game.baseFiles) into its folder: a hard link where it can, else a copy,
// each only after checking the player's copy is exactly the one named. A
// file already in place is left alone.
func PlaceBaseFiles(base, serverDir string, files []spec.BaseFile) error {
	if len(files) == 0 {
		return nil
	}
	if err := os.MkdirAll(serverDir, 0o755); err != nil {
		return err
	}

	for _, f := range files {
		src, err := findFold(base, f.Path)
		if err != nil {
			return &BaseFileError{Path: f.Path, Missing: true}
		}
		sum, err := fileSHA256(src)
		if err != nil {
			return fmt.Errorf("%s: %w", f.Path, err)
		}
		if !strings.EqualFold(sum, f.SHA256) {
			return &BaseFileError{Path: f.Path}
		}

		dst := filepath.Join(serverDir, f.Path)
		srcInfo, err := os.Stat(src)
		if err != nil {
			return err
		}
		if dstInfo, err := os.Stat(dst); err == nil {
			if os.SameFile(srcInfo, dstInfo) {
				continue
			}
			if got, err := fileSHA256(dst); err == nil && strings.EqualFold(got, f.SHA256) {
				continue // an earlier copy
			}
			if err := os.Remove(dst); err != nil {
				return err
			}
		}

		if err := os.Link(src, dst); err != nil {
			if !isCrossVolume(err) {
				return fmt.Errorf("link %s: %w", f.Path, err)
			}
			// These are small next to the archives, so copy without asking.
			if err := copyFile(src, dst); err != nil {
				return fmt.Errorf("copy %s: %w", f.Path, err)
			}
		}
	}
	return nil
}

// findFold is name in dir, matching case-insensitively, since installs
// differ (Patch_D2.mpq, patch_d2.mpq) and Linux file systems care.
func findFold(dir, name string) (string, error) {
	exact := filepath.Join(dir, name)
	if fi, err := os.Stat(exact); err == nil && !fi.IsDir() {
		return exact, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	for _, e := range entries {
		if !e.IsDir() && strings.EqualFold(e.Name(), name) {
			return filepath.Join(dir, e.Name()), nil
		}
	}
	return "", os.ErrNotExist
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
