package integration

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"gal-launcher-v2/internal/netclient"
)

type toolLayout struct {
	toolRoot    string
	versionRoot string
	currentFile string
}

type downloadSource struct {
	URL   string
	Label string
}

type progressEmitFn func(phase string, pct *float64, received, total int64, reused bool, errMsg, sourceLabel string)

func validSubdirComponent(s string) bool {
	return s != "" && s != "." && s != ".."
}

func (m *ToolManager) resolveToolLayout(def ToolDefinition) (toolLayout, error) {
	if !validSubdirComponent(def.DirectoryName) || !validSubdirComponent(def.Version) {
		return toolLayout{}, &IntegrationError{
			Code:    "unsafe-path",
			Message: "Tool directory or version cannot be empty or current-directory segment",
		}
	}
	toolRoot, err := ResolveInside(m.cfg.RootPath, def.DirectoryName)
	if err != nil {
		return toolLayout{}, err
	}
	versionRoot, err := ResolveInside(toolRoot, def.Version)
	if err != nil {
		return toolLayout{}, err
	}
	currentFile, err := ResolveInside(toolRoot, "current.json")
	if err != nil {
		return toolLayout{}, err
	}
	return toolLayout{toolRoot: toolRoot, versionRoot: versionRoot, currentFile: currentFile}, nil
}

func (m *ToolManager) fetchAndVerifyPackage(
	ctx context.Context,
	def ToolDefinition,
	localArchivePath string,
	emit progressEmitFn,
) (verifiedArchivePackage, error) {
	if trimmed := strings.TrimSpace(localArchivePath); trimmed != "" {
		emit("using-local-archive", nil, 0, 0, false, "", "本地压缩包")
		raw, err := m.cfg.FS.ReadFile(trimmed)
		if err != nil {
			iErr := &IntegrationError{Code: "local-archive-not-found", Message: "选择的官方压缩包不存在", Cause: err}
			emit("failed", nil, 0, 0, false, iErr.Error(), "本地压缩包")
			return verifiedArchivePackage{}, iErr
		}
		emit("verifying", nil, 0, 0, false, "", "本地压缩包")
		if err := ctx.Err(); err != nil {
			emit("cancelled", nil, 0, 0, false, err.Error(), "本地压缩包")
			return verifiedArchivePackage{}, &IntegrationError{Code: "cancelled", Message: "Tool installation was cancelled", Cause: err}
		}
		// LE and Magpie strictly verify pinned SHA-256 even for local archives;
		// LunaTranslator updates frequently so user-supplied local zips are verified structurally.
		verifyChecksum := !def.AllowAnyInstalledVersion && strings.TrimSpace(def.SHA256) != ""
		pkg, vErr := m.inspectVerifiedArchive(def, raw, verifyChecksum)
		if vErr != nil {
			emit("failed", nil, 0, 0, false, vErr.Error(), "本地压缩包")
			return verifiedArchivePackage{}, vErr
		}
		pkg.sourceLabel = "本地压缩包"
		return pkg, nil
	}

	sources := buildDownloadSources(def)
	if len(sources) == 0 {
		iErr := &IntegrationError{Code: "download-http-error", Message: "未配置可用的工具下载地址"}
		emit("failed", nil, 0, 0, false, iErr.Error(), "")
		return verifiedArchivePackage{}, iErr
	}

	var failureMsgs []string
	var failureCodes []string
	var lastCause error

	for _, src := range sources {
		if ctx.Err() != nil {
			cErr := &IntegrationError{Code: "cancelled", Message: "Tool installation was cancelled", Cause: ctx.Err()}
			emit("cancelled", nil, 0, 0, false, cErr.Error(), src.Label)
			return verifiedArchivePackage{}, cErr
		}

		zero := 0.0
		emit("downloading", &zero, 0, 0, false, "", src.Label)
		downloaded, dlErr := m.downloadFromSource(ctx, src, emit)
		if dlErr != nil {
			if ctx.Err() != nil {
				cErr := &IntegrationError{Code: "cancelled", Message: "Tool installation was cancelled", Cause: ctx.Err()}
				emit("cancelled", nil, 0, 0, false, cErr.Error(), src.Label)
				return verifiedArchivePackage{}, cErr
			}
			failureMsgs = append(failureMsgs, fmt.Sprintf("%s：%s", src.Label, dlErr.Error()))
			failureCodes = append(failureCodes, errorCodeOr(dlErr, "download-http-error"))
			lastCause = dlErr
			continue
		}

		emit("verifying", nil, int64(len(downloaded)), int64(len(downloaded)), false, "", src.Label)
		if ctx.Err() != nil {
			cErr := &IntegrationError{Code: "cancelled", Message: "Tool installation was cancelled", Cause: ctx.Err()}
			emit("cancelled", nil, 0, 0, false, cErr.Error(), src.Label)
			return verifiedArchivePackage{}, cErr
		}

		pkg, vErr := m.inspectVerifiedArchive(def, downloaded, strings.TrimSpace(def.SHA256) != "")
		if vErr != nil {
			failureMsgs = append(failureMsgs, fmt.Sprintf("%s：%s", src.Label, vErr.Error()))
			failureCodes = append(failureCodes, errorCodeOr(vErr, "download-http-error"))
			lastCause = vErr
			continue
		}
		pkg.sourceLabel = src.Label
		return pkg, nil
	}

	aggCode := aggregateDownloadErrorCode(failureCodes)
	aggMsg := "所有下载源均失败：" + strings.Join(failureMsgs, "；") + "。请检查网络或代理设置，或点击「导入本地压缩包」完成离线安装"
	aggErr := &IntegrationError{Code: aggCode, Message: aggMsg, Cause: lastCause}
	emit("failed", nil, 0, 0, false, aggErr.Error(), "")
	return verifiedArchivePackage{}, aggErr
}

func errorCodeOr(err error, fallback string) string {
	var ie *IntegrationError
	if errors.As(err, &ie) && ie.Code != "" {
		return ie.Code
	}
	return fallback
}

func aggregateDownloadErrorCode(codes []string) string {
	if len(codes) == 0 {
		return "download-http-error"
	}
	first := codes[0]
	for _, c := range codes[1:] {
		if c != first {
			return "download-http-error"
		}
	}
	if first == "checksum-mismatch" || first == "archive-list-invalid" || first == "archive-missing-runtime" {
		return first
	}
	return "download-http-error"
}

func buildDownloadSources(def ToolDefinition) []downloadSource {
	seen := make(map[string]struct{}, len(def.MirrorURLs)+1)
	var out []downloadSource
	add := func(raw string) {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return
		}
		if _, dup := seen[trimmed]; dup {
			return
		}
		seen[trimmed] = struct{}{}
		out = append(out, downloadSource{
			URL:   trimmed,
			Label: describeDownloadSource(trimmed),
		})
	}
	for _, m := range def.MirrorURLs {
		add(m)
	}
	add(def.DownloadURL)
	return out
}

func describeDownloadSource(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		return rawURL
	}
	host := strings.ToLower(u.Hostname())
	switch host {
	case "ghfast.top":
		return "国内镜像 ghfast.top"
	case "gh-proxy.com":
		return "国内镜像 gh-proxy.com"
	case "ghproxy.net":
		return "国内镜像 ghproxy.net"
	case "hk.gh-proxy.com":
		return "香港加速镜像 hk.gh-proxy.com"
	case "gh-proxy.org":
		return "国内镜像 gh-proxy.org"
	case "lunatranslator.org":
		return "官方加速源 lunatranslator.org"
	case "github.com":
		return "GitHub 官方直连"
	default:
		return u.Host
	}
}

func (m *ToolManager) downloadFromSource(
	ctx context.Context,
	src downloadSource,
	emit progressEmitFn,
) ([]byte, error) {
	attemptCtx, cancelAttempt := context.WithCancel(ctx)
	defer cancelAttempt()

	var headerSettled atomic.Bool
	headerTimer := time.AfterFunc(m.cfg.HeaderTimeout, func() {
		if headerSettled.CompareAndSwap(false, true) {
			cancelAttempt()
		}
	})

	req, err := http.NewRequestWithContext(attemptCtx, http.MethodGet, src.URL, nil)
	if err != nil {
		headerTimer.Stop()
		return nil, &IntegrationError{Code: "download-http-error", Message: err.Error(), Cause: err}
	}
	resp, err := m.cfg.HTTPClient.Do(req)
	wonHeader := headerSettled.CompareAndSwap(false, true)
	headerTimer.Stop()

	if err != nil {
		if ctx.Err() != nil {
			return nil, &IntegrationError{Code: "cancelled", Message: "Tool installation was cancelled", Cause: ctx.Err()}
		}
		if !wonHeader {
			return nil, &IntegrationError{
				Code:    "download-timeout",
				Message: fmt.Sprintf("响应头超时（>%s）", m.cfg.HeaderTimeout),
				Cause:   err,
			}
		}
		return nil, classifyDownloadTransportError(err)
	}
	defer func() { _ = resp.Body.Close() }()

	if !wonHeader {
		return nil, &IntegrationError{
			Code:    "download-timeout",
			Message: fmt.Sprintf("响应头超时（>%s）", m.cfg.HeaderTimeout),
		}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, classifyDownloadHTTPError(resp.StatusCode)
	}

	total := resp.ContentLength
	var buf bytes.Buffer
	chunk := make([]byte, 32*1024)
	var received int64
	var idleTimedOut atomic.Bool
	idleTimer := time.AfterFunc(m.cfg.ReadIdleTimeout, func() {
		idleTimedOut.Store(true)
		cancelAttempt()
	})
	defer idleTimer.Stop()

	for {
		if ctx.Err() != nil {
			return nil, &IntegrationError{Code: "cancelled", Message: "Tool installation was cancelled", Cause: ctx.Err()}
		}
		n, rErr := resp.Body.Read(chunk)
		if n > 0 {
			idleTimer.Reset(m.cfg.ReadIdleTimeout)
			buf.Write(chunk[:n])
			received += int64(n)
			var pct *float64
			if total > 0 {
				v := float64(received*100) / float64(total)
				pct = &v
			}
			emit("downloading", pct, received, total, false, "", src.Label)
		}
		if rErr == io.EOF {
			break
		}
		if rErr != nil {
			if ctx.Err() != nil {
				return nil, &IntegrationError{Code: "cancelled", Message: "Tool installation was cancelled", Cause: ctx.Err()}
			}
			if idleTimedOut.Load() {
				return nil, &IntegrationError{
					Code:    "download-timeout",
					Message: fmt.Sprintf("下载传输停滞超时（>%s 无数据）", m.cfg.ReadIdleTimeout),
					Cause:   rErr,
				}
			}
			return nil, &IntegrationError{Code: "download-http-error", Message: rErr.Error(), Cause: rErr}
		}
	}
	return buf.Bytes(), nil
}

func (m *ToolManager) resolveLatestDefinition(ctx context.Context, def ToolDefinition) (ToolDefinition, error) {
	for _, apiURL := range def.LatestReleaseAPIURLs {
		if ctx.Err() != nil {
			return def, ctx.Err()
		}
		trimmed := strings.TrimSpace(apiURL)
		if trimmed == "" {
			continue
		}
		raw, err := m.fetchSmallJSON(ctx, trimmed)
		if err != nil {
			if ctx.Err() != nil {
				return def, ctx.Err()
			}
			continue
		}
		if updated, ok := applyLatestReleaseMetadata(def, raw); ok {
			return updated, nil
		}
	}
	return def, nil
}

func (m *ToolManager) fetchSmallJSON(ctx context.Context, targetURL string) ([]byte, error) {
	attemptCtx, cancelAttempt := context.WithCancel(ctx)
	defer cancelAttempt()
	apiTimeout := m.cfg.HeaderTimeout
	if apiTimeout > 5*time.Second {
		apiTimeout = 5 * time.Second
	}
	timer := time.AfterFunc(apiTimeout, cancelAttempt)
	defer timer.Stop()

	req, err := http.NewRequestWithContext(attemptCtx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := m.cfg.HTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	const maxMetadataBytes = 1024 * 1024
	return io.ReadAll(io.LimitReader(resp.Body, maxMetadataBytes))
}

func applyLatestReleaseMetadata(def ToolDefinition, raw []byte) (ToolDefinition, bool) {
	// Format 1: LunaTranslator official /version JSON: {"version":"v12.1.4.5","url":"...","sha256":"..."}
	var directMeta struct {
		Version string `json:"version"`
		URL     string `json:"url"`
		Link    string `json:"link"`
		SHA256  string `json:"sha256"`
	}
	if json.Unmarshal(raw, &directMeta) == nil && strings.TrimSpace(directMeta.Version) != "" && strings.TrimSpace(directMeta.SHA256) != "" {
		dlURL := strings.TrimSpace(directMeta.URL)
		if dlURL == "" {
			dlURL = strings.TrimSpace(directMeta.Link)
		}
		ver := strings.TrimPrefix(strings.TrimSpace(directMeta.Version), "v")
		hash := strings.ToLower(strings.TrimSpace(directMeta.SHA256))
		if ver != "" && len(hash) == 64 && dlURL != "" {
			out := def
			out.Version = ver
			out.SHA256 = hash
			var mirrors []string
			mirrors = append(mirrors, dlURL)
			if ghURL := buildVersionedGitHubAssetURL(def.DownloadURL, directMeta.Version, def.ArchiveName); ghURL != "" {
				mirrors = append(mirrors, githubProxyMirrors(ghURL)...)
				out.DownloadURL = ghURL
			} else {
				out.DownloadURL = dlURL
			}
			out.MirrorURLs = mirrors
			return out, true
		}
	}

	// Format 2: GitHub Releases latest API JSON
	var ghRelease struct {
		TagName string `json:"tag_name"`
		Assets  []struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
			Digest             string `json:"digest"`
		} `json:"assets"`
	}
	if json.Unmarshal(raw, &ghRelease) == nil && strings.TrimSpace(ghRelease.TagName) != "" {
		for _, asset := range ghRelease.Assets {
			if !strings.EqualFold(strings.TrimSpace(asset.Name), def.ArchiveName) {
				continue
			}
			assetURL := strings.TrimSpace(asset.BrowserDownloadURL)
			if assetURL == "" {
				continue
			}
			ver := strings.TrimPrefix(strings.TrimSpace(ghRelease.TagName), "v")
			hash := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(asset.Digest), "sha256:"))
			if len(hash) != 64 {
				if ver == def.Version && len(def.SHA256) == 64 {
					hash = def.SHA256
				} else {
					// Never accept an unverified newer version without an authoritative SHA-256 digest.
					return def, false
				}
			}
			out := def
			out.Version = ver
			out.SHA256 = hash
			out.DownloadURL = assetURL
			out.MirrorURLs = githubProxyMirrors(assetURL)
			return out, true
		}
	}
	return def, false
}

func buildVersionedGitHubAssetURL(baseDownloadURL, tagWithV, archiveName string) string {
	u, err := url.Parse(strings.TrimSpace(baseDownloadURL))
	if err != nil || !strings.EqualFold(u.Hostname(), "github.com") {
		return ""
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) < 2 {
		return ""
	}
	tag := strings.TrimSpace(tagWithV)
	if tag == "" || strings.TrimSpace(archiveName) == "" {
		return ""
	}
	if !strings.HasPrefix(tag, "v") {
		tag = "v" + tag
	}
	return fmt.Sprintf("https://github.com/%s/%s/releases/download/%s/%s", parts[0], parts[1], tag, archiveName)
}

func githubProxyMirrors(rawURL string) []string {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || !strings.EqualFold(u.Hostname(), "github.com") {
		return nil
	}
	return []string{
		"https://ghfast.top/" + rawURL,
		"https://gh-proxy.com/" + rawURL,
		"https://ghproxy.net/" + rawURL,
		"https://hk.gh-proxy.com/" + rawURL,
		"https://gh-proxy.org/" + rawURL,
	}
}

func (m *ToolManager) promoteStaging(toolRoot, stagingRoot, versionRoot, currentFile, opID string, def ToolDefinition, execEntry string) error {
	if err := m.cfg.FS.MkdirAll(toolRoot, 0o755); err != nil {
		return err
	}
	if m.cfg.FS.Exists(versionRoot) {
		preserved, err := ResolveInside(toolRoot, fmt.Sprintf("%s.previous-%s", def.Version, opID))
		if err != nil {
			return err
		}
		if err := m.cfg.FS.Rename(versionRoot, preserved); err != nil {
			return err
		}
	}
	if err := m.cfg.FS.Rename(stagingRoot, versionRoot); err != nil {
		return classifyFileOpError("部署工具目录", versionRoot, err)
	}
	finalExe, err := ResolveInside(versionRoot, strings.Split(execEntry, "/")...)
	if err != nil {
		return err
	}
	ptrBytes, err := json.MarshalIndent(currentToolPointer{ToolID: def.ID, Version: def.Version, ExecutablePath: finalExe}, "", "  ")
	if err != nil {
		return err
	}
	tmpCurrent := currentFile + ".tmp-" + opID
	if err := m.cfg.FS.WriteFile(tmpCurrent, ptrBytes, 0o644); err != nil {
		_ = m.cfg.FS.RemoveAll(tmpCurrent)
		return classifyFileOpError("写入工具版本标记", tmpCurrent, err)
	}
	if err := m.cfg.FS.Rename(tmpCurrent, currentFile); err != nil {
		_ = m.cfg.FS.RemoveAll(tmpCurrent)
		return classifyFileOpError("保存工具版本标记", currentFile, err)
	}
	return nil
}

func classifyDownloadHTTPError(statusCode int) *IntegrationError {
	switch {
	case statusCode == http.StatusNotFound:
		return &IntegrationError{
			Code:    "download-http-error",
			Message: "HTTP 404（下载地址不存在或版本链接已变更）",
		}
	case statusCode == http.StatusForbidden || statusCode == http.StatusTooManyRequests:
		return &IntegrationError{
			Code:    "download-http-error",
			Message: fmt.Sprintf("HTTP %d（下载源限流或拒绝访问）", statusCode),
		}
	case statusCode >= 500:
		return &IntegrationError{
			Code:    "download-http-error",
			Message: fmt.Sprintf("HTTP %d（镜像服务器暂时不可用）", statusCode),
		}
	default:
		return &IntegrationError{
			Code:    "download-http-error",
			Message: fmt.Sprintf("HTTP %d", statusCode),
		}
	}
}

func classifyDownloadTransportError(err error) *IntegrationError {
	if errors.Is(err, context.DeadlineExceeded) {
		return &IntegrationError{Code: "download-timeout", Message: "网络请求超时", Cause: err}
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return &IntegrationError{Code: "download-timeout", Message: "网络连接超时", Cause: err}
	}
	sanitized := netclient.SanitizeDiagnosticMessage(err.Error())
	return &IntegrationError{
		Code:    "download-http-error",
		Message: "网络或镜像连接失败（" + sanitized + "）",
		Cause:   err,
	}
}

func classifyFileOpError(op, targetPath string, err error) error {
	if err == nil {
		return nil
	}
	var errno syscall.Errno
	if errors.As(err, &errno) {
		switch errno {
		case 225, 226:
			return &IntegrationError{
				Code:    "runtime-quarantined-or-missing",
				Message: op + "被 Windows Defender 或杀毒软件拦截，请将工具目录加入排除项后重试",
				Cause:   err,
			}
		case 32, 33:
			return &IntegrationError{
				Code:    "file-in-use",
				Message: op + "失败：目标文件正在被其他程序占用，请关闭正在运行的工具进程后重试（" + targetPath + "）",
				Cause:   err,
			}
		case 5:
			return &IntegrationError{
				Code:    "permission-denied",
				Message: op + "失败：无权限写入或修改目录，请检查文件夹权限或杀软拦截（" + targetPath + "）",
				Cause:   err,
			}
		}
	}
	if errors.Is(err, os.ErrPermission) {
		return &IntegrationError{
			Code:    "permission-denied",
			Message: op + "失败：无权限访问目标路径（" + targetPath + "）",
			Cause:   err,
		}
	}
	return err
}

func randomOpID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}
