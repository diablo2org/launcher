//go:build darwin

package d2r

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// On macOS D2R is found in a CrossOver or Whisky bottle, a Wine prefix, or
// on a mounted volume.
func TestDarwinInstalls(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	for _, dir := range []string{
		filepath.Join(home, ".wine", "drive_c"),
		filepath.Join(home, "Library", "Application Support", "CrossOver", "Bottles", "Battle.net", "drive_c"),
		filepath.Join(home, "Library", "Containers", "com.isaacmarovitz.Whisky", "Bottles", "D2R", "drive_c"),
		filepath.Join(root, "Volumes", "Windows"),
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	var drives []string
	for _, p := range globAll(prefixPatterns(home)) {
		drives = append(drives, filepath.Join(p, "drive_c"))
	}
	got := onDrives(append(drives, globAll([]string{filepath.Join(root, "Volumes", "*")})...))
	for _, want := range []string{
		filepath.Join(home, ".wine", "drive_c", "Program Files (x86)", FolderName),
		filepath.Join(home, "Library", "Application Support", "CrossOver", "Bottles", "Battle.net", "drive_c", "Program Files (x86)", FolderName),
		filepath.Join(home, "Library", "Containers", "com.isaacmarovitz.Whisky", "Bottles", "D2R", "drive_c", "Program Files", FolderName),
		filepath.Join(root, "Volumes", "Windows", "Program Files (x86)", FolderName),
	} {
		if !slices.Contains(got, want) {
			t.Errorf("installs %q lack %s", got, want)
		}
	}

	game := fakeInstall(t, filepath.Join(home, "Library", "Application Support", "CrossOver", "Bottles", "Battle.net", "drive_c", "Program Files (x86)", FolderName))
	if dir := detect(candidates(got, func(string) string { return "" })); dir != game {
		t.Errorf("detect = %q, want %q", dir, game)
	}

	if got := prefixPatterns(""); !slices.Equal(got, []string{filepath.Join("/Library", "Application Support", "CrossOver", "Bottles", "*")}) {
		t.Errorf("prefixPatterns without a home = %q", got)
	}
}
