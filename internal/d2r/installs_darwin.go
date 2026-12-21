//go:build darwin

package d2r

import (
	"os"
	"path/filepath"
)

// systemInstalls is where a Windows install of D2R may be on macOS, which
// has no registry recording it: in a CrossOver, Whisky or Wine bottle, or
// on a volume mounted here.
func systemInstalls() []string {
	var drives []string
	for _, p := range systemPrefixes() {
		drives = append(drives, filepath.Join(p, "drive_c"))
	}
	return onDrives(append(drives, globAll([]string{"/Volumes/*"})...))
}

// systemPrefixes is the Wine prefixes and bottles in the usual places, which
// Battle.net may run D2R in.
func systemPrefixes() []string {
	home, _ := os.UserHomeDir()
	return globAll(prefixPatterns(home))
}

// steamRoots is where Steam keeps its own folder on macOS.
func steamRoots() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	return []string{
		filepath.Join(home, "Library", "Application Support", "Steam"),
	}
}

// prefixPatterns is patterns for the Wine prefixes and bottles Battle.net is
// commonly run from: CrossOver (user and published), Whisky, and the default
// ~/.wine.
func prefixPatterns(home string) []string {
	var out []string
	if home != "" {
		out = append(out,
			filepath.Join(home, ".wine"),
			filepath.Join(home, "Library", "Application Support", "CrossOver", "Bottles", "*"),
			filepath.Join(home, "Library", "Containers", "com.isaacmarovitz.Whisky", "Bottles", "*"),
			filepath.Join(home, "Library", "Application Support", "com.isaacmarovitz.Whisky", "Bottles", "*"),
			filepath.Join(home, "Library", "Application Support", "Whisky", "Bottles", "*"),
		)
	}
	return append(out, filepath.Join("/Library", "Application Support", "CrossOver", "Bottles", "*"))
}

// globAll is every folder matching any of patterns.
func globAll(patterns []string) []string {
	var out []string
	for _, p := range patterns {
		m, _ := filepath.Glob(p)
		out = append(out, m...)
	}
	return out
}

// onDrives is where Battle.net installs D2R by default on each of drives,
// the root of a Windows drive.
func onDrives(drives []string) []string {
	var out []string
	for _, d := range drives {
		out = append(out,
			filepath.Join(d, "Program Files (x86)", FolderName),
			filepath.Join(d, "Program Files", FolderName),
		)
	}
	return out
}
