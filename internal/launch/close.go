package launch

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// GameNames are the exe names closing ends, compared without case: every
// process by these names, whatever its folder, as a hung game can be any
// server's or the base game's. Other programs called Game.exe end too, which
// the player is told before agreeing.
var GameNames = []string{"Game.exe", "Diablo II.exe"}

// IsGameName reports whether name, a file name or a path in Windows or Unix
// form, ends in one of GameNames.
func IsGameName(name string) bool {
	base := baseName(name)
	for _, n := range GameNames {
		if strings.EqualFold(base, n) {
			return true
		}
	}
	return false
}

// baseName is the last element of a path with either separator, so a
// Windows path reads the same under Wine.
func baseName(p string) string {
	if i := strings.LastIndexAny(p, `\/`); i >= 0 {
		return p[i+1:]
	}
	return p
}

// Closed is what closing the game did.
type Closed struct {
	// Ended is how many game processes were ended.
	Ended int `json:"ended"`
	// Failed is how many couldn't be, such as when the system refused.
	Failed int `json:"failed"`
	// Message says that in a line, for the player.
	Message string `json:"message"`
}

// Text is the line for the player.
func (c Closed) Text() string {
	var parts []string
	switch {
	case c.Ended > 0:
		parts = append(parts, fmt.Sprintf("Ended %d game %s.", c.Ended, plural(c.Ended, "process", "processes")))
	case c.Failed == 0:
		return "No Diablo II was running."
	}
	if c.Failed > 0 {
		parts = append(parts, fmt.Sprintf("%d couldn't be ended; the launcher log says why.", c.Failed))
	}
	return strings.Join(parts, " ")
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// Closer ends every running process named in GameNames.
type Closer interface {
	CloseGames(ctx context.Context) (Closed, error)
}

// ErrCloseUnsupported means this launcher can't end the game's processes.
var ErrCloseUnsupported = errors.New("closing the game isn't supported on this system")

// SetCloser lets CloseGames end the game's processes.
func (l *Launcher) SetCloser(c Closer) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closer = c
}

// CloseGames ends every running game process, hung ones included. It waits
// for a launch in progress to finish first.
func (l *Launcher) CloseGames(ctx context.Context) (Closed, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if l.closer == nil {
		return Closed{}, ErrCloseUnsupported
	}
	c, err := l.closer.CloseGames(ctx)
	if err != nil {
		return c, err
	}
	c.Message = c.Text()
	return c, nil
}

// isGameArgv reports whether a process's arguments, as /proc gives them,
// are the game's: its program is a game exe, as Wine names a Windows
// program's process, or it is wine itself starting one.
func isGameArgv(argv []string) bool {
	if len(argv) == 0 {
		return false
	}
	if IsGameName(argv[0]) {
		return true
	}
	return len(argv) > 1 && isWineLoader(argv[0]) && IsGameName(argv[1])
}

// isWineLoader is wine, wine64 or a preloader, but not the wineserver.
func isWineLoader(prog string) bool {
	p := strings.ToLower(baseName(prog))
	return strings.HasPrefix(p, "wine") && !strings.HasPrefix(p, "wineserver")
}

// parsePS picks the game's processes out of ps -axww -o pid=,command=
// output (macOS), where the command line is one string: a path with spaces
// can't be told from its arguments. A line is the game when its program is a
// game exe, as Wine names it (a Windows path such as Z:\...\Game.exe, or one
// without spaces), or when it is wine starting one.
func parsePS(out string) []int {
	var pids []int
	for _, line := range strings.Split(out, "\n") {
		id, cmd, ok := strings.Cut(strings.TrimSpace(line), " ")
		if !ok {
			continue
		}
		var pid int
		if _, err := fmt.Sscan(id, &pid); err != nil {
			continue
		}
		if isGameCommand(strings.TrimSpace(cmd)) {
			pids = append(pids, pid)
		}
	}
	return pids
}

// isGameCommand is isGameArgv for a command line in one string.
func isGameCommand(cmd string) bool {
	lower := strings.ToLower(cmd)
	first, _, _ := strings.Cut(lower, " ")
	wine := isWineLoader(first)
	for _, n := range GameNames {
		n = strings.ToLower(n)
		for i := 0; ; i++ {
			j := strings.Index(lower[i:], n)
			if j < 0 {
				break
			}
			j += i
			end := j + len(n)
			i = j
			if j > 0 && !strings.ContainsRune(`\/ `, rune(lower[j-1])) {
				continue
			}
			if end < len(lower) && lower[end] != ' ' {
				continue
			}
			before := lower[:j]
			switch {
			case wine,
				!strings.Contains(before, " "),
				len(before) >= 3 && before[1] == ':' && before[2] == '\\':
				return true
			}
		}
	}
	return false
}
