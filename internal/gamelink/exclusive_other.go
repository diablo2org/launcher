//go:build !windows

package gamelink

import "syscall"

// exclusive is how listening sockets are anyway.
func exclusive(_, _ string, _ syscall.RawConn) error { return nil }
