package launch

import (
	"context"
	"os/exec"
	"time"
)

// gameProcesses is the ids of the processes whose command line, as ps
// shows it, is the game's (parsePS).
func gameProcesses() ([]int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	out, err := exec.CommandContext(ctx, "/bin/ps", "-axww", "-o", "pid=,command=").Output()
	if err != nil {
		return nil, err
	}
	return parsePS(string(out)), nil
}
