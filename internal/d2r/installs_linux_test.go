package d2r

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// On Linux D2R is found in a Wine prefix, a Proton prefix in a Steam library,
// or on a mounted Windows drive.
func TestLinuxInstalls(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	lib := filepath.Join(root, "games", "SteamLibrary")
	for _, dir := range []string{
		filepath.Join(home, ".wine", "drive_c"),
		filepath.Join(home, "Games", "battlenet", "drive_c"),
		filepath.Join(home, "Games", "Battle.net", "compatdata", "pfx", "drive_c"),
		filepath.Join(lib, "steamapps", "compatdata", "4123456789", "pfx", "drive_c"),
		filepath.Join(root, "media", "player", "WINDOWS"),
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	var drives []string
	for _, p := range globAll(prefixPatterns(home, []string{lib})) {
		drives = append(drives, filepath.Join(p, "drive_c"))
	}
	got := onDrives(append(drives, globAll([]string{filepath.Join(root, "media", "player", "*")})...))
	for _, want := range []string{
		filepath.Join(home, ".wine", "drive_c", "Program Files (x86)", FolderName),
		filepath.Join(home, "Games", "battlenet", "drive_c", "Program Files (x86)", FolderName),
		filepath.Join(home, "Games", "Battle.net", "compatdata", "pfx", "drive_c", "Program Files (x86)", FolderName),
		filepath.Join(lib, "steamapps", "compatdata", "4123456789", "pfx", "drive_c", "Program Files", FolderName),
		filepath.Join(root, "media", "player", "WINDOWS", "Program Files (x86)", FolderName),
	} {
		if !slices.Contains(got, want) {
			t.Errorf("installs %q lack %s", got, want)
		}
	}

	// The mounted drive's install is found.
	game := fakeInstall(t, filepath.Join(root, "media", "player", "WINDOWS", "Program Files (x86)", FolderName))
	if dir := detect(candidates(got, func(string) string { return "" })); dir != game {
		t.Errorf("detect = %q, want %q", dir, game)
	}

	if got := mountRoots("player"); !slices.Equal(got, []string{"/media/player/*", "/run/media/player/*", "/mnt/*"}) {
		t.Errorf("mountRoots = %q", got)
	}
	if got := prefixPatterns("", nil); len(got) != 0 {
		t.Errorf("prefixPatterns without a home = %q", got)
	}
}
