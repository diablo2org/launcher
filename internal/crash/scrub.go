package crash

import (
	"regexp"
	"strings"

	"github.com/diablo2org/launcher/internal/cdkey"
)

var (
	// secretLine is a line naming a login secret: it is dropped whole.
	secretLine = regexp.MustCompile(`(?i)ticket|token|refresh|password|passwd|secret|cookie|authori[sz]ation`)
	// A Windows user folder, C:\Users\<name> or Documents and Settings,
	// either slash, doubled backslashes as JSON writes them included.
	winProfile = regexp.MustCompile(`(?i)([A-Z]:(?:\\\\|\\|/)+(?:Users|Documents and Settings)(?:\\\\|\\|/)+)([^\\/\r\n"'<>|:*?]+)`)
	// A Unix home, as Wine shows it (Z:\home\<name>) or the host does
	// (/home/<name>, /Users/<name>), and a Wine prefix's own user folder.
	unixHome = regexp.MustCompile(`((?:\\\\|\\|/)(?:home|Users)(?:\\\\|\\|/)+)([^\\/\s"'<>|:*?]+)`)
	wineUser = regexp.MustCompile(`(?i)(drive_c(?:\\\\|\\|/)+users(?:\\\\|\\|/)+)([^\\/\r\n"'<>|:*?]+)`)
	computer = regexp.MustCompile(`(?im)^(\s*(?:[0-9:.]+\s+)?Computer name:\s*).*$`)
	localIP  = regexp.MustCompile(`(?im)^(\s*(?:[0-9:.]+\s+)?Local IP:\s*).*$`)
)

// UserFolders replaces the player's name in every user folder in text:
// C:\Users\<user>, /home/<user>, and a Wine prefix's own.
func UserFolders(text string) string {
	text = winProfile.ReplaceAllString(text, "${1}<user>")
	text = unixHome.ReplaceAllString(text, "${1}<user>")
	return wineUser.ReplaceAllString(text, "${1}<user>")
}

// Scrub takes the player's details out of text before it is sent: a line
// naming a ticket, token, refresh, password, secret, cookie or authorization
// is dropped, the Windows user folder becomes C:\Users\<user> (and a Unix
// home /home/<user>), the computer's name and IP are blanked, and anything
// shaped like a CD key is replaced. home, the player's home folder, is
// replaced wherever it still appears.
func Scrub(text, home string) string {
	if text == "" {
		return ""
	}

	lines := strings.SplitAfter(text, "\n")
	kept := lines[:0]
	for _, l := range lines {
		if !secretLine.MatchString(l) {
			kept = append(kept, l)
		}
	}
	text = strings.Join(kept, "")

	text = UserFolders(text)
	text = computer.ReplaceAllString(text, "${1}<computer>")
	text = localIP.ReplaceAllString(text, "${1}<ip>")

	// A home folder outside the usual places, such as D:\Profiles\<name>.
	if h := strings.TrimRight(home, `\/`); len(h) >= 4 {
		for _, form := range []string{h, strings.ReplaceAll(h, `\`, `/`), strings.ReplaceAll(h, `\`, `\\`)} {
			text = regexp.MustCompile("(?i)"+regexp.QuoteMeta(form)).ReplaceAllLiteralString(text, "<home>")
		}
	}

	return string(cdkey.Redact([]byte(text)))
}
