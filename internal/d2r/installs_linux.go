package d2r

import (
	"os"
	"path/filepath"
)

// systemInstalls is where a Windows install of D2R may be on Linux, which
// has no registry recording it: in a Wine prefix, or on a Windows drive
// mounted here.
func systemInstalls() []string {
	var drives []string
	for _, p := range systemPrefixes() {
		drives = append(drives, filepath.Join(p, "drive_c"))
	}
	return onDrives(append(drives, globAll(mountRoots(os.Getenv("USER")))...))
}

// systemPrefixes is the Wine prefixes in the usual places, which Battle.net
// may run D2R in.
func systemPrefixes() []string {
	home, _ := os.UserHomeDir()
	return globAll(prefixPatterns(home, steamLibraries(steamRoots())))
}

// steamRoots is where Steam keeps its own folder on Linux: natively, as a
// Flatpak and as a Snap. ~/.steam/steam is a link to the native one.
func steamRoots() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	return []string{
		filepath.Join(home, ".local", "share", "Steam"),
		filepath.Join(home, ".steam", "steam"),
		filepath.Join(home, ".var", "app", "com.valvesoftware.Steam", ".local", "share", "Steam"),
		filepath.Join(home, "snap", "steam", "common", ".local", "share", "Steam"),
	}
}

// prefixPatterns is patterns for the Wine prefixes Battle.net is commonly
// run from: the default ~/.wine; under ~/Games, Lutris's and umu's (a
// prefix, or Proton's compatdata/pfx); Bottles' (native and Flatpak); and
// Proton's in each of steamLibs, such as for Battle.net added to Steam as a
// game of its own.
func prefixPatterns(home string, steamLibs []string) []string {
	var out []string
	if home != "" {
		out = append(out,
			filepath.Join(home, ".wine"),
			filepath.Join(home, "Games", "*"),
			filepath.Join(home, "Games", "*", "pfx"),
			filepath.Join(home, "Games", "*", "compatdata", "pfx"),
			filepath.Join(home, ".local", "share", "bottles", "bottles", "*"),
			filepath.Join(home, ".var", "app", "com.usebottles.bottles", "data", "bottles", "bottles", "*"),
		)
	}
	for _, lib := range steamLibs {
		out = append(out, filepath.Join(lib, "steamapps", "compatdata", "*", "pfx"))
	}
	return out
}

// mountRoots is patterns for the drives Linux desktops mount, such as a
// Windows partition: under /media and /run/media for the user, and /mnt.
func mountRoots(user string) []string {
	var roots []string
	if user != "" {
		roots = append(roots, filepath.Join("/media", user, "*"), filepath.Join("/run/media", user, "*"))
	}
	return append(roots, "/mnt/*")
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
