package domain

// SteamGameCandidate describes a Steam title discovered via local VDF/ACF or Steam Web API.
type SteamGameCandidate struct {
	AppID             int      `json:"appId"`
	Name              string   `json:"name"`
	InstallDir        string   `json:"installDir,omitempty"`
	ExecutablePath    string   `json:"executablePath,omitempty"`
	ExecutableOptions []string `json:"executableOptions,omitempty"`
	LaunchURL         string   `json:"launchUrl,omitempty"`
	HasPlaytime       bool     `json:"hasPlaytime"`
	PlaytimeMinutes   int64    `json:"playtimeMinutes"`
	PlaytimeSeconds   int64    `json:"playtimeSeconds"`
	LastPlayedAt      string   `json:"lastPlayedAt,omitempty"`
	IconURL           string   `json:"iconUrl,omitempty"`
	HeaderImageURL    string   `json:"headerImageUrl,omitempty"`
	Tags              []string `json:"tags,omitempty"`
	IsVisualNovel     bool     `json:"isVisualNovel,omitempty"`
	Source            string   `json:"source"` // "local" | "webapi"
	MatchedGameID     string   `json:"matchedGameId,omitempty"`
	MatchedGameTitle  string   `json:"matchedGameTitle,omitempty"`
	AlreadyImported   bool     `json:"alreadyImported,omitempty"`
}

type SteamLocalAccount struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// SteamScanResult wraps discovered Steam games and non-fatal diagnostic warnings.
type SteamScanResult struct {
	Accounts        []SteamLocalAccount  `json:"accounts,omitempty"`
	SelectedAccount string               `json:"selectedAccount,omitempty"`
	SteamPath       string               `json:"steamPath,omitempty"`
	Source          string               `json:"source"` // "local" | "webapi"
	Games           []SteamGameCandidate `json:"games"`
	Warnings        []string             `json:"warnings,omitempty"`
}

// SteamImportSelection represents one user-selected Steam game to import or sync.
type SteamImportSelection struct {
	AppID               int    `json:"appId"`
	Name                string `json:"name"`
	InstallDir          string `json:"installDir,omitempty"`
	ExecutablePath      string `json:"executablePath,omitempty"`
	ConfigureLaunchMode bool   `json:"configureLaunchMode,omitempty"`
	LaunchMode          string `json:"launchMode,omitempty"` // "steam" | "exe"
	PlaytimeSeconds     *int64 `json:"playtimeSeconds,omitempty"`
	LastPlayedAt        string `json:"lastPlayedAt,omitempty"`
	HeaderImageURL      string `json:"headerImageUrl,omitempty"`
	TargetGameID        string `json:"targetGameId,omitempty"`
}

// SteamImportApplyResult reports created and merged/updated library entries from Steam import.
type SteamImportApplyResult struct {
	Created []Game `json:"created"`
	Updated []Game `json:"updated"`
	Skipped int    `json:"skipped"`
}
