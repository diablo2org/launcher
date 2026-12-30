package d2r

import (
	"golang.org/x/sys/windows/registry"
)

// systemInstalls is where Windows records a D2R install.
func systemInstalls() []string {
	return registryInstalls()
}

// systemPrefixes finds nothing on Windows, where D2R runs natively.
func systemPrefixes() []string {
	return nil
}

// registryInstalls is where the registry says D2R is installed: Battle.net
// records it as an installed program, under the 32-bit view on 64-bit
// Windows.
func registryInstalls() []string {
	keys := []struct {
		path, value string
	}{
		{`SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall\` + FolderName, "InstallLocation"},
		{`SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\` + FolderName, "InstallLocation"},
		{`SOFTWARE\WOW6432Node\Blizzard Entertainment\` + FolderName, "InstallPath"},
		{`SOFTWARE\Blizzard Entertainment\` + FolderName, "InstallPath"},
		// Steam's install of D2R.
		{`SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall\Steam App ` + SteamApp, "InstallLocation"},
		{`SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\Steam App ` + SteamApp, "InstallLocation"},
	}

	var out []string
	for _, root := range []registry.Key{registry.LOCAL_MACHINE, registry.CURRENT_USER} {
		for _, k := range keys {
			key, err := registry.OpenKey(root, k.path, registry.QUERY_VALUE)
			if err != nil {
				continue
			}
			v, _, err := key.GetStringValue(k.value)
			key.Close()
			if err == nil && v != "" {
				out = append(out, v)
			}
		}
	}
	return out
}

// steamRoots is where the registry says Steam is installed: its libraries
// are listed in its own folder.
func steamRoots() []string {
	keys := []struct {
		root        registry.Key
		path, value string
	}{
		{registry.CURRENT_USER, `SOFTWARE\Valve\Steam`, "SteamPath"},
		{registry.LOCAL_MACHINE, `SOFTWARE\WOW6432Node\Valve\Steam`, "InstallPath"},
		{registry.LOCAL_MACHINE, `SOFTWARE\Valve\Steam`, "InstallPath"},
	}
	var out []string
	for _, k := range keys {
		key, err := registry.OpenKey(k.root, k.path, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		v, _, err := key.GetStringValue(k.value)
		key.Close()
		if err == nil && v != "" {
			out = append(out, v)
		}
	}
	return out
}
