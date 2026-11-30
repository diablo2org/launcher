//go:build !windows

package fsperm

import "os"

// EnsureWritable creates dir and any missing parents. Only Windows asks for
// permission when that fails; elsewhere the error is returned as it is.
func EnsureWritable(dir string) error {
	return os.MkdirAll(dir, 0o755)
}

// RunElevated is the elevated step, which only Windows has.
func RunElevated(args []string) int {
	return exitRefused
}
