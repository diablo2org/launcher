package perflog

import (
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/diablo2org/launcher/internal/crash"
)

// secrets are the words of a line naming a login secret: it is dropped whole.
// Not "refresh", as crash reports have it: here that's the display's rate.
var secrets = []string{"ticket", "token", "password", "passwd", "authorization", "authorisation", "bearer", "secret", "cookie"}

// folders is what every form of a user folder has one of. Most lines have
// none, and a log has a hundred thousand of them.
var folders = []string{`\\`, `:\`, ":/", "home", "users", "drive_c"}

var (
	// measured is a line of the client's that holds only its own words and
	// numbers and the PC's parts. A player named Max or Ultra would have
	// them mangled, so names are left alone there; folders never are.
	measured = regexp.MustCompile(`^\[ *[0-9.]+ s\] (?:system: |display: |graphics: |video memory: |gpu: |world steps: |world detail: |slow frame |stage: world shown, |[0-9.]+ s: )`)
)

// Scrubber takes the player's details out of a log's lines. The client leaves
// them out itself; this is the second net.
type Scrubber struct {
	home  []*regexp.Regexp
	names []*regexp.Regexp
}

// PlayerScrubber is the scrubber for the player using this PC.
func PlayerScrubber() *Scrubber {
	home, _ := os.UserHomeDir()
	names := []string{os.Getenv("USERNAME"), filepath.Base(home)}
	if u, err := user.Current(); err == nil {
		names = append(names, u.Username[strings.LastIndexByte(u.Username, '\\')+1:])
	}
	return NewScrubber(home, names...)
}

// NewScrubber takes out home, the player's own folder, and names, what
// Windows calls them.
func NewScrubber(home string, names ...string) *Scrubber {
	s := &Scrubber{}
	if h := strings.TrimRight(home, `\/`); len(h) >= 4 {
		for _, form := range []string{h, strings.ReplaceAll(h, `\`, `/`), strings.ReplaceAll(h, `\`, `\\`)} {
			s.home = append(s.home, regexp.MustCompile("(?i)"+regexp.QuoteMeta(form)))
		}
	}
	seen := map[string]bool{}
	for _, n := range names {
		n = strings.TrimSpace(n)
		// One letter is no name anyone would know, and is in every line.
		if utf8.RuneCountInString(n) < 2 || n == "." || seen[strings.ToLower(n)] {
			continue
		}
		seen[strings.ToLower(n)] = true
		s.names = append(s.names, regexp.MustCompile("(?i)"+regexp.QuoteMeta(n)))
	}
	return s
}

// Line is the line without the player's details, or false for one that isn't
// sent at all, as it names a login secret.
func (s *Scrubber) Line(line string) (string, bool) {
	// The details go first, so a player called Tokenmaster loses no lines.
	line = s.clean(line)
	return line, !hasAny(strings.ToLower(line), secrets)
}

func (s *Scrubber) clean(line string) string {
	if hasAny(strings.ToLower(line), folders) {
		line = crash.UserFolders(line)
		for _, h := range s.home {
			line = h.ReplaceAllLiteralString(line, "<home>")
		}
	}
	if len(s.names) == 0 || measured.MatchString(line) {
		return line
	}
	// The run line's own words, around the program's path, say which client
	// this is.
	if strings.Contains(line, "] run: ") {
		if c := strings.Index(line, " commit "); c >= 0 {
			from := strings.Index(line[c:], ", ")
			to := strings.LastIndex(line, " (perf-log")
			if from >= 0 && c+from < to {
				return line[:c+from] + s.withoutNames(line[c+from:to]) + line[to:]
			}
		}
	}
	return s.withoutNames(line)
}

// withoutNames replaces the player's names where they stand as words.
func (s *Scrubber) withoutNames(text string) string {
	for _, re := range s.names {
		found := re.FindAllStringIndex(text, -1)
		if found == nil {
			continue
		}
		var b strings.Builder
		at := 0
		for _, f := range found {
			before, _ := utf8.DecodeLastRuneInString(text[:f[0]])
			after, _ := utf8.DecodeRuneInString(text[f[1]:])
			if inWord(before) || inWord(after) {
				continue
			}
			b.WriteString(text[at:f[0]])
			b.WriteString("<user>")
			at = f[1]
		}
		b.WriteString(text[at:])
		text = b.String()
	}
	return text
}

func hasAny(lower string, words []string) bool {
	return slices.ContainsFunc(words, func(w string) bool { return strings.Contains(lower, w) })
}

func inWord(r rune) bool {
	return r != utf8.RuneError && (unicode.IsLetter(r) || unicode.IsDigit(r))
}
