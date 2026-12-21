//go:build !darwin

package wine

import (
	"fmt"
	"io"

	"github.com/diablo2org/launcher/internal/launch"
)

// CheckClientRuntime is a no-op outside macOS: D2R clients there don't pick
// a CrossOver, Whisky or GPTK Wine.
func CheckClientRuntime(string) error {
	return nil
}

func (h *Host) resurrectedCommand(launch.Box, []string) (string, []string, []string, io.Writer, error) {
	return "", nil, nil, nil, fmt.Errorf("Diablo II: Resurrected clients under Wine are started on macOS only")
}
