//go:build !windows

package perflog

// Background lowers the calling goroutine's priority on Windows, the only
// system D2R clients run on.
func Background() {}
