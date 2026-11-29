package updates

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
)

// currentApp is the .app bundle the launcher runs from.
func currentApp() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return "", err
	}
	i := strings.Index(exe, ".app/Contents/MacOS/")
	if i < 0 {
		return "", errors.New("not running from an app bundle")
	}
	return exe[:i+len(".app")], nil
}

var teamPattern = regexp.MustCompile(`(?m)^TeamIdentifier=([A-Z0-9]{10})$`)

// teamID is the Apple team that signed the bundle, or "" when it isn't
// signed by one (a development build).
func teamID(app string) string {
	out, _ := exec.Command("codesign", "-dv", "--verbose=2", app).CombinedOutput()
	if m := teamPattern.FindSubmatch(out); m != nil {
		return string(m[1])
	}
	return ""
}

// writable reports whether the launcher can make and remove a file in dir.
func writable(dir string) bool {
	f, err := os.CreateTemp(dir, ".launcher-write-check-")
	if err != nil {
		return false
	}
	f.Close()
	return os.Remove(f.Name()) == nil
}

// CanApply reports whether the launcher can replace its own bundle: a signed
// release build in a folder this user can write to (as /Applications is for
// an admin, or ~/Applications).
func CanApply() bool {
	app, err := currentApp()
	return err == nil && teamID(app) != "" && writable(filepath.Dir(app))
}

func random() string {
	b := make([]byte, 6)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// Apply installs the downloaded .dmg over the running launcher: it copies
// the app out of the disk image beside the current one, checks Apple's
// signature and that the same team signed both, swaps the two, and starts
// the new one once this one has quit (the caller quits). The old bundle is
// removed then too.
func Apply(dmg string) error {
	cur, err := currentApp()
	if err != nil {
		return err
	}
	target, old, err := swapIn(cur, dmg)
	if err != nil {
		return err
	}

	// Waits for this launcher to quit, removes the old bundle, opens the new.
	cmd := exec.Command("/bin/sh", "-c", `while kill -0 "$1" 2>/dev/null; do sleep 0.2; done; rm -rf "$2"; open "$3"`,
		"sh", strconv.Itoa(os.Getpid()), old, target)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd.Start()
}

// swapIn puts the app from dmg in place of the bundle cur, signed by the same
// team, and returns where the new app is and where the old one went.
func swapIn(cur, dmg string) (target, old string, err error) {
	team := teamID(cur)
	if team == "" {
		return "", "", errors.New("this launcher isn't a signed release, so it can't update itself")
	}
	parent := filepath.Dir(cur)

	mnt, err := os.MkdirTemp("", "launcher-update-")
	if err != nil {
		return "", "", err
	}
	defer os.Remove(mnt)
	if out, err := exec.Command("hdiutil", "attach", "-nobrowse", "-readonly", "-noautoopen", "-mountpoint", mnt, dmg).CombinedOutput(); err != nil {
		return "", "", fmt.Errorf("open the update: %v: %s", err, strings.TrimSpace(string(out)))
	}
	defer exec.Command("hdiutil", "detach", mnt, "-force").Run()

	entries, err := os.ReadDir(mnt)
	if err != nil {
		return "", "", err
	}
	var apps []string
	for _, e := range entries {
		if e.IsDir() && strings.HasSuffix(e.Name(), ".app") {
			apps = append(apps, e.Name())
		}
	}
	if len(apps) != 1 {
		return "", "", fmt.Errorf("the update holds %d apps, not one", len(apps))
	}

	stage := filepath.Join(parent, ".launcher-update-"+random()+".app")
	if out, err := exec.Command("ditto", filepath.Join(mnt, apps[0]), stage).CombinedOutput(); err != nil {
		os.RemoveAll(stage)
		return "", "", fmt.Errorf("copy the update: %v: %s", err, strings.TrimSpace(string(out)))
	}
	if out, err := exec.Command("codesign", "--verify", "--deep", "--strict", stage).CombinedOutput(); err != nil {
		os.RemoveAll(stage)
		return "", "", fmt.Errorf("the update's signature doesn't check out: %s", strings.TrimSpace(string(out)))
	}
	if got := teamID(stage); got != team {
		os.RemoveAll(stage)
		return "", "", fmt.Errorf("the update is signed by team %q, this launcher by %q", got, team)
	}

	// The new bundle takes its own name (D2 Launcher.app) unless something
	// else already has it; then it replaces the current one where it is.
	target = filepath.Join(parent, apps[0])
	if target != cur {
		if _, err := os.Lstat(target); err == nil {
			target = cur
		}
	}
	old = filepath.Join(parent, ".launcher-old-"+random()+".app")
	if err := os.Rename(cur, old); err != nil {
		os.RemoveAll(stage)
		return "", "", err
	}
	if err := os.Rename(stage, target); err != nil {
		os.Rename(old, cur)
		os.RemoveAll(stage)
		return "", "", err
	}
	return target, old, nil
}
