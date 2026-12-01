//go:build !windows && !linux && !darwin

package launch

// gameProcesses can't list processes on this system.
func gameProcesses() ([]int, error) { return nil, ErrCloseUnsupported }
