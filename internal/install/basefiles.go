package install

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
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
		src, err := baseSource(base, f)
		if err != nil {
			return err
		}
		srcInfo, err := os.Stat(src)
		if err != nil {
			return fmt.Errorf("%s: %w", f.Path, err)
		}

		dst, ok, err := placed(serverDir, f, srcInfo)
		if err != nil {
			return err
		}
		if ok {
			continue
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
		// The source was checked, but check what actually landed.
		if sum, err := fileSHA256(dst); err != nil || !strings.EqualFold(sum, f.SHA256) {
			os.Remove(dst)
			if err != nil {
				return fmt.Errorf("%s: %w", f.Path, err)
			}
			return &BaseFileError{Path: f.Path}
		}
	}
	return nil
}

// BaseFilesToPlace checks a server's base files without changing anything:
// the names of those an update would place, or a BaseFileError for one the
// player's install is missing or has another version of, which an update
// can't fix.
func BaseFilesToPlace(base, serverDir string, files []spec.BaseFile) ([]string, error) {
	var todo []string
	for _, f := range files {
		src, err := baseSource(base, f)
		if err != nil {
			return nil, err
		}
		srcInfo, err := os.Stat(src)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.Path, err)
		}
		dst := filepath.Join(serverDir, f.Path)
		if fi, err := os.Lstat(dst); err != nil || !fi.Mode().IsRegular() {
			todo = append(todo, f.Path)
		} else if dstInfo, _ := os.Stat(dst); !os.SameFile(srcInfo, dstInfo) {
			if sum, err := fileSHA256(dst); err != nil || !strings.EqualFold(sum, f.SHA256) {
				todo = append(todo, f.Path)
			}
		}
	}
	return todo, nil
}

// baseSource is the player's copy of f, checked against its digest.
func baseSource(base string, f spec.BaseFile) (string, error) {
	src, err := findFold(base, f.Path)
	if errors.Is(err, os.ErrNotExist) {
		return "", &BaseFileError{Path: f.Path, Missing: true}
	}
	if err != nil {
		return "", fmt.Errorf("%s: %w", f.Path, err)
	}
	sum, err := fileSHA256(src)
	if err != nil {
		return "", fmt.Errorf("%s: %w", f.Path, err)
	}
	if !strings.EqualFold(sum, f.SHA256) {
		return "", &BaseFileError{Path: f.Path}
	}
	return src, nil
}

// placed is where f goes in serverDir, and whether the right file is already
// there. Whatever else is there under that name in any case (an old copy, a
// symlink, which could point anywhere) is removed, so only the intended name
// remains; two names differing only in case are refused rather than picked
// between.
func placed(serverDir string, f spec.BaseFile, srcInfo os.FileInfo) (string, bool, error) {
	dst := filepath.Join(serverDir, f.Path)

	entries, err := os.ReadDir(serverDir)
	if err != nil {
		return "", false, err
	}
	var matches []string
	for _, e := range entries {
		if strings.EqualFold(e.Name(), f.Path) {
			matches = append(matches, e.Name())
		}
	}
	if len(matches) > 1 {
		return "", false, fmt.Errorf("%s: the server folder has %s, which differ only in case; remove all but one", f.Path, strings.Join(matches, " and "))
	}
	if len(matches) == 0 {
		return dst, false, nil
	}

	existing := filepath.Join(serverDir, matches[0])
	if matches[0] == f.Path {
		// Only a regular file in the folder itself is reused: a hard link
		// to the player's copy, or an earlier copy with the right digest.
		if fi, err := os.Lstat(existing); err == nil && fi.Mode().IsRegular() {
			if dstInfo, err := os.Stat(existing); err == nil && os.SameFile(srcInfo, dstInfo) {
				return dst, true, nil
			}
			if sum, err := fileSHA256(existing); err == nil && strings.EqualFold(sum, f.SHA256) {
				return dst, true, nil
			}
		}
	}
	if err := os.Remove(existing); err != nil {
		return "", false, err
	}
	return dst, false, nil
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
