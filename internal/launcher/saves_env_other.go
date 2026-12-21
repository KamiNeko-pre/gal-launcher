//go:build !windows

package launcher

import (
	"os"
	"path/filepath"
	"strings"
)

func defaultPortablePathEnvPlatform() PortablePathEnv {
	appData := strings.TrimSpace(os.Getenv("APPDATA"))
	if appData == "" {
		if cfg, err := os.UserConfigDir(); err == nil {
			appData = cfg
		}
	}
	localAppData := strings.TrimSpace(os.Getenv("LOCALAPPDATA"))
	home, _ := os.UserHomeDir()
	if localAppData == "" && home != "" {
		localAppData = filepath.Join(home, "AppData", "Local")
	}
	docs := ""
	localLow := ""
	savedGames := ""
	if home != "" {
		docs = filepath.Join(home, "Documents")
		localLow = filepath.Join(home, "AppData", "LocalLow")
		savedGames = filepath.Join(home, "Saved Games")
	}
	publicDocs := ""
	if pub := strings.TrimSpace(os.Getenv("PUBLIC")); pub != "" {
		publicDocs = filepath.Join(pub, "Documents")
	}
	programData := strings.TrimSpace(os.Getenv("ProgramData"))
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
