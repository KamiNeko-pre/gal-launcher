//go:build windows

package launcher

import (
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

func knownFolderOrFallback(id *windows.KNOWNFOLDERID, fallback string) string {
	if p, err := windows.KnownFolderPath(id, 0); err == nil && strings.TrimSpace(p) != "" {
		return filepath.Clean(p)
	}
	return strings.TrimSpace(fallback)
}

func defaultPortablePathEnvPlatform() PortablePathEnv {
	home, _ := os.UserHomeDir()

	appData := strings.TrimSpace(os.Getenv("APPDATA"))
	if appData == "" {
		appData = knownFolderOrFallback(windows.FOLDERID_RoamingAppData, "")
	}
	if appData == "" {
		if cfg, err := os.UserConfigDir(); err == nil {
			appData = cfg
		}
	}

	localAppData := strings.TrimSpace(os.Getenv("LOCALAPPDATA"))
	if localAppData == "" {
		fallback := ""
		if home != "" {
			fallback = filepath.Join(home, "AppData", "Local")
		}
		localAppData = knownFolderOrFallback(windows.FOLDERID_LocalAppData, fallback)
	}

	docsFallback := ""
	if home != "" {
		docsFallback = filepath.Join(home, "Documents")
	}
	docs := knownFolderOrFallback(windows.FOLDERID_Documents, docsFallback)

	localLowFallback := ""
	if home != "" {
		localLowFallback = filepath.Join(home, "AppData", "LocalLow")
	}
	localLow := knownFolderOrFallback(windows.FOLDERID_LocalAppDataLow, localLowFallback)

	savedGamesFallback := ""
	if home != "" {
		savedGamesFallback = filepath.Join(home, "Saved Games")
	}
	savedGames := knownFolderOrFallback(windows.FOLDERID_SavedGames, savedGamesFallback)

	pubFallback := ""
	if pub := strings.TrimSpace(os.Getenv("PUBLIC")); pub != "" {
		pubFallback = filepath.Join(pub, "Documents")
	}
	publicDocs := knownFolderOrFallback(windows.FOLDERID_PublicDocuments, pubFallback)

	programData := strings.TrimSpace(os.Getenv("ProgramData"))
	if programData == "" {
		programData = knownFolderOrFallback(windows.FOLDERID_ProgramData, "")
	}

	return PortablePathEnv{
		Documents:       docs,
		AppData:         appData,
		LocalAppData:    localAppData,
		LocalLow:        localLow,
		SavedGames:      savedGames,
		PublicDocuments: publicDocs,
		ProgramData:     programData,
	}
}
