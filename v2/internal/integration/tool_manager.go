package integration

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"gal-launcher-v2/internal/domain"
)

// ToolDefinition pins upstream official version, URL, mirror candidates, SHA-256 checksum, and runtime files.
type ToolDefinition struct {
	ID                       domain.EnhancementToolID
	Name                     string
	Version                  string
	ArchiveName              string
	DownloadURL              string
	MirrorURLs               []string
	LatestReleaseAPIURLs     []string
	SourceURL                string
	License                  string
	Executable               string
	RequiredFiles            []string
	DirectoryName            string
	SHA256                   string
	AllowAnyInstalledVersion bool
}

// ToolDefinitions matches the exact pinned upstream releases plus domestic mirror candidates.
var ToolDefinitions = map[domain.EnhancementToolID]ToolDefinition{
	domain.ToolLocaleEmulator: {
		ID:          domain.ToolLocaleEmulator,
		Name:        "Locale Emulator",
		Version:     "2.5.0.1",
		ArchiveName: "Locale.Emulator.2.5.0.1.zip",
		DownloadURL: "https://github.com/xupefei/Locale-Emulator/releases/download/v2.5.0.1/Locale.Emulator.2.5.0.1.zip",
		MirrorURLs: []string{
			"https://ghfast.top/https://github.com/xupefei/Locale-Emulator/releases/download/v2.5.0.1/Locale.Emulator.2.5.0.1.zip",
			"https://gh-proxy.com/https://github.com/xupefei/Locale-Emulator/releases/download/v2.5.0.1/Locale.Emulator.2.5.0.1.zip",
			"https://ghproxy.net/https://github.com/xupefei/Locale-Emulator/releases/download/v2.5.0.1/Locale.Emulator.2.5.0.1.zip",
			"https://hk.gh-proxy.com/https://github.com/xupefei/Locale-Emulator/releases/download/v2.5.0.1/Locale.Emulator.2.5.0.1.zip",
			"https://gh-proxy.org/https://github.com/xupefei/Locale-Emulator/releases/download/v2.5.0.1/Locale.Emulator.2.5.0.1.zip",
		},
		SourceURL:     "https://github.com/xupefei/Locale-Emulator",
		License:       "MIT",
		Executable:    "LEProc.exe",
		RequiredFiles: []string{"LEProc.exe", "LEInstaller.exe", "LoaderDll.dll", "LocaleEmulator.dll"},
		DirectoryName: "locale-emulator",
		SHA256:        "808ff584426d52cc775ad6406da00622f454be95bd4c8fbca42eef4b7235ad5c",
	},
	domain.ToolMagpie: {
		ID:          domain.ToolMagpie,
		Name:        "Magpie",
		Version:     "0.12.1",
		ArchiveName: "Magpie-v0.12.1-x64.zip",
		DownloadURL: "https://github.com/Blinue/Magpie/releases/download/v0.12.1/Magpie-v0.12.1-x64.zip",
		MirrorURLs: []string{
			"https://ghfast.top/https://github.com/Blinue/Magpie/releases/download/v0.12.1/Magpie-v0.12.1-x64.zip",
			"https://gh-proxy.com/https://github.com/Blinue/Magpie/releases/download/v0.12.1/Magpie-v0.12.1-x64.zip",
			"https://ghproxy.net/https://github.com/Blinue/Magpie/releases/download/v0.12.1/Magpie-v0.12.1-x64.zip",
			"https://hk.gh-proxy.com/https://github.com/Blinue/Magpie/releases/download/v0.12.1/Magpie-v0.12.1-x64.zip",
			"https://gh-proxy.org/https://github.com/Blinue/Magpie/releases/download/v0.12.1/Magpie-v0.12.1-x64.zip",
		},
		SourceURL:     "https://github.com/Blinue/Magpie",
		License:       "MIT",
		Executable:    "Magpie.exe",
		RequiredFiles: []string{"Magpie.exe"},
		DirectoryName: "magpie",
		SHA256:        "8bc8bc233438f546b7996b00b21d7376f4f7d3d8a4940e6a8800babd2225b2de",
	},
	domain.ToolLunaTranslator: {
		ID:          domain.ToolLunaTranslator,
		Name:        "LunaTranslator",
		Version:     "12.1.4.5",
		ArchiveName: "LunaTranslator_x64.zip",
		DownloadURL: "https://github.com/HIllya51/LunaTranslator/releases/download/v12.1.4.5/LunaTranslator_x64.zip",
		MirrorURLs: []string{
			"https://ghfast.top/https://github.com/HIllya51/LunaTranslator/releases/download/v12.1.4.5/LunaTranslator_x64.zip",
			"https://gh-proxy.com/https://github.com/HIllya51/LunaTranslator/releases/download/v12.1.4.5/LunaTranslator_x64.zip",
			"https://ghproxy.net/https://github.com/HIllya51/LunaTranslator/releases/download/v12.1.4.5/LunaTranslator_x64.zip",
			"https://hk.gh-proxy.com/https://github.com/HIllya51/LunaTranslator/releases/download/v12.1.4.5/LunaTranslator_x64.zip",
			"https://gh-proxy.org/https://github.com/HIllya51/LunaTranslator/releases/download/v12.1.4.5/LunaTranslator_x64.zip",
		},
		LatestReleaseAPIURLs: []string{
			"https://lunatranslator.org/version?arch=x64&target=win10",
			"https://ghfast.top/https://api.github.com/repos/HIllya51/LunaTranslator/releases/latest",
			"https://gh-proxy.com/https://api.github.com/repos/HIllya51/LunaTranslator/releases/latest",
			"https://ghproxy.net/https://api.github.com/repos/HIllya51/LunaTranslator/releases/latest",
			"https://hk.gh-proxy.com/https://api.github.com/repos/HIllya51/LunaTranslator/releases/latest",
			"https://gh-proxy.org/https://api.github.com/repos/HIllya51/LunaTranslator/releases/latest",
			"https://api.github.com/repos/HIllya51/LunaTranslator/releases/latest",
		},
		SourceURL:                "https://github.com/HIllya51/LunaTranslator",
		License:                  "GPL-3.0",
		Executable:               "LunaTranslator.exe",
		RequiredFiles:            []string{"LunaTranslator.exe", "LunaTranslator_admin.exe", "files/LunaSubprocess32.exe", "files/LunaSubprocess64.exe"},
		DirectoryName:            "luna-translator",
		SHA256:                   "22bac8be03d874a8b3c960292f0c74a61c5494eca12c14b7730f3eb68e3b2a68",
		AllowAnyInstalledVersion: true,
	},
}

// HTTPDoer abstracts HTTP requests for deterministic offline tool installation tests.
type HTTPDoer interface {
	Do(req *http.Request) (*http.Response, error)
}

// LocaleRuntimePreparer prepares managed runtime dependencies (e.g. LECommonLibrary.dll) after extraction.
type LocaleRuntimePreparer func(ctx context.Context, toolDir string) error

// ToolManagerConfig configures managed enhancement tool paths and injected dependencies.
type ToolManagerConfig struct {
	RootPath             string
	FS                   FSAdapter
	HTTPClient           HTTPDoer
	LocalAppData         string
	MagpieConfigSource   string
	PrepareLocaleRuntime LocaleRuntimePreparer
	Definitions          map[domain.EnhancementToolID]ToolDefinition
	HeaderTimeout        time.Duration
	ReadIdleTimeout      time.Duration
}

const (
	defaultToolHeaderTimeout   = 15 * time.Second
	defaultToolReadIdleTimeout = 30 * time.Second
)

// ToolManager manages isolated verification, reuse, selection, and installation of LE, Magpie & LunaTranslator.
type ToolManager struct {
	cfg ToolManagerConfig
}

// NewToolManager constructs a ToolManager with safe defaults.
func NewToolManager(cfg ToolManagerConfig) *ToolManager {
	if cfg.FS == nil {
		cfg.FS = OSFS{}
	}
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = http.DefaultClient
	}
	if strings.TrimSpace(cfg.RootPath) == "" {
		cfg.RootPath = filepath.Join(os.TempDir(), "gal-launcher-tools")
	}
	if len(cfg.Definitions) == 0 {
		cfg.Definitions = ToolDefinitions
	}
	if cfg.PrepareLocaleRuntime == nil {
		cfg.PrepareLocaleRuntime = DefaultPrepareLocaleRuntime
	}
	if cfg.HeaderTimeout <= 0 {
		cfg.HeaderTimeout = defaultToolHeaderTimeout
	}
	if cfg.ReadIdleTimeout <= 0 {
		cfg.ReadIdleTimeout = defaultToolReadIdleTimeout
	}
	return &ToolManager{cfg: cfg}
}

type currentToolPointer struct {
	ToolID         domain.EnhancementToolID `json:"toolId"`
	Version        string                   `json:"version"`
	ExecutablePath string                   `json:"executablePath"`
}

func (m *ToolManager) getDefinition(toolID domain.EnhancementToolID) (ToolDefinition, error) {
	def, ok := m.cfg.Definitions[toolID]
	if !ok {
		return ToolDefinition{}, &IntegrationError{Code: "unknown-tool", Message: "Unknown enhancement tool: " + string(toolID)}
	}
	return def, nil
}

// Status reports whether toolID has a valid existing managed installation or is not installed.
func (m *ToolManager) Status(toolID domain.EnhancementToolID) (domain.EnhancementToolStatus, error) {
	def, err := m.getDefinition(toolID)
	if err != nil {
		return domain.EnhancementToolStatus{}, err
	}
	if st, ok := m.existingStatus(def); ok {
		return st, nil
	}
	return domain.EnhancementToolStatus{
		ID:             def.ID,
		Name:           def.Name,
		Version:        def.Version,
		SourceURL:      def.SourceURL,
		License:        def.License,
		Executable:     def.Executable,
		Status:         "not-installed",
		ExecutablePath: nil,
		Reused:         false,
	}, nil
}

// SelectExisting validates a user-chosen existing tool installation.
func (m *ToolManager) SelectExisting(toolID domain.EnhancementToolID, executablePath string) (domain.EnhancementToolStatus, error) {
	def, err := m.getDefinition(toolID)
	if err != nil {
		return domain.EnhancementToolStatus{}, err
	}
	trimmed := strings.TrimSpace(executablePath)
	if trimmed == "" {
		return domain.EnhancementToolStatus{}, &IntegrationError{Code: "missing-tool-path", Message: "请选择 " + def.Executable}
	}
	resolved, err := filepath.Abs(trimmed)
	if err != nil {
		return domain.EnhancementToolStatus{}, &IntegrationError{Code: "invalid-tool-path", Message: err.Error(), Cause: err}
	}
	if !strings.EqualFold(filepath.Base(resolved), def.Executable) {
		return domain.EnhancementToolStatus{}, &IntegrationError{Code: "invalid-tool-path", Message: "路径必须指向 " + def.Executable}
	}
	val := m.validateTool(def.ID, resolved)
	if !val.OK {
		return domain.EnhancementToolStatus{}, &IntegrationError{Code: val.Code, Message: val.Message, Missing: val.Missing}
	}
	return domain.EnhancementToolStatus{
		ID:             def.ID,
		Name:           def.Name,
		Version:        def.Version,
		SourceURL:      def.SourceURL,
		License:        def.License,
		Executable:     def.Executable,
		Status:         "available",
		ExecutablePath: &resolved,
		Reused:         false,
	}, nil
}

// IsManagedPath reports whether p resides inside this ToolManager's managed RootPath.
func (m *ToolManager) IsManagedPath(p string) bool {
	trimmed := strings.TrimSpace(p)
	if trimmed == "" {
		return false
	}
	rootAbs, err := filepath.Abs(m.cfg.RootPath)
	if err != nil {
		return false
	}
	targetAbs, err := filepath.Abs(trimmed)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(rootAbs, targetAbs)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

func (m *ToolManager) existingStatus(def ToolDefinition) (domain.EnhancementToolStatus, bool) {
	layout, err := m.resolveToolLayout(def)
	if err != nil {
		return domain.EnhancementToolStatus{}, false
	}

	resolvedVersion := def.Version
	exePath, err := ResolveInside(layout.versionRoot, def.Executable)
	if err != nil {
		return domain.EnhancementToolStatus{}, false
	}
	if m.cfg.FS.Exists(layout.currentFile) {
		if raw, rErr := m.cfg.FS.ReadFile(layout.currentFile); rErr == nil {
			var ptr currentToolPointer
			if json.Unmarshal(raw, &ptr) == nil && ptr.ExecutablePath != "" && (ptr.Version == def.Version || def.AllowAnyInstalledVersion) {
				if pointed, absErr := filepath.Abs(ptr.ExecutablePath); absErr == nil {
					if rel, relErr := filepath.Rel(layout.toolRoot, pointed); relErr == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel) {
						exePath = pointed
						if strings.TrimSpace(ptr.Version) != "" {
							resolvedVersion = strings.TrimSpace(ptr.Version)
						}
					}
				}
			}
		}
	}
	if !m.cfg.FS.Exists(exePath) {
		return domain.EnhancementToolStatus{}, false
	}
	if def.ID == domain.ToolMagpie {
		portableCfg, cfgErr := ResolveInside(filepath.Dir(exePath), "config", "config.json")
		if cfgErr != nil || !m.cfg.FS.Exists(portableCfg) {
			return domain.EnhancementToolStatus{}, false
		}
	}
	if len(m.missingRequiredFilesOnDisk(filepath.Dir(exePath), def.RequiredFiles)) > 0 {
		return domain.EnhancementToolStatus{}, false
	}
	if val := m.validateTool(def.ID, exePath); !val.OK {
		return domain.EnhancementToolStatus{}, false
	}
	return domain.EnhancementToolStatus{
		ID:             def.ID,
		Name:           def.Name,
		Version:        resolvedVersion,
		SourceURL:      def.SourceURL,
		License:        def.License,
		Executable:     def.Executable,
		Status:         "available",
		ExecutablePath: &exePath,
		Reused:         true,
	}, true
}

// DiagnoseBrokenManaged checks whether a previously deployed managed installation exists
// via current.json yet is now missing or broken (e.g., quarantined by antivirus).
func (m *ToolManager) DiagnoseBrokenManaged(toolID domain.EnhancementToolID) (configuredPath string, err error) {
	def, dErr := m.getDefinition(toolID)
	if dErr != nil {
		return "", nil
	}
	layout, lErr := m.resolveToolLayout(def)
	if lErr != nil || !m.cfg.FS.Exists(layout.currentFile) {
		return "", nil
	}
	raw, rErr := m.cfg.FS.ReadFile(layout.currentFile)
	if rErr != nil {
		return layout.currentFile, &IntegrationError{Code: "deployment-invalid", Message: def.Name + " 版本标记文件不可读取", Cause: rErr}
	}
	var ptr currentToolPointer
	if json.Unmarshal(raw, &ptr) != nil || strings.TrimSpace(ptr.ExecutablePath) == "" {
		return layout.currentFile, &IntegrationError{Code: "deployment-invalid", Message: def.Name + " 部署记录已损坏，请重新部署"}
	}
	exePath := strings.TrimSpace(ptr.ExecutablePath)
	if !m.cfg.FS.Exists(exePath) {
		return exePath, newDefenderQuarantineError(def.Name, layout.toolRoot, []string{def.Executable}, nil)
	}
	if missing := m.missingRequiredFilesOnDisk(filepath.Dir(exePath), def.RequiredFiles); len(missing) > 0 {
		return exePath, newDefenderQuarantineError(def.Name, layout.toolRoot, missing, nil)
	}
	val := m.validateTool(def.ID, exePath)
	if !val.OK {
		return exePath, &IntegrationError{Code: val.Code, Message: val.Message, Missing: val.Missing}
	}
	return "", nil
}

func (m *ToolManager) validateTool(toolID domain.EnhancementToolID, exePath string) ValidationResult {
	switch toolID {
	case domain.ToolLocaleEmulator:
		return ValidateLocaleEmulator(exePath, m.cfg.FS)
	case domain.ToolMagpie:
		return ValidateMagpiePath(exePath, m.cfg.FS)
	case domain.ToolLunaTranslator:
		return ValidateLunaTranslator(exePath, m.cfg.FS)
	default:
		return ValidationResult{OK: false, Code: "unknown-tool", Message: "未知的增强工具：" + string(toolID)}
	}
}

func (m *ToolManager) missingRequiredFilesOnDisk(exeDir string, required []string) []string {
	var missing []string
	for _, req := range required {
		norm := strings.TrimPrefix(strings.ReplaceAll(req, `\`, "/"), "./")
		parts := strings.Split(norm, "/")
		p, err := ResolveInside(exeDir, parts...)
		if err != nil || !m.cfg.FS.Exists(p) {
			missing = append(missing, req)
		}
	}
	return missing
}

// InstallOptions configures a managed tool install run.
type InstallOptions struct {
	LocalArchivePath string
	OnProgress       func(domain.EnhancementToolProgress)
}

// Install checks for an existing valid installation, or downloads/reads the archive,
// validates ZipSlip safety and SHA-256 digest, extracts, configures, validates, and promotes atomically.
func (m *ToolManager) Install(ctx context.Context, toolID domain.EnhancementToolID, opts InstallOptions) (domain.EnhancementToolStatus, error) {
	def, err := m.getDefinition(toolID)
	if err != nil {
		return domain.EnhancementToolStatus{}, err
	}
	emit := func(phase string, pct *float64, received, total int64, reused bool, errMsg, sourceLabel string) {
		if opts.OnProgress != nil {
			opts.OnProgress(domain.EnhancementToolProgress{
				Phase:         phase,
				ToolID:        def.ID,
				Version:       def.Version,
				Percent:       pct,
				ReceivedBytes: received,
				TotalBytes:    total,
				SourceLabel:   sourceLabel,
				Reused:        reused,
				Error:         errMsg,
			})
		}
	}
	if ctx.Err() != nil {
		return domain.EnhancementToolStatus{}, &IntegrationError{Code: "cancelled", Message: "Tool installation was cancelled", Cause: ctx.Err()}
	}
	zero := 0.0
	emit("checking", &zero, 0, 0, false, "", "")

	if reused, ok := m.existingStatus(def); ok {
		hundred := 100.0
		emit("available", &hundred, 0, 0, true, "", "")
		return reused, nil
	}

	if strings.TrimSpace(opts.LocalArchivePath) == "" && len(def.LatestReleaseAPIURLs) > 0 {
		resolvedDef, resErr := m.resolveLatestDefinition(ctx, def)
		if resErr != nil && ctx.Err() != nil {
			emit("cancelled", nil, 0, 0, false, resErr.Error(), "")
			return domain.EnhancementToolStatus{}, &IntegrationError{Code: "cancelled", Message: "Tool installation was cancelled", Cause: ctx.Err()}
		}
		def = resolvedDef
	}

	layout, err := m.resolveToolLayout(def)
	if err != nil {
		return domain.EnhancementToolStatus{}, err
	}
	opID := randomOpID()
	tempRoot, err := ResolveInside(m.cfg.RootPath, ".tmp", def.DirectoryName+"-"+opID)
	if err != nil {
		return domain.EnhancementToolStatus{}, err
	}
	stagingRoot, err := ResolveInside(tempRoot, "payload")
	if err != nil {
		return domain.EnhancementToolStatus{}, err
	}
	defer func() { _ = m.cfg.FS.RemoveAll(tempRoot) }()

	if err := m.cfg.FS.MkdirAll(stagingRoot, 0o755); err != nil {
		return domain.EnhancementToolStatus{}, err
	}

	pkg, err := m.fetchAndVerifyPackage(ctx, def, opts.LocalArchivePath, emit)
	if err != nil {
		return domain.EnhancementToolStatus{}, err
	}

	emit("deploying", nil, 0, 0, false, "", pkg.sourceLabel)
	if err := extractZipSafe(pkg.zipReader, stagingRoot, m.cfg.FS); err != nil {
		if isVirusOrQuarantineError(err) {
			qErr := newDefenderQuarantineError(def.Name, layout.toolRoot, def.RequiredFiles, err)
			emit("failed", nil, 0, 0, false, qErr.Error(), pkg.sourceLabel)
			return domain.EnhancementToolStatus{}, qErr
		}
		emit("failed", nil, 0, 0, false, err.Error(), pkg.sourceLabel)
		return domain.EnhancementToolStatus{}, err
	}
	deployedExe, err := ResolveInside(stagingRoot, strings.Split(pkg.execEntry, "/")...)
	if err != nil {
		emit("failed", nil, 0, 0, false, err.Error(), pkg.sourceLabel)
		return domain.EnhancementToolStatus{}, err
	}
	if missingOnDisk := m.missingDeployedFiles(stagingRoot, pkg.requiredEntries, filepath.Dir(deployedExe), def.RequiredFiles); len(missingOnDisk) > 0 {
		qErr := newDefenderQuarantineError(def.Name, layout.toolRoot, missingOnDisk, nil)
		emit("failed", nil, 0, 0, false, qErr.Error(), pkg.sourceLabel)
		return domain.EnhancementToolStatus{}, qErr
	}
	if def.ID == domain.ToolMagpie {
		// Resolve deployedExe first: nested archives (e.g. Magpie-v0.12.1-x64/Magpie.exe)
		// expect portable config/config.json beside Magpie.exe rather than at archive root.
		if err := PrepareMagpiePortableConfig(filepath.Dir(deployedExe), m.cfg.MagpieConfigSource, m.cfg.LocalAppData, m.cfg.FS); err != nil {
			emit("failed", nil, 0, 0, false, err.Error(), pkg.sourceLabel)
			return domain.EnhancementToolStatus{}, err
		}
	}
	if def.ID == domain.ToolLocaleEmulator && m.cfg.PrepareLocaleRuntime != nil {
		if err := m.cfg.PrepareLocaleRuntime(ctx, filepath.Dir(deployedExe)); err != nil {
			emit("failed", nil, 0, 0, false, err.Error(), pkg.sourceLabel)
			return domain.EnhancementToolStatus{}, err
		}
	}

	if val := m.validateTool(def.ID, deployedExe); !val.OK {
		vErr := &IntegrationError{Code: "deployment-invalid", Message: val.Message, Missing: val.Missing}
		if def.ID == domain.ToolLunaTranslator && (val.Code == "tool-not-found" || val.Code == "missing-tool-dependency") {
			vErr = newDefenderQuarantineError(def.Name, layout.toolRoot, []string{def.Executable}, nil)
		}
		emit("failed", nil, 0, 0, false, vErr.Error(), pkg.sourceLabel)
		return domain.EnhancementToolStatus{}, vErr
	}

	if err := m.promoteStaging(layout.toolRoot, stagingRoot, layout.versionRoot, layout.currentFile, opID, def, pkg.execEntry); err != nil {
		emit("failed", nil, 0, 0, false, err.Error(), pkg.sourceLabel)
		return domain.EnhancementToolStatus{}, err
	}

	finalExe, err := ResolveInside(layout.versionRoot, strings.Split(pkg.execEntry, "/")...)
	if err != nil {
		emit("failed", nil, 0, 0, false, err.Error(), pkg.sourceLabel)
		return domain.EnhancementToolStatus{}, err
	}
	if missingFinal := m.missingDeployedFiles(layout.versionRoot, pkg.requiredEntries, filepath.Dir(finalExe), def.RequiredFiles); len(missingFinal) > 0 {
		qErr := newDefenderQuarantineError(def.Name, layout.toolRoot, missingFinal, nil)
		emit("failed", nil, 0, 0, false, qErr.Error(), pkg.sourceLabel)
		return domain.EnhancementToolStatus{}, qErr
	}
	hundred := 100.0
	emit("available", &hundred, 0, 0, false, "", pkg.sourceLabel)
	return domain.EnhancementToolStatus{
		ID:             def.ID,
		Name:           def.Name,
		Version:        def.Version,
		SourceURL:      def.SourceURL,
		License:        def.License,
		Executable:     def.Executable,
		Status:         "available",
		ExecutablePath: &finalExe,
		Reused:         false,
	}, nil
}

type verifiedArchivePackage struct {
	zipReader       *zip.Reader
	execEntry       string
	requiredEntries map[string]string
	sourceLabel     string
}

func (m *ToolManager) inspectVerifiedArchive(def ToolDefinition, archiveBytes []byte, verifyChecksum bool) (verifiedArchivePackage, error) {
	if verifyChecksum {
		sum := sha256.Sum256(archiveBytes)
		actualHash := hex.EncodeToString(sum[:])
		if !strings.EqualFold(actualHash, strings.TrimSpace(def.SHA256)) {
			return verifiedArchivePackage{}, &IntegrationError{
				Code:    "checksum-mismatch",
				Message: "官方下载包完整性校验失败（SHA-256 不匹配：" + actualHash + "），请重新下载或核对本地压缩包",
			}
		}
	}

	zr, err := zip.NewReader(bytes.NewReader(archiveBytes), int64(len(archiveBytes)))
	if err != nil {
		return verifiedArchivePackage{}, &IntegrationError{
			Code:    "archive-list-invalid",
			Message: "无法解析压缩包：" + err.Error(),
			Cause:   err,
		}
	}

	rawNames := make([]string, 0, len(zr.File))
	for _, f := range zr.File {
		rawNames = append(rawNames, f.Name)
	}
	entries, err := NormalizeArchiveEntries(rawNames)
	if err != nil {
		return verifiedArchivePackage{}, err
	}

	execEntry := findArchiveFile(entries, def.Executable)
	execDir := path.Dir(execEntry)
	requiredEntries := make(map[string]string, len(def.RequiredFiles))
	var missing []string
	for _, req := range def.RequiredFiles {
		matched := findArchiveFileRelative(entries, execDir, req)
		if matched == "" {
			missing = append(missing, req)
		} else {
			requiredEntries[req] = matched
		}
	}
	if execEntry == "" || len(missing) > 0 {
		if len(missing) == 0 && execEntry == "" {
			missing = []string{def.Executable}
		}
		return verifiedArchivePackage{}, &IntegrationError{
			Code:    "archive-missing-runtime",
			Message: "官方压缩包缺少运行文件：" + strings.Join(missing, ", "),
			Missing: missing,
		}
	}
	return verifiedArchivePackage{
		zipReader:       zr,
		execEntry:       execEntry,
		requiredEntries: requiredEntries,
	}, nil
}

func (m *ToolManager) missingDeployedFiles(rootDir string, requiredEntries map[string]string, exeDir string, required []string) []string {
	var missing []string
	for _, req := range required {
		var diskPath string
		var err error
		if entry, ok := requiredEntries[req]; ok && entry != "" {
			diskPath, err = ResolveInside(rootDir, strings.Split(entry, "/")...)
		} else {
			norm := strings.TrimPrefix(strings.ReplaceAll(req, `\`, "/"), "./")
			diskPath, err = ResolveInside(exeDir, strings.Split(norm, "/")...)
		}
		if err != nil || !m.cfg.FS.Exists(diskPath) {
			missing = append(missing, req)
		}
	}
	return missing
}

func isVirusOrQuarantineError(err error) bool {
	if err == nil {
		return false
	}
	var errno syscall.Errno
	if errors.As(err, &errno) && (errno == 225 || errno == 226) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "virus") || strings.Contains(msg, "potentially unwanted")
}

func newDefenderQuarantineError(toolName, toolRoot string, missing []string, cause error) *IntegrationError {
	missingHint := ""
	if len(missing) > 0 {
		missingHint = "（" + strings.Join(missing, "、") + "）"
	}
	return &IntegrationError{
		Code:    "runtime-quarantined-or-missing",
		Message: toolName + " 解压或部署后核心运行文件缺失" + missingHint + "，可能已被 Windows Defender 或杀毒软件误杀隔离。请将托管工具目录（" + toolRoot + "）加入 Windows Defender 排除项后重试一键安装，或使用本地压缩包。",
		Missing: missing,
		Cause:   cause,
	}
}
