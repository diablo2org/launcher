// Package fsperm makes sure a folder the player chose to install into can be
// created and written to.
//
// On Windows a folder such as C:\Games or C:\Program Files\Diablo II needs
// administrator rights to create. EnsureWritable then asks Windows once (a
// UAC prompt) to run the launcher's own exe elevated with Flag: that small
// step only creates the folder and gives the player's account full control
// of it, inherited by everything inside, and exits. The launcher itself never
// runs elevated. Elsewhere EnsureWritable is a plain os.MkdirAll.
package fsperm

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// Flag is the hidden command-line switch that runs the elevated step:
// launcher.exe --make-writable <dir> <sid>. main handles it before anything
// else starts.
const Flag = "--make-writable"

// Exit codes of the elevated step.
const (
	exitOK      = 0
	exitRefused = 2 // bad arguments: a folder or account it won't grant
	exitFailed  = 3 // creating the folder or setting its permissions failed
)

// CancelledError means the player answered No to Windows' permission prompt.
type CancelledError struct {
	Dir string
}

func (e *CancelledError) Error() string {
	return fmt.Sprintf("Windows needs your permission to create %s, and it wasn't given. Pick another folder, such as one inside your user folder or on another drive.", e.Dir)
}

// ErrCancelled matches a CancelledError with errors.Is.
var ErrCancelled = errors.New("permission to create the folder wasn't given")

func (e *CancelledError) Is(target error) bool { return target == ErrCancelled }

// protected are folders the elevated step never grants on: exact are refused
// only themselves (a folder inside C:\Program Files is fine), trees also
// everything inside them.
type protected struct {
	exact []string
	trees []string
}

// badChars can't appear in a Windows file name.
const badChars = `<>:"/\|?*`

// checkTarget reports whether dir is a folder the elevated step may create
// and grant on. It works on Windows path syntax whatever the OS it runs on,
// so it can be tested anywhere: a full, clean path on a drive letter
// (C:\Games), not a drive's root itself, not a network or \\?\ path, and not
// one of the protected folders.
func checkTarget(dir string, p protected) error {
	if len(dir) < 3 || !isLetter(dir[0]) || dir[1] != ':' || dir[2] != '\\' {
		return fmt.Errorf("%s isn't a full path on a drive, such as C:\\Games", dir)
	}
	rest := dir[3:]
	if rest == "" {
		return fmt.Errorf("the launcher can't use the whole drive %s: pick or make a folder inside it", dir)
	}
	for _, part := range strings.Split(rest, `\`) {
		switch {
		case part == "":
			return fmt.Errorf("%s isn't a clean path", dir)
		case part == "." || part == "..":
			return fmt.Errorf("%s isn't a clean path", dir)
		case strings.ContainsAny(part, badChars):
			return fmt.Errorf("%s has a character Windows doesn't allow in a folder name", dir)
		case strings.HasSuffix(part, " ") || strings.HasSuffix(part, "."):
			return fmt.Errorf("%s has a folder name ending in a space or dot", dir)
		}
		for _, r := range part {
			if r < 0x20 {
				return fmt.Errorf("%s has a control character in it", dir)
			}
		}
	}

	for _, e := range p.exact {
		if e != "" && strings.EqualFold(dir, strings.TrimRight(e, `\`)) {
			return fmt.Errorf("the launcher can't use %s itself: pick or make a folder inside it", dir)
		}
	}
	for _, t := range p.trees {
		t = strings.TrimRight(t, `\`)
		if t == "" {
			continue
		}
		if strings.EqualFold(dir, t) || (len(dir) > len(t) && strings.EqualFold(dir[:len(t)+1], t+`\`)) {
			return fmt.Errorf("the launcher can't install into %s, a Windows system folder", dir)
		}
	}

	return nil
}

func isLetter(c byte) bool {
	return ('a' <= c && c <= 'z') || ('A' <= c && c <= 'Z')
}

// userSID matches a SID for a person's account: a local or domain account
// (S-1-5-21-...) or a Microsoft Entra one (S-1-12-1-...). Groups such as
// Everyone (S-1-1-0) or Users (S-1-5-32-545) never match.
var userSID = regexp.MustCompile(`^S-1-(5-21|12-1)(-[0-9]{1,10}){4,}$`)

// checkSID reports whether sid is an account the elevated step may grant to.
func checkSID(sid string) error {
	if !userSID.MatchString(sid) {
		return fmt.Errorf("%q isn't a user account's SID", sid)
	}
	return nil
}
