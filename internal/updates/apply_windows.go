package updates

import "os/exec"

// CanApply reports whether the launcher can update itself: on Windows its
// installer always can.
func CanApply() bool { return true }

// Apply starts the downloaded installer; the launcher then quits so its
// files can be replaced, and the player finishes the installer.
func Apply(path string) error {
	return exec.Command(path).Start()
}
