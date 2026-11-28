package compat

import (
	"errors"

	"golang.org/x/sys/windows/registry"
)

// layersKey holds per-exe compatibility layers, keyed by the exe's full
// path; the Compatibility tab of an exe's Properties writes the same values.
const layersKey = `Software\Microsoft\Windows NT\CurrentVersion\AppCompatFlags\Layers`

// Supported is whether compatibility flags exist here: only on Windows.
const Supported = true

// DEPOff reports whether DEP is already off for exe.
func DEPOff(exe string) (bool, error) {
	v, err := layers(exe)
	return hasLayer(v, noDEP), err
}

// TurnOffDEP turns DEP off for exe, keeping the other layers on it.
func TurnOffDEP(exe string) error {
	v, err := layers(exe)
	if err != nil {
		return err
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, layersKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetStringValue(exe, withLayer(v, noDEP))
}

func layers(exe string) (string, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, layersKey, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	defer k.Close()
	v, _, err := k.GetStringValue(exe)
	if errors.Is(err, registry.ErrNotExist) {
		return "", nil
	}
	return v, err
}
