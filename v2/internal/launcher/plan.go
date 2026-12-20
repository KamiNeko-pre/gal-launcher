package launcher

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/win32"
)

const (
	// DefaultConfirmTimeout matches legacy windows-launch.cjs bounded launch confirmation window.
	DefaultConfirmTimeout = 8 * time.Second
	// DefaultConfirmRetry matches legacy windows-launch.cjs polling interval.
	DefaultConfirmRetry = 400 * time.Millisecond
)

// FSAdapter abstracts filesystem stat/open operations for deterministic unit testing.
type FSAdapter interface {
	Stat(path string) (fs.FileInfo, error)
	ReadDir(path string) ([]fs.DirEntry, error)
	Open(path string) (*os.File, error)
}

// OSFS implements FSAdapter using the standard os package.
type OSFS struct{}

func (OSFS) Stat(path string) (fs.FileInfo, error)        { return os.Stat(path) }
func (OSFS) ReadDir(path string) ([]fs.DirEntry, error)   { return os.ReadDir(path) }
func (OSFS) Open(path string) (*os.File, error)           { return os.Open(path) }

// ProcessAdapter abstracts Windows process inspection for deterministic launch confirmation tests.
type ProcessAdapter interface {
	Snapshot() ([]domain.ProcessIdentity, error)
	WindowOwnerPIDs(pids []uint32) ([]uint32, error)
}

// Win32ProcessAdapter implements ProcessAdapter with live Win32 calls.
type Win32ProcessAdapter struct{}

func (Win32ProcessAdapter) Snapshot() ([]domain.ProcessIdentity, error) {
	return win32.ProcessSnapshot()
}

func (Win32ProcessAdapter) WindowOwnerPIDs(pids []uint32) ([]uint32, error) {
	return win32.WindowOwnerPIDs(pids)
}

// ShortcutReader abstracts .lnk parsing.
type ShortcutReader func(lnkPath string) (win32.ShortcutInfo, error)

// IconExtractor abstracts icon extraction into a data URL.
type IconExtractor func(filePath string) (string, error)

// IsSupportedLaunchExt reports whether ext (with or without leading dot) is a launchable Windows entry.
func IsSupportedLaunchExt(filePath string) (domain.LaunchFileType, bool) {
	switch strings.ToLower(filepath.Ext(strings.TrimSpace(filePath))) {
	case ".exe":
		return domain.LaunchFileEXE, true
	case ".bat":
		return domain.LaunchFileBAT, true
	case ".cmd":
		return domain.LaunchFileCMD, true
	case ".lnk":
		return domain.LaunchFileLNK, true
	default:
		return domain.LaunchFileUnknown, false
	}
}

// ResolveShortcutLaunch expands a .lnk target into launchGame and monitorGame,
// preserving explicit user working directories while fixing shortcut-folder defaults.
func ResolveShortcutLaunch(game domain.Game, shortcut win32.ShortcutInfo) (launchGame domain.Game, monitorGame domain.Game, err error) {
	targetPath := strings.TrimSpace(shortcut.TargetPath)
	if targetPath == "" {
		targetPath = strings.TrimSpace(game.LaunchTargetPath)
	}
	if targetPath == "" {
		return game, game, domain.NewError(domain.ErrValidation, "快捷方式没有可用目标，请重新选择启动文件")
	}

	configuredCwd := strings.TrimSpace(game.WorkingDirectory)
	installPath := strings.TrimSpace(game.InstallPath)
	usesDefaultDir := configuredCwd == "" || (installPath != "" && strings.EqualFold(filepath.Clean(configuredCwd), filepath.Clean(installPath)))

	shortcutCwd := strings.TrimSpace(shortcut.WorkingDirectory)
	workingDir := configuredCwd
	if usesDefaultDir || workingDir == "" {
		if shortcutCwd != "" {
			workingDir = shortcutCwd
		} else {
			workingDir = filepath.Dir(targetPath)
		}
	}

	embeddedArgs := strings.TrimSpace(shortcut.Arguments)
	if embeddedArgs == "" && shortcut.TargetPath == "" {
		embeddedArgs = strings.TrimSpace(game.LaunchTargetArguments)
	}
	launchArgs := joinNonEmptyArgs(embeddedArgs, game.LaunchArguments)

	launchGame = game
	launchGame.ExecutablePath = targetPath
	launchGame.WorkingDirectory = workingDir
	launchGame.LaunchArguments = launchArgs

	monitorGame = launchGame
	monitorGame.InstallPath = filepath.Dir(targetPath)
	return launchGame, monitorGame, nil
}

// LocaleLaunchOverride describes an optional Locale Emulator invocation wrapper.
type LocaleLaunchOverride struct {
	ToolPath string
	Args     []string
	Cwd      string
}

// BuildLaunchPlan validates game launch metadata and builds a concrete LaunchPlan.
func BuildLaunchPlan(game domain.Game, locale *LocaleLaunchOverride) (domain.LaunchPlan, error) {
	filePath := strings.TrimSpace(game.ExecutablePath)
	if IsValidSteamLaunchURL(filePath) {
		canonical := "steam://rungameid/" + filePath[len("steam://rungameid/"):]
		return domain.LaunchPlan{
			GameID:           game.ID,
			ExecutablePath:   canonical,
			WorkingDirectory: strings.TrimSpace(game.WorkingDirectory),
			FileType:         domain.LaunchFileUnknown,
		}, nil
	}
	fileType, ok := IsSupportedLaunchExt(filePath)
	if !ok {
		return domain.LaunchPlan{}, domain.NewError(domain.ErrUnsupportedFormat, "启动文件仅支持 EXE、BAT、CMD 和 LNK；请重新选择游戏启动文件")
	}

	configuredCwd := strings.TrimSpace(game.WorkingDirectory)
	installPath := strings.TrimSpace(game.InstallPath)
	shortcutCwd := strings.TrimSpace(game.LaunchTargetWorkingDir)
	isDefaultShortcutDir := configuredCwd == "" || (installPath != "" && strings.EqualFold(filepath.Clean(configuredCwd), filepath.Clean(installPath)))

	workingDir := configuredCwd
	if fileType == domain.LaunchFileLNK && shortcutCwd != "" && isDefaultShortcutDir {
		workingDir = shortcutCwd
	} else if workingDir == "" {
		workingDir = filepath.Dir(filePath)
	}

	var localeArgs []string
	execPath := filePath
	if locale != nil {
		for _, a := range locale.Args {
			localeArgs = append(localeArgs, win32.QuoteWindowsArgument(a))
		}
		if strings.TrimSpace(locale.ToolPath) != "" {
			execPath = strings.TrimSpace(locale.ToolPath)
		}
		if strings.TrimSpace(locale.Cwd) != "" {
			workingDir = strings.TrimSpace(locale.Cwd)
		}
	}

	combinedArgs := joinNonEmptyArgs(strings.Join(localeArgs, " "), game.LaunchArguments)
	return domain.LaunchPlan{
		GameID:            game.ID,
		ExecutablePath:    execPath,
		Arguments:         combinedArgs,
		WorkingDirectory:  workingDir,
		FileType:          fileType,
		TargetPath:        game.LaunchTargetPath,
		TargetArguments:   game.LaunchTargetArguments,
		TargetWorkingDir:  game.LaunchTargetWorkingDir,
		RunAsAdmin:        game.RunAsAdministrator,
		UseLocaleEmulator: locale != nil,
		LocaleToolPath:    func() string { if locale != nil { return locale.ToolPath }; return "" }(),
		UseMagpie:         game.MagpieEnabled,
		MagpiePresetID:    game.MagpiePresetID,
		ISOPath:           game.ISOPath,
		ISOInternalPath:   game.ISOInternalPath,
	}, nil
}

// InspectWorkingDirectory checks whether plan.WorkingDirectory exists and is a directory.
// Missing directories return a structured LaunchResult with SuggestedWorkingDirectory;
// permission or hardware I/O errors are propagated without guessing.
func InspectWorkingDirectory(plan domain.LaunchPlan, targetRef string, fsAdapter FSAdapter) (*domain.LaunchResult, error) {
	if fsAdapter == nil {
		fsAdapter = OSFS{}
	}
	info, err := fsAdapter.Stat(plan.WorkingDirectory)
	if err == nil {
		if info.IsDir() {
			return nil, nil
		}
		// Path exists but is a file, not a directory.
		return &domain.LaunchResult{
			Launched:                  false,
			Reason:                    domain.LaunchReasonMissingWorkingDirectory,
			SuggestedWorkingDirectory: suggestedDir(plan, targetRef),
		}, nil
	}
	if isPathMissingError(err) {
		return &domain.LaunchResult{
			Launched:                  false,
			Reason:                    domain.LaunchReasonMissingWorkingDirectory,
			SuggestedWorkingDirectory: suggestedDir(plan, targetRef),
		}, nil
	}
	return nil, err
}

func suggestedDir(plan domain.LaunchPlan, targetRef string) string {
	if strings.TrimSpace(targetRef) != "" {
		return filepath.Dir(targetRef)
	}
	return filepath.Dir(plan.ExecutablePath)
}

func isPathMissingError(err error) bool {
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, os.ErrNotExist) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "not a directory") || strings.Contains(msg, "cannot find the path") || strings.Contains(msg, "cannot find the file")
}

func joinNonEmptyArgs(parts ...string) string {
	var out []string
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return strings.Join(out, " ")
}

// MonitorRootForGame resolves the directory scope used for fallback baseline process attribution.
func MonitorRootForGame(game domain.Game) string {
	if strings.TrimSpace(game.InstallPath) != "" {
		return strings.TrimSpace(game.InstallPath)
	}
	if strings.TrimSpace(game.WorkingDirectory) != "" {
		return strings.TrimSpace(game.WorkingDirectory)
	}
	if strings.TrimSpace(game.ExecutablePath) != "" {
		return filepath.Dir(strings.TrimSpace(game.ExecutablePath))
	}
	return ""
}

// IsUsableProcessRoot prevents monitoring root drive directories like "C:\" where unrelated processes live.
func IsUsableProcessRoot(root string) bool {
	trimmed := strings.TrimSpace(root)
	if trimmed == "" {
		return false
	}
	cleaned := filepath.Clean(trimmed)
	vol := filepath.VolumeName(cleaned)
	rest := strings.TrimPrefix(cleaned, vol)
	rest = strings.TrimLeft(rest, `\/`)
	return len(rest) >= 4
}
