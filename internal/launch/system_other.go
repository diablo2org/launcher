//go:build !windows

package launch

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"slices"
	"time"
)

var errUnsupported = errors.New("launching is only supported on Windows for now")

// SystemRegistry has nothing to write to outside Windows yet. A Linux build
// will write into the Wine prefix instead.
type SystemRegistry struct{}

func (SystemRegistry) GatewayList() ([]string, error) { return nil, errUnsupported }
func (SystemRegistry) SetGatewayList([]string) error  { return errUnsupported }
func (SystemRegistry) String(string) (string, error)  { return "", errUnsupported }
func (SystemRegistry) SetString(string, string) error { return errUnsupported }

// StartProcess is not supported outside Windows yet.
func StartProcess(Box) error { return errUnsupported }

// SystemProcesses can't tell the boxes running apart outside Windows, but
// it can close the game.
type SystemProcesses struct{}

func (SystemProcesses) Running(string) (Running, error) { return Running{}, ErrRunningUnknown }

// Playing reports whether the game is running. Clients by other names, D2R's,
// don't run outside Windows.
func (SystemProcesses) Playing([]string) (bool, error) {
	pids, err := gameProcesses()
	return len(pids) > 0, err
}

// CloseGames ends every process running a game exe, which under Wine is
// the game in any Wine prefix, with SIGKILL, so a hung game ends too. Wine's
// own server notices and cleans up after it. The launcher itself is never
// one.
func (SystemProcesses) CloseGames(ctx context.Context) (Closed, error) {
	var c Closed
	pids, err := gameProcesses()
	if err != nil {
		return c, err
	}
	pids = slices.DeleteFunc(pids, func(pid int) bool { return pid == os.Getpid() })

	var sent []int
	for _, pid := range pids {
		p, err := os.FindProcess(pid)
		if err == nil {
			err = p.Kill()
		}
		if err != nil && !errors.Is(err, os.ErrProcessDone) {
			slog.Warn("close: can't end a game process", "pid", pid, "err", err)
			c.Failed++
			continue
		}
		sent = append(sent, pid)
	}

	// The killed processes leave the list once they've gone; one the
	// launcher started stays as a zombie until it's reaped, which the list
	// doesn't count either.
	deadline := time.Now().Add(3 * time.Second)
	for len(sent) > 0 && time.Now().Before(deadline) && ctx.Err() == nil {
		now, err := gameProcesses()
		if err != nil {
			break
		}
		sent = slices.DeleteFunc(sent, func(pid int) bool {
			if !slices.Contains(now, pid) {
				c.Ended++
				return true
			}
			return false
		})
		if len(sent) > 0 {
			time.Sleep(100 * time.Millisecond)
		}
	}
	for _, pid := range sent {
		slog.Warn("close: a game process is still running after SIGKILL", "pid", pid)
	}
	c.Failed += len(sent)
	slog.Info("close", "found", len(pids), "ended", c.Ended, "failed", c.Failed)
	return c, nil
}
