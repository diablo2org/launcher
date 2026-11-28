// Package compat sets Windows compatibility flags on a server's Game.exe,
// for the player's own account, so no administrator rights are needed.
package compat

import "strings"

// noDEP is the layer that turns Data Execution Prevention off for one exe.
// Some old Diablo II code trips DEP and crashes on start.
const noDEP = "DisableNXShowUI"

// hasLayer reports whether a Layers value holds layer.
func hasLayer(value, layer string) bool {
	for _, f := range strings.Fields(value) {
		if strings.EqualFold(f, layer) {
			return true
		}
	}
	return false
}

// withLayer adds layer to a Layers value, keeping any the player set.
func withLayer(value, layer string) string {
	if hasLayer(value, layer) {
		return value
	}
	value = strings.TrimSpace(value)
	if value == "" {
		return "~ " + layer
	}
	return value + " " + layer
}
