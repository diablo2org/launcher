package core

import (
	"context"
	"path/filepath"

	"github.com/diablo2org/launcher/internal/compat"
)

// DEP is the DEP fix for a server's game: Windows only, where some old game
// code trips Data Execution Prevention and crashes on start.
type DEP struct {
	Supported bool `json:"supported"`
	// Off is set once DEP is off for the server's Game.exe. The launcher has
	// no undo: the player removes it on the exe's Compatibility tab.
	Off bool `json:"off"`
}

func (m *Manager) depSupported() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return compat.Supported && m.wine == nil
}

func (m *Manager) gameExe(ctx context.Context, id string) (string, error) {
	p, err := m.Profile(ctx, id)
	if err != nil {
		return "", err
	}
	dir, err := m.serverDir(id)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, filepath.FromSlash(p.Launch.ExePath())), nil
}

// DEP reports the DEP fix for a server.
func (m *Manager) DEP(ctx context.Context, id string) (DEP, error) {
	if !m.depSupported() {
		return DEP{}, nil
	}
	exe, err := m.gameExe(ctx, id)
	if err != nil {
		return DEP{Supported: true}, err
	}
	off, err := compat.DEPOff(exe)
	return DEP{Supported: true, Off: off}, err
}

// TurnOffDEP turns DEP off for a server's Game.exe, for this Windows account.
func (m *Manager) TurnOffDEP(ctx context.Context, id string) error {
	exe, err := m.gameExe(ctx, id)
	if err != nil {
		return err
	}
	return compat.TurnOffDEP(exe)
}
