//go:build !windows

package vcredist

import "errors"

// Supported is whether there is a redistributable to install here.
const Supported = false

// Missing is always false off Windows.
func Missing() bool { return false }

func runSigned(string) error { return errors.New("only Windows can run the installer") }
