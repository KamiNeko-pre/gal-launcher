//go:build windows

package steamimport

import (
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// DetectSteamPath reads Steam's installation directory from Windows Registry,
// checking HKCU first and falling back to WOW6432Node / HKLM keys.
func DetectSteamPath() string {
	candidates := []struct {
		root registry.Key
		path string
		name string
	}{
		{registry.CURRENT_USER, `Software\Valve\Steam`, "SteamPath"},
		{registry.CURRENT_USER, `Software\WOW6432Node\Valve\Steam`, "SteamPath"},
		{registry.LOCAL_MACHINE, `Software\WOW6432Node\Valve\Steam`, "InstallPath"},
		{registry.LOCAL_MACHINE, `Software\Valve\Steam`, "InstallPath"},
	}
	for _, c := range candidates {
		k, err := registry.OpenKey(c.root, c.path, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		val, _, err := k.GetStringValue(c.name)
		_ = k.Close()
		if err == nil && strings.TrimSpace(val) != "" {
			return filepath.Clean(filepath.FromSlash(strings.TrimSpace(val)))
		}
	}
	return ""
}
