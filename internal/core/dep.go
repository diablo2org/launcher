package core

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/diablo2org/launcher/internal/compat"
)

// DEP is the DEP fix for a server's game: Windows only, where some old game
// code trips Data Execution Prevention and crashes on start.
type DEP struct {
	Supported bool `json:"supported"`
	// Off is set once DEP is off for the server's game, its "Diablo II.exe"
	// included where it has one. The launcher has no undo: the player removes
	// it on the exe's Compatibility tab.
	Off bool `json:"off"`
}

func (m *Manager) depSupported() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return compat.Supported && m.wine == nil
}

// diabloExe starts the game where a server ships it, and can need the fix too.
const diabloExe = "Diablo II.exe"

// depExes are the exes DEP goes off for: the one the launcher starts, and
// Diablo II.exe if it's in the server's folder.
func (m *Manager) depExes(ctx context.Context, id string) ([]string, error) {
	p, err := m.Profile(ctx, id)
	if err != nil {
		return nil, err
	}
	dir, err := m.serverDir(id)
	if err != nil {
		return nil, err
	}

	exes := []string{filepath.Join(dir, filepath.FromSlash(p.Launch.ExePath()))}
	other := filepath.Join(dir, diabloExe)
	if _, err := os.Stat(other); err == nil && !strings.EqualFold(other, exes[0]) {
		exes = append(exes, other)
	}
	return exes, nil
}

// DEP reports the DEP fix for a server.
func (m *Manager) DEP(ctx context.Context, id string) (DEP, error) {
	if !m.depSupported() {
		return DEP{}, nil
	}
	exes, err := m.depExes(ctx, id)
	if err != nil {
		return DEP{Supported: true}, err
	}
	for _, exe := range exes {
		if off, err := compat.DEPOff(exe); err != nil || !off {
			return DEP{Supported: true}, err
		}
	}
	return DEP{Supported: true, Off: true}, nil
}

// TurnOffDEP turns DEP off for a server's exes, for this Windows account.
func (m *Manager) TurnOffDEP(ctx context.Context, id string) error {
	exes, err := m.depExes(ctx, id)
	if err != nil {
		return err
	}
	for _, exe := range exes {
		if err := compat.TurnOffDEP(exe); err != nil {
			return err
		}
	}
	return nil
}
