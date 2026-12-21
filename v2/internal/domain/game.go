package domain

import (
	"encoding/json"
	"strings"
)

// GameStatus represents a user's progress state for a game.
type GameStatus string

const (
	StatusWantToPlay GameStatus = "想玩"
	StatusNotStarted GameStatus = "未开始"
	StatusInProgress GameStatus = "进行中"
	StatusCompleted  GameStatus = "已通关"
	StatusOnHold     GameStatus = "搁置"
)

// ValidGameStatus reports whether s is one of the supported status values.
func ValidGameStatus(s GameStatus) bool {
	switch s {
	case StatusWantToPlay, StatusNotStarted, StatusInProgress, StatusCompleted, StatusOnHold:
		return true
	default:
		return false
	}
}

// MagpiePresetID selects a scaling preset for Magpie integration.
type MagpiePresetID string

const (
	MagpiePresetLight    MagpiePresetID = "light"
	MagpiePresetBalanced MagpiePresetID = "balanced"
	MagpiePresetQuality  MagpiePresetID = "quality"
	MagpiePresetFourK    MagpiePresetID = "fourK"
)

// HeroFitMode selects how a game's landscape hero visual fills its display frame.
type HeroFitMode string

const (
	HeroFitContain HeroFitMode = "contain"
	HeroFitCover   HeroFitMode = "cover"
)

// ValidHeroFitMode reports whether m is empty or a supported hero fit mode.
func ValidHeroFitMode(m HeroFitMode) bool {
	return m == "" || m == HeroFitContain || m == HeroFitCover
}

// TranslationStatus tracks description translation outcomes.
type TranslationStatus string

const (
	TranslationSuccess   TranslationStatus = "success"
	TranslationAlreadyZh TranslationStatus = "already_zh"
	TranslationFailed    TranslationStatus = "failed"
	TranslationPartial   TranslationStatus = "partial"
	TranslationEmpty     TranslationStatus = "empty"
)

// BgmRatingStatus tracks Bangumi rating lookup outcomes.
type BgmRatingStatus string

const (
	BgmRatingSuccess     BgmRatingStatus = "success"
	BgmRatingNoMatch     BgmRatingStatus = "no_match"
	BgmRatingNetworkErr  BgmRatingStatus = "network_error"
	BgmRatingRateLimited BgmRatingStatus = "rate_limited"
	BgmRatingParseError  BgmRatingStatus = "parse_error"
	BgmRatingStale       BgmRatingStatus = "stale"
)

// MonitoringState tracks active session process monitoring state.
type MonitoringState string

const (
	MonitoringRunning   MonitoringState = "running"
	MonitoringFrozen    MonitoringState = "frozen"
	MonitoringUntracked MonitoringState = "untracked"
)

// PlaySession records a single completed play session.
type PlaySession struct {
	SessionID       string `json:"sessionId"`
	StartedAt       string `json:"startedAt"`
	EndedAt         string `json:"endedAt"`
	DurationSeconds int64  `json:"durationSeconds"`
	Note            string `json:"note,omitempty"`
}

// TitleAlias handles both legacy string aliases and language-tagged alias objects.
type TitleAlias struct {
	Title    string `json:"title"`
	Language string `json:"language,omitempty"`
}

// UnmarshalJSON decodes either a bare string or an object {title, language}.
func (a *TitleAlias) UnmarshalJSON(data []byte) error {
	var str string
	if err := json.Unmarshal(data, &str); err == nil {
		a.Title = str
		a.Language = ""
		return nil
	}
	type rawAlias struct {
		Title    string `json:"title"`
		Language string `json:"language,omitempty"`
	}
	var obj rawAlias
	if err := json.Unmarshal(data, &obj); err != nil {
		return err
	}
	a.Title = obj.Title
	a.Language = obj.Language
	return nil
}

// MarshalJSON preserves compact string representation when Language is empty.
func (a TitleAlias) MarshalJSON() ([]byte, error) {
	if a.Language == "" {
		return json.Marshal(a.Title)
	}
	type rawAlias struct {
		Title    string `json:"title"`
		Language string `json:"language,omitempty"`
	}
	return json.Marshal(rawAlias{Title: a.Title, Language: a.Language})
}

// LocalizedTitles stores explicit provider titles by language code.
type LocalizedTitles struct {
	Zh string `json:"zh,omitempty"`
	Ja string `json:"ja,omitempty"`
	En string `json:"en,omitempty"`
}

// LocaleEmulatorConfig stores per-game Locale Emulator settings.
type LocaleEmulatorConfig struct {
	Enabled        bool   `json:"enabled"`
	ExecutablePath string `json:"executablePath"`
}

// Game represents the complete persisted state of a game entry.
type Game struct {
	ID                          string                `json:"id"`
	Title                       string                `json:"title"`
	OriginalTitle               string                `json:"originalTitle"`
	TitleAliases                []TitleAlias          `json:"titleAliases,omitempty"`
	LocalizedTitles             *LocalizedTitles      `json:"localizedTitles,omitempty"`
	PreferProviderName          bool                  `json:"preferProviderName,omitempty"`
	Description                 string                `json:"description"`
	DescriptionOriginal         string                `json:"descriptionOriginal,omitempty"`
	DescriptionZh               string                `json:"descriptionZh,omitempty"`
	TranslationStatus           TranslationStatus     `json:"translationStatus,omitempty"`
	TranslationUpdatedAt        string                `json:"translationUpdatedAt,omitempty"`
	DescriptionSourceHash       string                `json:"descriptionSourceHash,omitempty"`
	MetadataSource              string                `json:"metadataSource,omitempty"`
	MetadataSourceID            string                `json:"metadataSourceId,omitempty"`
	MetadataConfidence          *float64              `json:"metadataConfidence,omitempty"`
	MetadataReviewCandidates    []MetadataCandidate   `json:"metadataReviewCandidates,omitempty"`
	MetadataReviewQueuedAt      string                `json:"metadataReviewQueuedAt,omitempty"`
	MetadataManualFields        []string              `json:"metadataManualFields,omitempty"`
	Developer                   string                `json:"developer"`
	ReleaseDate                 string                `json:"releaseDate"`
	InstallPath                 string                `json:"installPath"`
	ExecutablePath              string                `json:"executablePath"`
	LaunchArguments             string                `json:"launchArguments,omitempty"`
	AlternateLaunchPaths        []string              `json:"alternateLaunchPaths,omitempty"`
	LaunchIconDataUrl           string                `json:"launchIconDataUrl,omitempty"`
	LaunchFileType              LaunchFileType        `json:"launchFileType,omitempty"`
	LaunchTargetPath            string                `json:"launchTargetPath,omitempty"`
	LaunchTargetArguments       string                `json:"launchTargetArguments,omitempty"`
	LaunchTargetWorkingDir      string                `json:"launchTargetWorkingDirectory,omitempty"`
	ISOPath                     string                `json:"isoPath,omitempty"`
	ISOInternalPath             string                `json:"isoInternalPath,omitempty"`
	ISOVolumeIndex              *int                  `json:"isoVolumeIndex,omitempty"`
	ISOVolumeLabel              string                `json:"isoVolumeLabel,omitempty"`
	ISOVolumeFileSystem         string                `json:"isoVolumeFileSystem,omitempty"`
	ISOPurpose                  ISOPurpose            `json:"isoPurpose,omitempty"`
	RunAsAdministrator          bool                  `json:"runAsAdministrator,omitempty"`
	SavePaths                   []string              `json:"savePaths,omitempty"`
	LocaleEmulator              *LocaleEmulatorConfig `json:"localeEmulator,omitempty"`
	MagpieEnabled               bool                  `json:"magpieEnabled,omitempty"`
	MagpiePresetID              MagpiePresetID        `json:"magpiePresetId,omitempty"`
	WorkingDirectory            string                `json:"workingDirectory"`
	CoverPath                   string                `json:"coverPath"`
	BackgroundPath              string                `json:"backgroundPath"`
	HeroFit                     HeroFitMode           `json:"heroFit,omitempty"`
	HeroFocalX                  *float64              `json:"heroFocalX,omitempty"`
	HeroFocalY                  *float64              `json:"heroFocalY,omitempty"`
	Status                      GameStatus            `json:"status"`
	Archived                    bool                  `json:"archived,omitempty"`
	ArchivedInstallPath         string                `json:"archivedInstallPath,omitempty"`
	ArchivedAt                  string                `json:"archivedAt,omitempty"`
	Nsfw                        *bool                 `json:"nsfw,omitempty"`
	Tags                        []string              `json:"tags"`
	Rating                      float64               `json:"rating"`
	RatingNote                  string                `json:"ratingNote,omitempty"`
	BgmScore                    *float64              `json:"bgmScore,omitempty"`
	BgmScoreCount               *int                  `json:"bgmScoreCount,omitempty"`
	BgmRank                     *int                  `json:"bgmRank,omitempty"`
	BgmID                       *int                  `json:"bgmId,omitempty"`
	BgmRatingStatus             BgmRatingStatus       `json:"bgmRatingStatus,omitempty"`
	BgmRatingCheckedAt          string                `json:"bgmRatingCheckedAt,omitempty"`
	BgmRatingLastAttemptAt      string                `json:"bgmRatingLastAttemptAt,omitempty"`
	BgmRatingNextRetryAt        string                `json:"bgmRatingNextRetryAt,omitempty"`
	PlayCount                   int                   `json:"playCount"`
	TotalPlaySeconds            int64                 `json:"totalPlaySeconds"`
	SteamAppID                  int                   `json:"steamAppId,omitempty"`
	SteamPlaySeconds            int64                 `json:"steamPlaySeconds,omitempty"`
	SteamSyncedAt               string                `json:"steamSyncedAt,omitempty"`
	PlayTimeAdjustmentSeconds   *int64                `json:"playTimeAdjustmentSeconds,omitempty"`
	PlayTimeAdjustmentUpdatedAt *string               `json:"playTimeAdjustmentUpdatedAt,omitempty"`
	CurrentSessionID            *string               `json:"currentSessionId,omitempty"`
	CurrentSessionStartedAt     *string               `json:"currentSessionStartedAt,omitempty"`
	CurrentSessionObservedSecs  *int64                `json:"currentSessionObservedSeconds,omitempty"`
	CurrentSessionObservedAt    *string               `json:"currentSessionObservedAt,omitempty"`
	CurrentSessionMonitoring    *MonitoringState      `json:"currentSessionMonitoringState,omitempty"`
	LastPlayedAt                *string               `json:"lastPlayedAt"`
	CreatedAt                   string                `json:"createdAt"`
	UpdatedAt                   string                `json:"updatedAt"`
	Sessions                    []PlaySession         `json:"sessions,omitempty"`
	BookshelfIDs                []string              `json:"bookshelfIds,omitempty"`
}

// AddManualSessionRequest records a backfilled manual play session on a specific local date.
type AddManualSessionRequest struct {
	GameID          string `json:"gameId"`
	Date            string `json:"date"` // YYYY-MM-DD (local date)
	DurationMinutes int64  `json:"durationMinutes"`
	Note            string `json:"note,omitempty"`
}

// HeatmapDayGame summarizes one game's play duration on a given local calendar day.
type HeatmapDayGame struct {
	GameID   string `json:"gameId"`
	Title    string `json:"title"`
	Seconds  int64  `json:"seconds"`
	Sessions int    `json:"sessions,omitempty"`
}

// PlayStatsHeatmapDay summarizes play activity for one local calendar day.
type PlayStatsHeatmapDay struct {
	Date     string           `json:"date"`
	Count    int              `json:"count"`
	Level    int              `json:"level"`
	Seconds  int64            `json:"seconds"`
	Sessions int              `json:"sessions"`
	Games    []HeatmapDayGame `json:"games,omitempty"`
}

// PlayStatsTopItem summarizes a top game, developer, or tag entry in play stats.
type PlayStatsTopItem struct {
	ID           string `json:"id,omitempty"`
	Name         string `json:"name"`
	Seconds      int64  `json:"seconds"`
	SessionCount int    `json:"sessionCount,omitempty"`
	GameCount    int    `json:"gameCount,omitempty"`
	CoverPath    string `json:"coverPath,omitempty"`
}

// PlayStatsSummary aggregates play_sessions for the annual dashboard without
// mixing manual playTimeAdjustmentSeconds or steamPlaySeconds into daily heatmaps.
type PlayStatsSummary struct {
	Year                  int                   `json:"year"`
	AvailableYears        []int                 `json:"availableYears"`
	TotalSeconds          int64                 `json:"totalSeconds"`
	TotalRecordedSeconds  int64                 `json:"totalRecordedSeconds"`
	TotalSessions         int                   `json:"totalSessions"`
	AverageSessionSeconds int64                 `json:"averageSessionSeconds"`
	PeakHour              int                   `json:"peakHour"`
	ActiveDays            int                   `json:"activeDays"`
	LongestStreakDays     int                   `json:"longestStreakDays"`
	Heatmap               []PlayStatsHeatmapDay `json:"heatmap"`
	MonthlySeconds        [12]int64             `json:"monthlySeconds"`
	MonthlySessions       [12]int               `json:"monthlySessions"`
	HourlySeconds         [24]int64             `json:"hourlySeconds"`
	HourlySessions        [24]int               `json:"hourlySessions"`
	StatusCounts          map[string]int        `json:"statusCounts"`
	TopGames              []PlayStatsTopItem    `json:"topGames"`
	TopDevelopers         []PlayStatsTopItem    `json:"topDevelopers"`
	TopTags               []PlayStatsTopItem    `json:"topTags"`
}

// Validate checks core invariants on a Game record.
func (g Game) Validate() error {
	if strings.TrimSpace(g.ID) == "" {
		return NewError(ErrValidation, "游戏条目缺少有效 ID")
	}
	if g.Status != "" && !ValidGameStatus(g.Status) {
		return NewError(ErrValidation, "游戏状态无效: "+string(g.Status))
	}
	return nil
}

// HasManualField reports whether fieldName is locked by user manual edits.
func (g Game) HasManualField(fieldName string) bool {
	for _, f := range g.MetadataManualFields {
		if f == fieldName {
			return true
		}
	}
	return false
}
