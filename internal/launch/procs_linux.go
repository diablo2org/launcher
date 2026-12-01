package launch

import (
	"bytes"
	"os"
	"strconv"
)

// gameProcesses is the ids of the processes whose arguments, read from
// /proc, are the game's (isGameArgv). Processes that end while being read,
// or whose arguments can't be read, are skipped.
func gameProcesses() ([]int, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	var pids []int
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		raw, err := os.ReadFile("/proc/" + e.Name() + "/cmdline")
		if err != nil || len(raw) == 0 {
			continue
		}
		var argv []string
		for _, a := range bytes.Split(bytes.TrimRight(raw, "\x00"), []byte{0}) {
			argv = append(argv, string(a))
		}
		if isGameArgv(argv) {
			pids = append(pids, pid)
		}
	}
	return pids, nil
}
