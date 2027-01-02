package launch

import (
	"fmt"
	"time"
)

// StartWatch is how long a box is watched after it starts. A game that
// can't load closes within it; one still running is left to run.
var StartWatch = 3 * time.Second

// StartupError is a box that closed as it started, with what the player can
// do about it.
type StartupError struct {
	Code uint32
	Wine bool
}

func (e *StartupError) Error() string {
	repair := "Use Verify files in the server's settings to repair it, then press Play again."
	switch {
	case e.Code == 0xFFFFFFFF:
		return "The game was stopped as it started. Press Play again; if it keeps happening, the launcher log has the details."
	case e.Wine:
		return fmt.Sprintf("The game closed as it started (exit code %d). %s If it keeps happening, the launcher log has Wine's output.", e.Code, repair)
	case e.Code == 0xC0000135:
		return "The game closed as it started: a DLL it needs is missing. " + repair
	case e.Code == 0xC0000139:
		return "The game closed as it started: a DLL is the wrong version (entry point not found). " + repair
	case e.Code == 0xC0000142:
		return "The game closed as it started: a DLL failed to initialise. " + repair +
			" If it keeps happening, install the Microsoft Visual C++ Redistributable (x86)."
	case e.Code == 0xC000007B:
		return "The game closed as it started: a DLL is damaged or built for the wrong Windows (32 or 64-bit). " + repair
	case e.Code == 0xC0000005:
		return "The game crashed as it started. Try the DEP fix in the server's settings, then press Play again."
	}
	return fmt.Sprintf("The game closed as it started (exit code 0x%08X). %s", e.Code, repair)
}

// MissingDLL reports whether a DLL that's missing, or that couldn't load what
// it needs, stopped the game on Windows.
func (e *StartupError) MissingDLL() bool {
	return !e.Wine && (e.Code == 0xC0000135 || e.Code == 0xC0000142)
}

// WatchStart waits up to StartWatch for a box's exit code. A box that closes
// in that time with a failure is a StartupError; a clean exit isn't one, as
// a game that shows its own error closes cleanly once it's dismissed.
func WatchStart(exited <-chan uint32, wine bool) error {
	t := time.NewTimer(StartWatch)
	defer t.Stop()
	select {
	case code := <-exited:
		if code == 0 {
			return nil
		}
		return &StartupError{Code: code, Wine: wine}
	case <-t.C:
		return nil
	}
}
