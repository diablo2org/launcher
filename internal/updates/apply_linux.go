package updates

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
)

// appImage is the AppImage the launcher runs from, which the AppImage
// runtime names in $APPIMAGE.
func appImage() (string, error) {
	p := os.Getenv("APPIMAGE")
	if p == "" {
		return "", errors.New("not running from an AppImage")
	}
	if fi, err := os.Stat(p); err != nil || !fi.Mode().IsRegular() {
		return "", errors.New("the AppImage isn't a file")
	}
	return p, nil
}

// CanApply reports whether the launcher can replace its AppImage: run from
// one, in a folder this user can write to. Installed packages (.deb, .rpm)
// update with the system's package manager instead.
func CanApply() bool {
	p, err := appImage()
	if err != nil {
		return false
	}
	f, err := os.CreateTemp(filepath.Dir(p), ".launcher-write-check-")
	if err != nil {
		return false
	}
	f.Close()
	return os.Remove(f.Name()) == nil
}

// Apply puts the downloaded AppImage in place of the running one and starts
// it once this one has quit (the caller quits).
func Apply(path string) error {
	cur, err := appImage()
	if err != nil {
		return err
	}
	b := make([]byte, 6)
	rand.Read(b)
	stage := filepath.Join(filepath.Dir(cur), ".launcher-update-"+hex.EncodeToString(b))

	src, err := os.Open(path)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.OpenFile(stage, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(dst, src); err != nil {
		dst.Close()
		os.Remove(stage)
		return err
	}
	if err := dst.Close(); err != nil {
		os.Remove(stage)
		return err
	}
	if err := os.Rename(stage, cur); err != nil {
		os.Remove(stage)
		return err
	}

	cmd := exec.Command("/bin/sh", "-c", `while kill -0 "$1" 2>/dev/null; do sleep 0.2; done; exec "$2"`,
		"sh", strconv.Itoa(os.Getpid()), cur)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd.Start()
}
