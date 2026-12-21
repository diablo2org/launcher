package d2r

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// On macOS a D2R client runs in the Wine prefix or bottle Battle.net runs
// D2R in, not the launcher's own: the client checks that Battle.net has
// started D2R for the Windows user it runs as, which Battle.net records in
// that prefix's registry (docs/SPEC.md section 7.3).

// ErrNoPrefix is a D2R server played on macOS before the player chose, or
// the launcher found, the prefix or bottle Battle.net plays D2R in.
var ErrNoPrefix = errors.New("choose the Wine prefix or bottle you run Diablo II: Resurrected in from Battle.net, in Settings, General")

// launchRecord is the registry key, as a prefix's user.reg spells it, that
// Battle.net writes when it starts D2R.
const launchRecord = `[Software\\Blizzard Entertainment\\Battle.net\\Launch Options\\OSI]`

// CheckPrefix reports whether dir is a Wine prefix or bottle: drive_c and
// the registry files beside it.
func CheckPrefix(dir string) error {
	if dir == "" {
		return ErrNoPrefix
	}
	fi, err := os.Stat(filepath.Join(dir, "drive_c"))
	ok := err == nil && fi.IsDir()
	for _, f := range []string{"system.reg", "user.reg"} {
		if fi, err := os.Stat(filepath.Join(dir, f)); err != nil || fi.IsDir() {
			ok = false
		}
	}
	if !ok {
		return fmt.Errorf("%s isn't a Wine prefix: choose the folder that holds drive_c (a CrossOver or Whisky bottle, or a Wine prefix)", dir)
	}
	return nil
}

// HasLaunchRecord reports whether Battle.net has started D2R in the prefix
// dir. Only the registry's key names are read, never their values.
func HasLaunchRecord(dir string) bool {
	f, err := os.Open(filepath.Join(dir, "user.reg"))
	if err != nil {
		return false
	}
	defer f.Close()

	s := bufio.NewScanner(f)
	s.Buffer(make([]byte, 64<<10), 1<<20)
	for s.Scan() {
		line := s.Text()
		if strings.HasPrefix(line, launchRecord) && (len(line) == len(launchRecord) || line[len(launchRecord)] == ' ') {
			return true
		}
	}
	return false
}

// PrefixOf returns the Wine prefix whose drive_c holds dir, such as a D2R
// install Battle.net put in its own bottle, or "".
func PrefixOf(dir string) string {
	if dir == "" {
		return ""
	}
	for d := filepath.Clean(dir); ; {
		parent := filepath.Dir(d)
		if parent == d {
			return ""
		}
		if filepath.Base(d) == "drive_c" && CheckPrefix(parent) == nil {
			return parent
		}
		d = parent
	}
}

// FindPrefix returns the prefix to play a D2R client in, for the D2R install
// game: the first where Battle.net has started D2R, from the prefix holding
// game and then the usual places for prefixes; else the prefix holding game;
// else "".
func FindPrefix(game string) string {
	return findPrefix(game, systemPrefixes())
}

func findPrefix(game string, prefixes []string) string {
	own := PrefixOf(game)
	for _, p := range append([]string{own}, prefixes...) {
		if p != "" && CheckPrefix(p) == nil && HasLaunchRecord(p) {
			return p
		}
	}
	return own
}
