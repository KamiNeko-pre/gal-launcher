package domain

// LaunchFileType identifies supported executable/shortcut entry types.
type LaunchFileType string

const (
	LaunchFileEXE     LaunchFileType = "EXE"
	LaunchFileBAT     LaunchFileType = "BAT"
	LaunchFileCMD     LaunchFileType = "CMD"
	LaunchFileLNK     LaunchFileType = "LNK"
	LaunchFileUnknown LaunchFileType = "UNKNOWN"
)

// ISOPurpose classifies mounted ISO image content.
type ISOPurpose string

const (
	ISOPurposeGame      ISOPurpose = "game"
	ISOPurposeInstaller ISOPurpose = "installer"
	ISOPurposeDataDisc  ISOPurpose = "data-disc"
	ISOPurposeUnknown   ISOPurpose = "unknown"
	ISOPurposeEmulator  ISOPurpose = "emulator"
)

// LaunchReason enumerates structured launch failure or cancellation reasons.
type LaunchReason string

const (
	LaunchReasonMissingExecutable       LaunchReason = "missing-executable"
	LaunchReasonLocationUnavailable     LaunchReason = "location-unavailable"
	LaunchReasonMissingISO              LaunchReason = "missing-iso"
	LaunchReasonMissingISOEntry         LaunchReason = "missing-iso-entry"
	LaunchReasonISOMountFailed          LaunchReason = "iso-mount-failed"
	LaunchReasonISOLaunchUnconfirmed    LaunchReason = "iso-launch-unconfirmed"
	LaunchReasonMissingWorkingDirectory LaunchReason = "missing-working-directory"
	LaunchReasonLocaleLaunchUnavailable LaunchReason = "locale-launch-unavailable"
	LaunchReasonCancelled               LaunchReason = "cancelled"
	LaunchReasonUACCancelled            LaunchReason = "uac-cancelled"
)

// LaunchRecovery suggests a user recovery action when launch fails.
type LaunchRecovery string

const (
	LaunchRecoverySelectLocaleTool    LaunchRecovery = "select-locale-tool"
	LaunchRecoveryLaunchWithoutLocale LaunchRecovery = "launch-without-locale"
	LaunchRecoverySelectLaunchFile    LaunchRecovery = "select-launch-file"
)

// LaunchPlan describes the resolved execution parameters for launching a game.
type LaunchPlan struct {
	GameID            string         `json:"gameId"`
	ExecutablePath    string         `json:"executablePath"`
	Arguments         string         `json:"arguments,omitempty"`
	WorkingDirectory  string         `json:"workingDirectory"`
	FileType          LaunchFileType `json:"fileType"`
	TargetPath        string         `json:"targetPath,omitempty"`
	TargetArguments   string         `json:"targetArguments,omitempty"`
	TargetWorkingDir  string         `json:"targetWorkingDirectory,omitempty"`
	RunAsAdmin        bool           `json:"runAsAdministrator,omitempty"`
	UseLocaleEmulator bool           `json:"useLocaleEmulator,omitempty"`
	LocaleToolPath    string         `json:"localeToolPath,omitempty"`
	UseMagpie         bool           `json:"useMagpie,omitempty"`
	MagpiePresetID    MagpiePresetID `json:"magpiePresetId,omitempty"`
	ISOPath           string         `json:"isoPath,omitempty"`
	ISOInternalPath   string         `json:"isoInternalPath,omitempty"`
}

// LaunchResult reports the outcome of a launch attempt.
type LaunchResult struct {
	Launched                  bool           `json:"launched"`
	Reason                    LaunchReason   `json:"reason,omitempty"`
	ISODrivePath              string         `json:"isoDrivePath,omitempty"`
	Recovery                  LaunchRecovery `json:"recovery,omitempty"`
	SuggestedWorkingDirectory string         `json:"suggestedWorkingDirectory,omitempty"`
	Details                   string         `json:"details,omitempty"`
	SessionID                 string         `json:"sessionId,omitempty"`
	StartedAt                 string         `json:"startedAt,omitempty"`
	Tracked                   bool           `json:"tracked,omitempty"`
	IntegrationWarning        string         `json:"integrationWarning,omitempty"`
}

// LaunchScanOptions limits depth, count, and duration of directory scans.
type LaunchScanOptions struct {
	MaxDepth       int `json:"maxDepth,omitempty"`
	MaxFiles       int `json:"maxFiles,omitempty"`
	MaxGameFolders int `json:"maxGameFolders,omitempty"`
	MaxDurationMs  int `json:"maxDurationMs,omitempty"`
}

// LaunchScanIssue records a skipped or bounded path during a bulk scan.
type LaunchScanIssue struct {
	Path   string `json:"path"`
	Code   string `json:"code"`
	Reason string `json:"reason"`
}

// LaunchCandidate represents a discovered executable candidate.
type LaunchCandidate struct {
	Title                  string         `json:"title"`
	OriginalTitle          string         `json:"originalTitle,omitempty"`
	ExecutablePath         string         `json:"executablePath"`
	InstallPath            string         `json:"installPath"`
	WorkingDirectory       string         `json:"workingDirectory"`
	RelativePath           string         `json:"relativePath"`
	Recommended            bool           `json:"recommended"`
	NeedsReview            bool           `json:"needsReview"`
	SelectionReason        string         `json:"selectionReason,omitempty"`
	LaunchIconDataUrl      string         `json:"launchIconDataUrl,omitempty"`
	LaunchFileType         LaunchFileType `json:"launchFileType,omitempty"`
	LaunchTargetPath       string         `json:"launchTargetPath,omitempty"`
	LaunchTargetArguments  string         `json:"launchTargetArguments,omitempty"`
	LaunchTargetWorkingDir string         `json:"launchTargetWorkingDirectory,omitempty"`
}

// LaunchScanItem groups scan findings per game directory.
type LaunchScanItem struct {
	Path                string             `json:"path"`
	RelativePath        string             `json:"relativePath"`
	ScanRootPath        string             `json:"scanRootPath,omitempty"`
	ScanOptions         *LaunchScanOptions `json:"scanOptions,omitempty"`
	IsInput             bool               `json:"isInput,omitempty"`
	Status              string             `json:"status"` // ready | needs-review | no-launch-file | incomplete | skipped | iso
	CandidatePaths      []string           `json:"candidatePaths"`
	SelectedLaunchPaths []string           `json:"selectedLaunchPaths,omitempty"`
	ISOPaths            []string           `json:"isoPaths"`
	Issues              []LaunchScanIssue  `json:"issues"`
}

// LaunchScanResult holds the final result of a bulk directory scan.
type LaunchScanResult struct {
	RootPaths          []string          `json:"rootPaths,omitempty"`
	RootPath           string            `json:"rootPath"`
	GameFolderCount    int               `json:"gameFolderCount,omitempty"`
	ScannedFiles       int               `json:"scannedFiles"`
	SkippedLinks       int               `json:"skippedLinks"`
	SkippedDirectories int               `json:"skippedDirectories"`
	LimitReached       bool              `json:"limitReached"`
	TimeLimitReached   bool              `json:"timeLimitReached,omitempty"`
	Cancelled          bool              `json:"cancelled,omitempty"`
	NeedsReviewCount   int               `json:"needsReviewCount,omitempty"`
	Candidates         []LaunchCandidate `json:"candidates"`
	Items              []LaunchScanItem  `json:"items"`
}

// LaunchScanProgress reports incremental bulk scan progress.
type LaunchScanProgress struct {
	GameFolderCount    int  `json:"gameFolderCount,omitempty"`
	ScannedFiles       int  `json:"scannedFiles"`
	CandidateCount     int  `json:"candidateCount"`
	NeedsReviewCount   int  `json:"needsReviewCount,omitempty"`
	SkippedDirectories int  `json:"skippedDirectories"`
	SkippedLinks       int  `json:"skippedLinks"`
	LimitReached       bool `json:"limitReached"`
	TimeLimitReached   bool `json:"timeLimitReached,omitempty"`
}

// LaunchIconMetadata holds shortcut resolution and extracted icon metadata.
type LaunchIconMetadata struct {
	FileName               string         `json:"fileName"`
	Exists                 bool           `json:"exists"`
	FileSize               *int64         `json:"fileSize"`
	ModifiedAt             *int64         `json:"modifiedAt"`
	ShortcutError          *string        `json:"shortcutError"`
	IconDataUrl            string         `json:"iconDataUrl"`
	IconSource             string         `json:"iconSource"`
	IconFallback           bool           `json:"iconFallback"`
	FileType               LaunchFileType `json:"fileType"`
	TargetPath             *string        `json:"targetPath"`
	TargetArguments        *string        `json:"targetArguments"`
	TargetWorkingDirectory *string        `json:"targetWorkingDirectory"`
}

// ProcessIdentity uniquely identifies a Windows process across PID reuse using
// (PID, CreationTime).
type ProcessIdentity struct {
	ExactOnly    bool   `json:"exactOnly,omitempty"` // Steam protocol: never extend this identity to client/helper children.
	PID          uint32 `json:"pid"`
	ParentPID    uint32 `json:"parentPid"`
	CreationTime int64  `json:"creationTime"` // Windows FILETIME 100ns ticks
	ImagePath    string `json:"imagePath,omitempty"`
	CommandLine  string `json:"commandLine,omitempty"`
}

// SessionObservation represents a live monotonic timer tick for a running game.
type SessionObservation struct {
	GameID     string          `json:"gameId"`
	SessionID  string          `json:"sessionId"`
	Seconds    int64           `json:"seconds"`
	ObservedAt string          `json:"observedAt"`
	State      MonitoringState `json:"state"`
	Reason     string          `json:"reason,omitempty"`
}

// PlaySessionEndedEvent notifies subscribers when an active play session completes.
type PlaySessionEndedEvent struct {
	GameID           string        `json:"gameId"`
	SessionID        string        `json:"sessionId"`
	StartedAt        string        `json:"startedAt"`
	EndedAt          string        `json:"endedAt"`
	DurationSeconds  int64         `json:"durationSeconds"`
	TotalPlaySeconds int64         `json:"totalPlaySeconds,omitempty"`
	Sessions         []PlaySession `json:"sessions,omitempty"`
}

// ISOVolume describes a mounted virtual optical drive volume.
type ISOVolume struct {
	Index       int     `json:"index"`
	DriveLetter *string `json:"driveLetter"`
	Label       string  `json:"label"`
	FileSystem  string  `json:"fileSystem"`
	RootPath    *string `json:"rootPath"`
}

// ISOEntry describes a file or directory inside a mounted ISO volume.
type ISOEntry struct {
	VolumeIndex  int    `json:"volumeIndex"`
	Name         string `json:"name"`
	RelativePath string `json:"relativePath"`
	IsDirectory  bool   `json:"isDirectory"`
	Extension    string `json:"extension"`
}

// ISOMountResult holds lease and volume details after mounting an ISO.
type ISOMountResult struct {
	LeaseID              string      `json:"leaseId"`
	ImagePath            string      `json:"imagePath"`
	MountedByUs          bool        `json:"mountedByUs"`
	Volumes              []ISOVolume `json:"volumes"`
	Entries              []ISOEntry  `json:"entries"`
	ListingTruncated     bool        `json:"listingTruncated"`
	Warnings             []string    `json:"warnings"`
	Purpose              ISOPurpose  `json:"purpose"`
	ShouldRecordPlayTime bool        `json:"shouldRecordPlayTime"`
}

// ISOReleaseResult reports the result of releasing an ISO mount lease.
type ISOReleaseResult struct {
	Released       bool   `json:"released"`
	RetryScheduled bool   `json:"retryScheduled,omitempty"`
	Blocked        bool   `json:"blocked,omitempty"`
	Reason         string `json:"reason,omitempty"` // game-running | launch-unconfirmed
	Error          string `json:"error,omitempty"`
}

// IntegrationSettings stores per-launch or global tool integration paths.
type IntegrationSettings struct {
	MagpieEnabled      bool   `json:"magpieEnabled,omitempty"`
	MagpiePath         string `json:"magpiePath,omitempty"`
	LocaleEmulatorPath string `json:"localeEmulatorPath,omitempty"`
}

// EnhancementToolID identifies managed external Windows helper tools.
type EnhancementToolID string

const (
	ToolLocaleEmulator EnhancementToolID = "localeEmulator"
	ToolMagpie         EnhancementToolID = "magpie"
	ToolLunaTranslator EnhancementToolID = "lunaTranslator"
)

// EnhancementToolStatus describes installation status of an enhancement tool.
type EnhancementToolStatus struct {
	ID             EnhancementToolID `json:"id"`
	Name           string            `json:"name"`
	Version        string            `json:"version"`
	SourceURL      string            `json:"sourceUrl"`
	License        string            `json:"license"`
	Executable     string            `json:"executable"`
	Status         string            `json:"status"` // not-installed | available
	ExecutablePath *string           `json:"executablePath"`
	Reused         bool              `json:"reused"`
	Error          string            `json:"error,omitempty"`
	ErrorCode      string            `json:"errorCode,omitempty"`
	ConfiguredPath string            `json:"configuredPath,omitempty"`
}

// EnhancementToolProgress reports download/deployment progress for a tool.
type EnhancementToolProgress struct {
	Phase         string            `json:"phase"`
	ToolID        EnhancementToolID `json:"toolId"`
	Version       string            `json:"version"`
	Percent       *float64          `json:"percent"`
	ReceivedBytes int64             `json:"receivedBytes,omitempty"`
	TotalBytes    int64             `json:"totalBytes,omitempty"`
	SourceLabel   string            `json:"sourceLabel,omitempty"`
	Reused        bool              `json:"reused,omitempty"`
	Error         string            `json:"error,omitempty"`
}

// MagpiePresetOption describes a selectable Magpie scaling preset.
type MagpiePresetOption struct {
	ID             MagpiePresetID `json:"id"`
	Label          string         `json:"label"`
	Target         string         `json:"target"`
	Description    string         `json:"description"`
	Recommendation string         `json:"recommendation"`
}

// CacheDirectoryStats reports file count and byte usage for a cache directory.
type CacheDirectoryStats struct {
	Name      string `json:"name"`
	Path      string `json:"path"`
	FileCount int    `json:"fileCount"`
	Bytes     int64  `json:"bytes"`
}

// ProtectedStorageStats reports non-cache protected storage usage.
type ProtectedStorageStats struct {
	FileCount int   `json:"fileCount"`
	Bytes     int64 `json:"bytes"`
}

// CacheStats summarizes disk usage across managed cache directories.
type CacheStats struct {
	Root             string                 `json:"root"`
	Directories      []CacheDirectoryStats  `json:"directories"`
	TotalFiles       int                    `json:"totalFiles"`
	TotalBytes       int64                  `json:"totalBytes"`
	LimitBytes       int64                  `json:"limitBytes,omitempty"`
	ProtectedStorage *ProtectedStorageStats `json:"protectedStorage,omitempty"`
}

// CacheSkipReason explains why a cache file was not deleted during cleanup.
type CacheSkipReason struct {
	Path    string `json:"path"`
	Reason  string `json:"reason"` // in-use | not-regular-file | delete-failed
	Details string `json:"details,omitempty"`
}

// CacheCleanupResult summarizes files deleted and skipped during cache eviction.
type CacheCleanupResult struct {
	LimitBytes  int64             `json:"limitBytes"`
	BeforeBytes int64             `json:"beforeBytes"`
	AfterBytes  int64             `json:"afterBytes"`
	Deleted     []string          `json:"deleted"`
	Skipped     []string          `json:"skipped"`
	SkipReasons []CacheSkipReason `json:"skipReasons,omitempty"`
}

// NetStatusCode classifies HTTP/metadata provider outcomes.
type NetStatusCode string

const (
	NetStatusSuccess     NetStatusCode = "success"
	NetStatusNoMatch     NetStatusCode = "no_match"
	NetStatusNetworkErr  NetStatusCode = "network_error"
	NetStatusRateLimited NetStatusCode = "rate_limited"
	NetStatusParseError  NetStatusCode = "parse_error"
	NetStatusCancelled   NetStatusCode = "cancelled"
)

// NetRequestOptions configures per-request network behavior.
type NetRequestOptions struct {
	TimeoutMs  int               `json:"timeoutMs,omitempty"`
	MaxRetries int               `json:"maxRetries,omitempty"`
	Headers    map[string]string `json:"headers,omitempty"`
}
