package gamelink

import (
	"syscall"

	"golang.org/x/sys/windows"
)

// exclusive keeps another program from binding the port the game is told to
// ask on, which Windows otherwise allows.
func exclusive(_, _ string, c syscall.RawConn) error {
	const soExclusiveAddrUse = ^windows.SO_REUSEADDR
	var serr error
	if err := c.Control(func(fd uintptr) {
		serr = windows.SetsockoptInt(windows.Handle(fd), windows.SOL_SOCKET, soExclusiveAddrUse, 1)
	}); err != nil {
		return err
	}
	return serr
}
