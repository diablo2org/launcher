package core

import (
	"context"
	"errors"

	"github.com/diablo2org/launcher/internal/launch"
	"github.com/diablo2org/launcher/internal/vcredist"
)

// redistMissing is vcredist.Missing, replaced in tests.
var redistMissing = vcredist.Missing

// noteMissingDLL remembers whether a server's start failed over a missing
// DLL, from Launch's error.
func (m *Manager) noteMissingDLL(id string, err error) {
	var startup *launch.StartupError
	missing := errors.As(err, &startup) && startup.MissingDLL()

	m.mu.Lock()
	defer m.mu.Unlock()
	if !missing {
		delete(m.missingDLL, id)
		return
	}
	if m.missingDLL == nil {
		m.missingDLL = map[string]bool{}
	}
	m.missingDLL[id] = true
}

// NeedsRedist reports whether a server's last start failed over a missing DLL
// while the Visual C++ Redistributable (x86) isn't installed: the likely
// cause, which Verify files can't repair.
func (m *Manager) NeedsRedist(id string) bool {
	m.mu.Lock()
	failed := m.missingDLL[id]
	m.mu.Unlock()
	return failed && redistMissing()
}

// InstallRedist downloads the redistributable from Microsoft and installs it,
// for which Windows asks the player's permission.
func (m *Manager) InstallRedist(ctx context.Context) error {
	return vcredist.Install(ctx, m.clientOpts...)
}
