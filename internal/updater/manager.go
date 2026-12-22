package updater

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	defaultCheckHeaderTimeout    = 10 * time.Second
	defaultDownloadHeaderTimeout = 12 * time.Second
	defaultDownloadStallTimeout  = 25 * time.Second
	defaultMinArchiveBytes       = 512 * 1024        // 512 KiB: rejects proxy HTML error pages
	defaultMaxArchiveBytes       = 300 * 1024 * 1024 // 300 MiB safety ceiling
	defaultMaxManifestBytes      = 512 * 1024        // 512 KiB max for latest.json / GitHub API response
)

// HTTPDoer abstracts *http.Client so updater reuses the app's proxy-aware client.
type HTTPDoer interface {
	Do(req *http.Request) (*http.Response, error)
}

// ProgressEvent reports real-time download/verification progress to the frontend.
type ProgressEvent struct {
	Stage           string `json:"stage"` // checking | downloading | verifying | extracting | ready | error | cancelled
	SourceLabel     string `json:"sourceLabel,omitempty"`
	Attempt         int    `json:"attempt,omitempty"`
	TotalSources    int    `json:"totalSources,omitempty"`
	DownloadedBytes int64  `json:"downloadedBytes,omitempty"`
	TotalBytes      int64  `json:"totalBytes,omitempty"`
	Percent         int    `json:"percent,omitempty"`
	Message         string `json:"message,omitempty"`
}

// ReleaseInfo describes the latest discovered release and whether an upgrade is available.
type ReleaseInfo struct {
	CurrentVersion  string `json:"currentVersion"`
	LatestVersion   string `json:"latestVersion"`
	TagName         string `json:"tagName"`
	Name            string `json:"name"`
	PublishedAt     string `json:"publishedAt,omitempty"`
	Notes           string `json:"notes,omitempty"`
	ReleaseURL      string `json:"releaseUrl"`
	AssetName       string `json:"assetName"`
	DownloadURL     string `json:"downloadUrl"`
	SHA256          string `json:"sha256,omitempty"`
	Size            int64  `json:"size,omitempty"`
	UpdateAvailable bool   `json:"updateAvailable"`
	CheckedSource   string `json:"checkedSource,omitempty"`
	CheckedAt       string `json:"checkedAt"`
	CanAutoReplace  bool   `json:"canAutoReplace"`
	ExecutableDir   string `json:"executableDir,omitempty"`
}

// DownloadResult describes a verified, staged update ready to apply.
type DownloadResult struct {
	Version          string `json:"version"`
	TagName          string `json:"tagName"`
	ArchivePath      string `json:"archivePath"`
	StagedExePath    string `json:"stagedExePath"`
	DownloadDir      string `json:"downloadDir"`
	SHA256           string `json:"sha256"`
	StagedExeSHA256  string `json:"stagedExeSha256,omitempty"`
	SourceLabel      string `json:"sourceLabel"`
	CanAutoReplace   bool   `json:"canAutoReplace"`
	ManualOnlyReason string `json:"manualOnlyReason,omitempty"`
}

// ApplyResult reports the outcome of ApplyAndRestart.
type ApplyResult struct {
	Applied        bool   `json:"applied"`
	Restarting     bool   `json:"restarting"`
	ManualRequired bool   `json:"manualRequired,omitempty"`
	DownloadDir    string `json:"downloadDir,omitempty"`
	Message        string `json:"message"`
}

// StaticManifest is the compact latest.json schema attached to GitHub Releases so
// domestic checks bypass api.github.com's 60 req/hr unauthenticated IP rate limit.
type StaticManifest struct {
	Version     string `json:"version"`
	TagName     string `json:"tagName"`
	Name        string `json:"name"`
	PublishedAt string `json:"publishedAt"`
	Notes       string `json:"notes"`
	ReleaseURL  string `json:"releaseUrl"`
	AssetName   string `json:"assetName"`
	DownloadURL string `json:"downloadUrl"`
	SHA256      string `json:"sha256"`
	Size        int64  `json:"size"`
}

type githubReleasePayload struct {
	TagName     string               `json:"tag_name"`
	Name        string               `json:"name"`
	Body        string               `json:"body"`
	HTMLURL     string               `json:"html_url"`
	PublishedAt string               `json:"published_at"`
	Draft       bool                 `json:"draft"`
	Prerelease  bool                 `json:"prerelease"`
	Assets      []githubReleaseAsset `json:"assets"`
}

type githubReleaseAsset struct {
	Name               string `json:"name"`
	Size               int64  `json:"size"`
	Digest             string `json:"digest"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

// Config configures the in-app updater Manager.
type Config struct {
	CurrentVersion        string
	RepoOwner             string
	RepoName              string
	UpdatesDir            string
	HTTPClient            HTTPDoer
	OnProgress            func(ProgressEvent)
	ExecutablePathFn      func() (string, error)
	LaunchProcessFn       func(exePath string, args []string) error
	RequestQuitFn         func()
	HasActiveSessionsFn   func() bool
	CheckHeaderTimeout    time.Duration
	DownloadHeaderTimeout time.Duration
	DownloadStallTimeout  time.Duration
	MinArchiveBytes       int64
	MaxArchiveBytes       int64
	// AllowNonGitHubURLsForTest disables strict github.com host check for httptest servers only.
	AllowNonGitHubURLsForTest bool
	// ManifestURLsOverride and APIURLsOverride let unit tests inject deterministic endpoints.
	ManifestURLsOverride []SourceCandidate
	APIURLsOverride      []SourceCandidate
	DownloadURLsOverride func(rawURL, customMirror string) []SourceCandidate
}

// Manager coordinates version checks, multi-mirror downloads, verification, and atomic restarts.
type Manager struct {
	cfg Config

	mu             sync.Mutex
	downloadCancel context.CancelFunc
	pending        *DownloadResult
}

// NewManager creates an updater Manager with sensible defaults.
func NewManager(cfg Config) *Manager {
	if strings.TrimSpace(cfg.RepoOwner) == "" {
		cfg.RepoOwner = DefaultRepoOwner
	}
	if strings.TrimSpace(cfg.RepoName) == "" {
		cfg.RepoName = DefaultRepoName
	}
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{Timeout: 0}
	}
	if cfg.ExecutablePathFn == nil {
		cfg.ExecutablePathFn = os.Executable
	}
	if cfg.LaunchProcessFn == nil {
		cfg.LaunchProcessFn = func(exePath string, args []string) error {
			cmd := exec.Command(exePath, args...)
			cmd.Dir = filepath.Dir(exePath)
			return cmd.Start()
		}
	}
	if cfg.CheckHeaderTimeout <= 0 {
		cfg.CheckHeaderTimeout = defaultCheckHeaderTimeout
	}
	if cfg.DownloadHeaderTimeout <= 0 {
		cfg.DownloadHeaderTimeout = defaultDownloadHeaderTimeout
	}
	if cfg.DownloadStallTimeout <= 0 {
		cfg.DownloadStallTimeout = defaultDownloadStallTimeout
	}
	if cfg.MinArchiveBytes <= 0 {
		cfg.MinArchiveBytes = defaultMinArchiveBytes
	}
	if cfg.MaxArchiveBytes <= 0 {
		cfg.MaxArchiveBytes = defaultMaxArchiveBytes
	}
	return &Manager{cfg: cfg}
}

// CurrentVersion returns the normalized running app version.
func (m *Manager) CurrentVersion() string {
	return NormalizeVersion(m.cfg.CurrentVersion)
}

// PendingDownload returns the last verified staged update, if still present on disk.
func (m *Manager) PendingDownload() *DownloadResult {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.pending == nil {
		return nil
	}
	if _, err := os.Stat(m.pending.StagedExePath); err != nil {
		m.pending = nil
		return nil
	}
	copyVal := *m.pending
	return &copyVal
}

// CancelDownload aborts an active update download if one is running.
func (m *Manager) CancelDownload() bool {
	m.mu.Lock()
	cancel := m.downloadCancel
	m.mu.Unlock()
	if cancel == nil {
		return false
	}
	cancel()
	return true
}

func (m *Manager) emit(ev ProgressEvent) {
	if m.cfg.OnProgress != nil {
		m.cfg.OnProgress(ev)
	}
}

// CheckForUpdates checks for the latest release using a dual-channel strategy:
//  1. Static latest.json via domestic mirrors + GitHub direct (zero API rate limit).
//  2. GitHub Releases API fallback when latest.json is absent.
func (m *Manager) CheckForUpdates(ctx context.Context, customMirror string) (ReleaseInfo, error) {
	m.emit(ProgressEvent{Stage: "checking", Message: "正在检查新版本…"})

	manifestURL := fmt.Sprintf("https://github.com/%s/%s/releases/latest/download/latest.json", m.cfg.RepoOwner, m.cfg.RepoName)
	manifestSources := m.cfg.ManifestURLsOverride
	if len(manifestSources) == 0 {
		manifestSources = BuildMirrorCandidates(manifestURL, customMirror, false)
	}

	var failures []string
	for _, src := range manifestSources {
		body, err := m.fetchSmallJSON(ctx, src.URL, m.cfg.CheckHeaderTimeout)
		if err != nil {
			failures = append(failures, fmt.Sprintf("%s: %v", src.Label, err))
			continue
		}
		info, parseErr := m.parseStaticManifest(body, src.Label)
		if parseErr != nil {
			failures = append(failures, fmt.Sprintf("%s: %v", src.Label, parseErr))
			continue
		}
		return m.finalizeReleaseInfo(info), nil
	}

	// Channel 2: Fallback to GitHub Releases API (direct first, then domestic mirrors).
	apiURL := fmt.Sprintf("https://api.github.com/repos/%s/%s/releases/latest", m.cfg.RepoOwner, m.cfg.RepoName)
	apiSources := m.cfg.APIURLsOverride
	if len(apiSources) == 0 {
		apiSources = BuildMirrorCandidates(apiURL, customMirror, true)
	}
	for _, src := range apiSources {
		body, err := m.fetchSmallJSON(ctx, src.URL, m.cfg.CheckHeaderTimeout)
		if err != nil {
			failures = append(failures, fmt.Sprintf("API %s: %v", src.Label, err))
			continue
		}
		info, parseErr := m.parseGitHubAPIRelease(body, src.Label)
		if parseErr != nil {
			failures = append(failures, fmt.Sprintf("API %s: %v", src.Label, parseErr))
			continue
		}
		return m.finalizeReleaseInfo(info), nil
	}

	if ctx.Err() != nil {
		return ReleaseInfo{}, fmt.Errorf("检查更新已取消")
	}
	detail := ""
	if len(failures) > 0 {
		detail = failures[len(failures)-1]
	}
	return ReleaseInfo{}, fmt.Errorf("暂时无法连接更新源，请检查网络或稍后重试（%s）", detail)
}

func (m *Manager) finalizeReleaseInfo(info ReleaseInfo) ReleaseInfo {
	cur := m.CurrentVersion()
	info.CurrentVersion = cur
	info.LatestVersion = NormalizeVersion(info.LatestVersion)
	if info.LatestVersion == "" {
		info.LatestVersion = NormalizeVersion(info.TagName)
	}
	if info.TagName == "" && info.LatestVersion != "" {
		info.TagName = "v" + info.LatestVersion
	}
	if info.ReleaseURL == "" {
		info.ReleaseURL = fmt.Sprintf("https://github.com/%s/%s/releases/tag/%s", m.cfg.RepoOwner, m.cfg.RepoName, info.TagName)
	}
	info.SHA256 = normalizeSHA256(info.SHA256)
	info.UpdateAvailable = IsValidVersion(info.LatestVersion) && CompareVersions(cur, info.LatestVersion) < 0
	info.CheckedAt = time.Now().UTC().Format(time.RFC3339)

	if exePath, err := m.cfg.ExecutablePathFn(); err == nil && strings.TrimSpace(exePath) != "" {
		exeDir := filepath.Dir(filepath.Clean(exePath))
		info.ExecutableDir = exeDir
		info.CanAutoReplace = canWriteDir(exeDir)
	}
	return info
}

func (m *Manager) parseStaticManifest(body []byte, sourceLabel string) (ReleaseInfo, error) {
	var manifest StaticManifest
	if err := json.Unmarshal(body, &manifest); err != nil {
		return ReleaseInfo{}, fmt.Errorf("清单 JSON 解析失败: %w", err)
	}
	ver := NormalizeVersion(manifest.Version)
	if ver == "" {
		ver = NormalizeVersion(manifest.TagName)
	}
	if !IsValidVersion(ver) {
		return ReleaseInfo{}, fmt.Errorf("清单版本号无效")
	}
	if strings.TrimSpace(manifest.DownloadURL) == "" || strings.TrimSpace(manifest.AssetName) == "" {
		return ReleaseInfo{}, fmt.Errorf("清单缺少下载地址")
	}
	if !m.cfg.AllowNonGitHubURLsForTest {
		if err := ValidateOfficialAssetURL(manifest.DownloadURL, m.cfg.RepoOwner, m.cfg.RepoName); err != nil {
			return ReleaseInfo{}, err
		}
	}
	lowerAsset := strings.ToLower(strings.TrimSpace(manifest.AssetName))
	if !strings.HasSuffix(lowerAsset, ".zip") && !strings.HasSuffix(lowerAsset, ".exe") {
		return ReleaseInfo{}, fmt.Errorf("不支持的更新包类型: %s", manifest.AssetName)
	}
	return ReleaseInfo{
		LatestVersion: ver,
		TagName:       strings.TrimSpace(manifest.TagName),
		Name:          strings.TrimSpace(manifest.Name),
		PublishedAt:   strings.TrimSpace(manifest.PublishedAt),
		Notes:         strings.TrimSpace(manifest.Notes),
		ReleaseURL:    strings.TrimSpace(manifest.ReleaseURL),
		AssetName:     strings.TrimSpace(manifest.AssetName),
		DownloadURL:   strings.TrimSpace(manifest.DownloadURL),
		SHA256:        normalizeSHA256(manifest.SHA256),
		Size:          manifest.Size,
		CheckedSource: sourceLabel,
	}, nil
}

func (m *Manager) parseGitHubAPIRelease(body []byte, sourceLabel string) (ReleaseInfo, error) {
	var rel githubReleasePayload
	if err := json.Unmarshal(body, &rel); err != nil {
		return ReleaseInfo{}, fmt.Errorf("GitHub API 响应解析失败: %w", err)
	}
	if rel.Draft {
		return ReleaseInfo{}, fmt.Errorf("最新版本为草稿状态")
	}
	ver := NormalizeVersion(rel.TagName)
	if !IsValidVersion(ver) {
		return ReleaseInfo{}, fmt.Errorf("版本号无效: %s", rel.TagName)
	}
	asset, ok := pickWindowsAsset(rel.Assets)
	if !ok {
		return ReleaseInfo{}, fmt.Errorf("未找到 Windows 更新包附件")
	}
	if !m.cfg.AllowNonGitHubURLsForTest {
		if err := ValidateOfficialAssetURL(asset.BrowserDownloadURL, m.cfg.RepoOwner, m.cfg.RepoName); err != nil {
			return ReleaseInfo{}, err
		}
	}
	return ReleaseInfo{
		LatestVersion: ver,
		TagName:       strings.TrimSpace(rel.TagName),
		Name:          strings.TrimSpace(rel.Name),
		PublishedAt:   strings.TrimSpace(rel.PublishedAt),
		Notes:         strings.TrimSpace(rel.Body),
		ReleaseURL:    strings.TrimSpace(rel.HTMLURL),
		AssetName:     strings.TrimSpace(asset.Name),
		DownloadURL:   strings.TrimSpace(asset.BrowserDownloadURL),
		SHA256:        normalizeSHA256(asset.Digest),
		Size:          asset.Size,
		CheckedSource: sourceLabel,
	}, nil
}

func pickWindowsAsset(assets []githubReleaseAsset) (githubReleaseAsset, bool) {
	var zipWin, zipAny, exeAny *githubReleaseAsset
	for i := range assets {
		a := &assets[i]
		name := strings.ToLower(strings.TrimSpace(a.Name))
		if name == "" || strings.TrimSpace(a.BrowserDownloadURL) == "" {
			continue
		}
		if strings.HasSuffix(name, ".zip") {
			if strings.Contains(name, "win") || strings.Contains(name, "x64") || strings.Contains(name, "amd64") {
				if zipWin == nil {
					zipWin = a
				}
			} else if zipAny == nil {
				zipAny = a
			}
		} else if strings.HasSuffix(name, ".exe") && exeAny == nil {
			exeAny = a
		}
	}
	switch {
	case zipWin != nil:
		return *zipWin, true
	case zipAny != nil:
		return *zipAny, true
	case exeAny != nil:
		return *exeAny, true
	default:
		return githubReleaseAsset{}, false
	}
}

func (m *Manager) fetchSmallJSON(ctx context.Context, rawURL string, timeout time.Duration) ([]byte, error) {
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json, application/json")
	resp, err := m.cfg.HTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, defaultMaxManifestBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > defaultMaxManifestBytes {
		return nil, fmt.Errorf("响应体过大")
	}
	return data, nil
}

// DownloadUpdate downloads the release archive across domestic mirrors + GitHub direct,
// verifies SHA-256 and PE integrity, and stages the new executable under UpdatesDir.
func (m *Manager) DownloadUpdate(ctx context.Context, info ReleaseInfo, customMirror string) (DownloadResult, error) {
	if strings.TrimSpace(info.DownloadURL) == "" {
		return DownloadResult{}, fmt.Errorf("缺少更新包下载地址")
	}
	if !m.cfg.AllowNonGitHubURLsForTest {
		if err := ValidateOfficialAssetURL(info.DownloadURL, m.cfg.RepoOwner, m.cfg.RepoName); err != nil {
			return DownloadResult{}, err
		}
	}
	if strings.TrimSpace(m.cfg.UpdatesDir) == "" {
		return DownloadResult{}, fmt.Errorf("未配置更新缓存目录")
	}

	dlCtx, cancel := context.WithCancel(ctx)
	m.mu.Lock()
	if m.downloadCancel != nil {
		m.downloadCancel()
	}
	m.downloadCancel = cancel
	m.mu.Unlock()
	defer func() {
		cancel()
		m.mu.Lock()
		m.downloadCancel = nil
		m.mu.Unlock()
	}()

	verLabel := sanitizePathSegment(NormalizeVersion(info.LatestVersion))
	if verLabel == "" {
		verLabel = sanitizePathSegment(info.TagName)
	}
	if verLabel == "" {
		verLabel = "latest"
	}
	stageDir := filepath.Join(m.cfg.UpdatesDir, verLabel)
	if err := os.MkdirAll(stageDir, 0o755); err != nil {
		return DownloadResult{}, fmt.Errorf("无法创建更新目录: %w", err)
	}

	assetName := filepath.Base(strings.TrimSpace(info.AssetName))
	if assetName == "" || assetName == "." || assetName == string(filepath.Separator) {
		assetName = "Gal-Launcher-update.zip"
	}
	archivePath := filepath.Join(stageDir, assetName)
	expectedHash := normalizeSHA256(info.SHA256)

	var sources []SourceCandidate
	if m.cfg.DownloadURLsOverride != nil {
		sources = m.cfg.DownloadURLsOverride(info.DownloadURL, customMirror)
	} else {
		sources = BuildMirrorCandidates(info.DownloadURL, customMirror, false)
	}
	if len(sources) == 0 {
		return DownloadResult{}, fmt.Errorf("没有可用的更新下载线路")
	}

	var failures []string
	var succeededSource string
	var actualArchiveHash string

	for idx, src := range sources {
		if dlCtx.Err() != nil {
			m.emit(ProgressEvent{Stage: "cancelled", Message: "已取消下载"})
			return DownloadResult{}, fmt.Errorf("更新下载已取消")
		}
		m.emit(ProgressEvent{
			Stage:        "downloading",
			SourceLabel:  src.Label,
			Attempt:      idx + 1,
			TotalSources: len(sources),
			TotalBytes:   info.Size,
			Message:      fmt.Sprintf("正在连接 %s（%d/%d）…", src.Label, idx+1, len(sources)),
		})

		tmpPart := archivePath + ".part"
		_ = os.Remove(tmpPart)
		hashHex, dlErr := m.downloadToFile(dlCtx, src, idx+1, len(sources), info.Size, tmpPart)
		if dlErr != nil {
			_ = os.Remove(tmpPart)
			if errors.Is(dlCtx.Err(), context.Canceled) {
				m.emit(ProgressEvent{Stage: "cancelled", Message: "已取消下载"})
				return DownloadResult{}, fmt.Errorf("更新下载已取消")
			}
			failures = append(failures, fmt.Sprintf("%s: %v", src.Label, dlErr))
			continue
		}

		m.emit(ProgressEvent{
			Stage:        "verifying",
			SourceLabel:  src.Label,
			Attempt:      idx + 1,
			TotalSources: len(sources),
			Percent:      100,
			Message:      "正在校验更新包完整性（SHA-256）…",
		})
		if expectedHash != "" && !strings.EqualFold(hashHex, expectedHash) {
			_ = os.Remove(tmpPart)
			failures = append(failures, fmt.Sprintf("%s: SHA-256 校验不一致，已自动切换下一条线路", src.Label))
			continue
		}

		_ = os.Remove(archivePath)
		if err := os.Rename(tmpPart, archivePath); err != nil {
			_ = os.Remove(tmpPart)
			return DownloadResult{}, fmt.Errorf("保存更新包失败: %w", err)
		}
		succeededSource = src.Label
		actualArchiveHash = hashHex
		break
	}

	if succeededSource == "" {
		msg := "所有下载线路均失败，请稍后重试或前往发布页手动下载"
		if len(failures) > 0 {
			msg = fmt.Sprintf("%s（最近失败：%s）", msg, failures[len(failures)-1])
		}
		m.emit(ProgressEvent{Stage: "error", Message: msg})
		return DownloadResult{}, errors.New(msg)
	}

	m.emit(ProgressEvent{
		Stage:       "extracting",
		SourceLabel: succeededSource,
		Percent:     100,
		Message:     "正在解压并校验新版本程序…",
	})

	stagedExePath := filepath.Join(stageDir, "Gal-Launcher.exe")
	stagedExeHash, err := m.extractAndVerifyExecutable(archivePath, stagedExePath)
	if err != nil {
		m.emit(ProgressEvent{Stage: "error", Message: err.Error()})
		return DownloadResult{}, err
	}

	canReplace := false
	manualReason := ""
	if exePath, exeErr := m.cfg.ExecutablePathFn(); exeErr == nil && strings.TrimSpace(exePath) != "" {
		exeDir := filepath.Dir(filepath.Clean(exePath))
		if canWriteDir(exeDir) {
			canReplace = true
		} else {
			manualReason = "当前程序目录没有写入权限（例如 Program Files），请打开更新目录手动覆盖原程序。"
		}
	} else {
		manualReason = "无法定位当前程序路径，请打开更新目录手动覆盖原程序。"
	}

	res := DownloadResult{
		Version:          NormalizeVersion(info.LatestVersion),
		TagName:          info.TagName,
		ArchivePath:      archivePath,
		StagedExePath:    stagedExePath,
		DownloadDir:      stageDir,
		SHA256:           actualArchiveHash,
		StagedExeSHA256:  stagedExeHash,
		SourceLabel:      succeededSource,
		CanAutoReplace:   canReplace,
		ManualOnlyReason: manualReason,
	}

	m.mu.Lock()
	m.pending = &res
	m.mu.Unlock()

	m.emit(ProgressEvent{
		Stage:       "ready",
		SourceLabel: succeededSource,
		Percent:     100,
		Message:     "更新包已下载并校验通过",
	})
	return res, nil
}

func (m *Manager) downloadToFile(
	ctx context.Context,
	src SourceCandidate,
	attempt, totalSources int,
	hintSize int64,
	destPath string,
) (string, error) {
	attemptCtx, cancelAttempt := context.WithCancel(ctx)
	defer cancelAttempt()

	var headerSettled atomic.Bool
	headerTimer := time.AfterFunc(m.cfg.DownloadHeaderTimeout, func() {
		if headerSettled.CompareAndSwap(false, true) {
			cancelAttempt()
		}
	})

	req, err := http.NewRequestWithContext(attemptCtx, http.MethodGet, src.URL, nil)
	if err != nil {
		headerTimer.Stop()
		return "", err
	}
	resp, err := m.cfg.HTTPClient.Do(req)
	wonHeader := headerSettled.CompareAndSwap(false, true)
	headerTimer.Stop()
	if err != nil {
		if !wonHeader {
			return "", fmt.Errorf("连接超时（>%s）", m.cfg.DownloadHeaderTimeout)
		}
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.Contains(ct, "text/html") {
		return "", fmt.Errorf("镜像返回了网页而非更新包")
	}

	totalBytes := resp.ContentLength
	if totalBytes <= 0 {
		totalBytes = hintSize
	}

	outFile, err := os.Create(destPath)
	if err != nil {
		return "", err
	}
	defer func() {
		_ = outFile.Close()
	}()

	hasher := sha256.New()
	buf := make([]byte, 32*1024)
	var downloaded int64
	lastEmit := time.Time{}

	stallTimer := time.AfterFunc(m.cfg.DownloadStallTimeout, cancelAttempt)
	defer stallTimer.Stop()

	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			stallTimer.Reset(m.cfg.DownloadStallTimeout)
			downloaded += int64(n)
			if downloaded > m.cfg.MaxArchiveBytes {
				return "", fmt.Errorf("文件体积超出安全上限")
			}
			if _, wErr := outFile.Write(buf[:n]); wErr != nil {
				return "", wErr
			}
			_, _ = hasher.Write(buf[:n])

			now := time.Now()
			if now.Sub(lastEmit) >= 120*time.Millisecond {
				lastEmit = now
				pct := 0
				if totalBytes > 0 {
					pct = int((downloaded * 100) / totalBytes)
					if pct > 99 {
						pct = 99
					}
				}
				m.emit(ProgressEvent{
					Stage:           "downloading",
					SourceLabel:     src.Label,
					Attempt:         attempt,
					TotalSources:    totalSources,
					DownloadedBytes: downloaded,
					TotalBytes:      totalBytes,
					Percent:         pct,
					Message:         fmt.Sprintf("正在从 %s 下载…", src.Label),
				})
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return "", readErr
		}
	}

	if err := outFile.Sync(); err != nil {
		return "", err
	}
	if err := outFile.Close(); err != nil {
		return "", err
	}

	if downloaded < m.cfg.MinArchiveBytes {
		return "", fmt.Errorf("下载文件体积异常偏小（%d 字节）", downloaded)
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}

func (m *Manager) extractAndVerifyExecutable(archivePath, destExePath string) (string, error) {
	lower := strings.ToLower(archivePath)
	if strings.HasSuffix(lower, ".exe") {
		if err := verifyPEHeader(archivePath); err != nil {
			return "", err
		}
		if filepath.Clean(archivePath) != filepath.Clean(destExePath) {
			if err := copyFileAtomic(archivePath, destExePath); err != nil {
				return "", fmt.Errorf("准备新版本程序失败: %w", err)
			}
		}
		return fileSHA256(destExePath)
	}

	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return "", fmt.Errorf("更新压缩包损坏或格式无效: %w", err)
	}
	defer zr.Close()

	var chosen *zip.File
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		clean := filepath.ToSlash(filepath.Clean(f.Name))
		if strings.HasPrefix(clean, "../") || strings.HasPrefix(clean, "/") || strings.Contains(clean, ":") {
			return "", fmt.Errorf("更新包包含不安全路径: %s", f.Name)
		}
		lowerName := strings.ToLower(filepath.Base(clean))
		if !strings.HasSuffix(lowerName, ".exe") {
			continue
		}
		if chosen == nil || strings.HasPrefix(lowerName, "gal-launcher") {
			chosen = f
			if strings.HasPrefix(lowerName, "gal-launcher") && !strings.Contains(clean, "/") {
				break
			}
		}
	}
	if chosen == nil {
		return "", fmt.Errorf("更新压缩包内未找到可执行程序 (.exe)")
	}

	rc, err := chosen.Open()
	if err != nil {
		return "", fmt.Errorf("读取更新包内容失败: %w", err)
	}
	defer rc.Close()

	tmpExe := destExePath + ".extracting"
	_ = os.Remove(tmpExe)
	out, err := os.Create(tmpExe)
	if err != nil {
		return "", fmt.Errorf("写入新版本程序失败: %w", err)
	}

	hasher := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(out, hasher), io.LimitReader(rc, m.cfg.MaxArchiveBytes+1))
	syncErr := out.Sync()
	closeErr := out.Close()
	if copyErr != nil {
		_ = os.Remove(tmpExe)
		return "", fmt.Errorf("解压更新程序失败: %w", copyErr)
	}
	if syncErr != nil || closeErr != nil {
		_ = os.Remove(tmpExe)
		return "", fmt.Errorf("保存解压程序失败")
	}
	if written > m.cfg.MaxArchiveBytes {
		_ = os.Remove(tmpExe)
		return "", fmt.Errorf("解压程序体积超出安全上限")
	}
	if err := verifyPEHeader(tmpExe); err != nil {
		_ = os.Remove(tmpExe)
		return "", err
	}

	_ = os.Remove(destExePath)
	if err := os.Rename(tmpExe, destExePath); err != nil {
		_ = os.Remove(tmpExe)
		return "", fmt.Errorf("暂存新版本程序失败: %w", err)
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}

// ApplyAndRestart swaps the running executable with the verified staged executable
// using pure Go os.Rename (with automatic rollback on failure) and relaunches cleanly.
func (m *Manager) ApplyAndRestart(stagedExePath string) (ApplyResult, error) {
	if m.cfg.HasActiveSessionsFn != nil && m.cfg.HasActiveSessionsFn() {
		return ApplyResult{}, fmt.Errorf("当前有游戏正在运行，请先退出游戏后再重启更新，避免中断游玩时长统计")
	}

	trimmedStaged := strings.TrimSpace(stagedExePath)
	if trimmedStaged == "" {
		if p := m.PendingDownload(); p != nil {
			trimmedStaged = p.StagedExePath
		}
	}
	if trimmedStaged == "" {
		return ApplyResult{}, fmt.Errorf("尚未下载就绪的更新文件，请先下载更新")
	}

	absStaged, err := filepath.Abs(trimmedStaged)
	if err != nil {
		return ApplyResult{}, fmt.Errorf("更新文件路径无效: %w", err)
	}
	if strings.TrimSpace(m.cfg.UpdatesDir) != "" {
		absUpdates, uErr := filepath.Abs(m.cfg.UpdatesDir)
		if uErr == nil {
			rel, relErr := filepath.Rel(absUpdates, absStaged)
			if relErr != nil || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
				return ApplyResult{}, fmt.Errorf("拒绝应用缓存目录外的更新文件")
			}
		}
	}

	if err := verifyPEHeader(absStaged); err != nil {
		return ApplyResult{}, err
	}
	m.mu.Lock()
	pending := m.pending
	m.mu.Unlock()
	if pending != nil && filepath.Clean(pending.StagedExePath) == filepath.Clean(absStaged) && pending.StagedExeSHA256 != "" {
		actualHash, hashErr := fileSHA256(absStaged)
		if hashErr != nil || !strings.EqualFold(actualHash, pending.StagedExeSHA256) {
			return ApplyResult{}, fmt.Errorf("暂存更新文件校验失效，请重新下载更新")
		}
	}

	exePath, err := m.cfg.ExecutablePathFn()
	if err != nil || strings.TrimSpace(exePath) == "" {
		return ApplyResult{
			ManualRequired: true,
			DownloadDir:    filepath.Dir(absStaged),
			Message:        "无法定位当前程序路径，请打开更新目录手动替换原程序。",
		}, nil
	}
	exePath = filepath.Clean(exePath)
	exeDir := filepath.Dir(exePath)

	if !canWriteDir(exeDir) {
		return ApplyResult{
			ManualRequired: true,
			DownloadDir:    filepath.Dir(absStaged),
			Message:        "当前程序所在目录没有写入权限，已为你保留下载好的新版程序，请手动关闭并覆盖原程序。",
		}, nil
	}

	newPath := exePath + ".new"
	oldPath := exePath + ".old"
	_ = os.Remove(newPath)
	if err := copyFileAtomic(absStaged, newPath); err != nil {
		return ApplyResult{}, fmt.Errorf("复制新版本到程序目录失败: %w", err)
	}
	_ = os.Remove(oldPath)

	if err := os.Rename(exePath, oldPath); err != nil {
		_ = os.Remove(newPath)
		return ApplyResult{}, fmt.Errorf("无法替换当前程序文件（可能被安全软件拦截或目录受保护）: %w", err)
	}
	if err := os.Rename(newPath, exePath); err != nil {
		// Roll back immediately so the original executable stays intact.
		rbErr := os.Rename(oldPath, exePath)
		_ = os.Remove(newPath)
		if rbErr != nil {
			return ApplyResult{}, fmt.Errorf("写入新版本程序失败（%w），且自动恢复原程序失败（%v）。原程序仍保留在 %s，请手动将其重命名回 %s", err, rbErr, oldPath, exePath)
		}
		return ApplyResult{}, fmt.Errorf("写入新版本程序失败，已自动恢复原程序: %w", err)
	}

	waitArg := fmt.Sprintf("--wait-pid=%d", os.Getpid())
	if err := m.cfg.LaunchProcessFn(exePath, []string{waitArg}); err != nil {
		// Roll back executable swap if relaunch fails.
		moveErr := os.Rename(exePath, newPath)
		rbErr := os.Rename(oldPath, exePath)
		if rbErr != nil {
			if moveErr != nil {
				return ApplyResult{}, fmt.Errorf("启动新版本程序失败（%w），且移出新版失败（%v）、恢复原程序失败（%v）。原程序备份位于 %s，请手动将其重命名回 %s", err, moveErr, rbErr, oldPath, exePath)
			}
			_ = os.Remove(newPath)
			return ApplyResult{}, fmt.Errorf("启动新版本程序失败（%w），且自动恢复原程序失败（%v）。原程序备份位于 %s，请手动将其重命名回 %s", err, rbErr, oldPath, exePath)
		}
		_ = os.Remove(newPath)
		return ApplyResult{}, fmt.Errorf("启动新版本程序失败，已恢复原程序: %w", err)
	}

	if m.cfg.RequestQuitFn != nil {
		quitFn := m.cfg.RequestQuitFn
		go func() {
			time.Sleep(150 * time.Millisecond)
			quitFn()
		}()
	}

	return ApplyResult{
		Applied:    true,
		Restarting: true,
		Message:    "更新已完成，正在重新启动 Gal Launcher…",
	}, nil
}

func verifyPEHeader(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("无法读取更新程序文件: %w", err)
	}
	defer f.Close()
	var magic [2]byte
	if _, err := io.ReadFull(f, magic[:]); err != nil {
		return fmt.Errorf("更新程序文件不完整")
	}
	if magic[0] != 'M' || magic[1] != 'Z' {
		return fmt.Errorf("更新文件不是有效的 Windows 可执行程序")
	}
	return nil
}

func copyFileAtomic(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(dst)
		return err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		_ = os.Remove(dst)
		return err
	}
	return out.Close()
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func canWriteDir(dir string) bool {
	f, err := os.CreateTemp(dir, ".gal-update-probe-*")
	if err != nil {
		return false
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return true
}

func normalizeSHA256(raw string) string {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	trimmed = strings.TrimPrefix(trimmed, "sha256:")
	return strings.TrimSpace(trimmed)
}

func sanitizePathSegment(raw string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(raw) {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	return b.String()
}
