//go:build !windows && !linux

package d2r

// systemInstalls finds nothing on macOS, where D2R clients don't run.
func systemInstalls() []string {
	return nil
}

// steamRoots finds nothing on macOS.
func steamRoots() []string {
	return nil
}

// systemPrefixes finds nothing on macOS.
func systemPrefixes() []string {
	return nil
}
