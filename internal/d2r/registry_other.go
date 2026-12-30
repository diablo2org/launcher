//go:build !windows && !darwin

package d2r

// systemInstalls finds nothing on Linux, where D2R clients don't run.
func systemInstalls() []string {
	return nil
}

// steamRoots finds nothing on Linux.
func steamRoots() []string {
	return nil
}

// systemPrefixes finds nothing on Linux.
func systemPrefixes() []string {
	return nil
}
