//go:build !windows

package compat

import "errors"

// Supported is whether compatibility flags exist here: only on Windows.
// Under Wine, DEP isn't enforced the same way and the flag does nothing.
const Supported = false

var errUnsupported = errors.New("the DEP fix is only for Windows")

func DEPOff(string) (bool, error) { return false, nil }

func TurnOffDEP(string) error { return errUnsupported }
