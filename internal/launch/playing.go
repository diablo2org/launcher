package launch

import (
	"errors"
	"slices"
	"strings"
)

// Watcher sees whether a game is running.
type Watcher interface {
	// Playing reports whether any process has a game's file name, one of
	// GameNames or exes, whatever its folder.
	Playing(exes []string) (bool, error)
}

// SetWatcher lets Playing see the games running.
func (l *Launcher) SetWatcher(w Watcher) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.watcher = w
}

// Playing reports whether a game is running: Diablo II, or a client with one
// of these file names. It waits for a launch in progress to finish first.
func (l *Launcher) Playing(exes ...string) (bool, error) {
	l.mu.Lock()
	w := l.watcher
	l.mu.Unlock()
	if w == nil {
		return false, errors.New("the launcher can't see the games running")
	}
	return w.Playing(exes)
}

// isOneOf reports whether name is a game's file name or one of exes.
func isOneOf(name string, exes []string) bool {
	return IsGameName(name) || slices.ContainsFunc(exes, func(e string) bool { return strings.EqualFold(e, name) })
}
