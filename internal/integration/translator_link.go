package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/win32"
)

// TranslatorToolSettings holds user-configured paths and auto-launch preferences
// for LunaTranslator and TextractorCLI.
type TranslatorToolSettings struct {
	LunaPath             string `json:"lunaPath,omitempty"`
	TextractorPath       string `json:"textractorPath,omitempty"`
	AutoLaunchLuna       bool   `json:"autoLaunchLuna,omitempty"`
	AutoAttachTextractor bool   `json:"autoAttachTextractor,omitempty"`
}

// TranslatorLaunchResult describes a launched per-game LunaTranslator instance.
type TranslatorLaunchResult struct {
	Launched       bool   `json:"launched"`
	GameID         string `json:"gameId,omitempty"`
	ExecutablePath string `json:"executablePath,omitempty"`
	UserConfigDir  string `json:"userConfigDir,omitempty"`
	ProcessID      uint32 `json:"processId,omitempty"`
	RunAsAdmin     bool   `json:"runAsAdmin,omitempty"`
	Message        string `json:"message,omitempty"`
}

// ExportDictResult describes an exported LunaTranslator noundictconfig_ex file.
type ExportDictResult struct {
	OK         bool   `json:"ok"`
	GameID     string `json:"gameId,omitempty"`
	ProfileDir string `json:"profileDir,omitempty"`
	FilePath   string `json:"filePath"`
	EntryCount int    `json:"entryCount"`
	Message    string `json:"message,omitempty"`
}

// LunaNounDictEntry matches LunaTranslator's transoptimi/noundict.py `noundictconfig_ex` item schema.
type LunaNounDictEntry struct {
	Src           string `json:"src"`
	Dst           string `json:"dst"`
	Info          string `json:"info,omitempty"`
	WholeWord     bool   `json:"whole-word,omitempty"`
	CaseSensitive bool   `json:"case-sensitive,omitempty"`
}

// LunaProfileDir returns the isolated `--userconfig` directory for gameID under <userDataDir>/luna-profiles/<gameId>.
func LunaProfileDir(userDataDir, gameID string) (string, error) {
	id := strings.TrimSpace(gameID)
	if id == "" || id == "." || id == ".." || strings.ContainsAny(id, `/\:`) {
		return "", domain.NewError(domain.ErrPathInvalid, "无效的游戏 ID，无法创建翻译配置目录")
	}
	base, err := filepath.Abs(filepath.Join(strings.TrimSpace(userDataDir), "luna-profiles"))
	if err != nil {
		return "", domain.WrapError(domain.ErrPathInvalid, "luna-profile-base", "LunaTranslator 配置根目录无效", userDataDir, err)
	}
	target := filepath.Join(base, id)
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return "", domain.WrapError(domain.ErrPathInvalid, "luna-profile-dir", "LunaTranslator 配置目录无效", target, err)
	}
	rel, err := filepath.Rel(base, absTarget)
	if err != nil || rel != id || filepath.Dir(absTarget) != base {
		return "", domain.NewError(domain.ErrPathInvalid, "检测到非法 LunaTranslator 配置目录路径")
	}
	return absTarget, nil
}

// ValidateLunaTranslator validates that executablePath points to an existing LunaTranslator.exe.
func ValidateLunaTranslator(executablePath string, fsAdapter FSAdapter) ValidationResult {
	if fsAdapter == nil {
		fsAdapter = OSFS{}
	}
	trimmed := strings.TrimSpace(executablePath)
	if trimmed == "" {
		return ValidationResult{OK: false, Code: "missing-tool-path", Message: "请先选择 LunaTranslator.exe"}
	}
	toolPath, err := filepath.Abs(trimmed)
	if err != nil {
		return ValidationResult{OK: false, Code: "invalid-tool-path", Message: fmt.Sprintf("LunaTranslator 路径无效：%v", err)}
	}
	if !strings.EqualFold(filepath.Base(toolPath), "LunaTranslator.exe") {
		return ValidationResult{OK: false, Code: "invalid-tool-path", Message: "路径必须指向 LunaTranslator.exe"}
	}
	if !fsAdapter.Exists(toolPath) {
		return ValidationResult{
			OK:      false,
			Code:    "tool-not-found",
			Message: "找不到 LunaTranslator.exe：" + toolPath + "（若刚安装后缺失，可能已被 Windows Defender 隔离，请将工具目录加入排除项后重试）",
		}
	}
	return ValidationResult{OK: true, Path: toolPath}
}

// ResolveLunaExecutable selects LunaTranslator_admin.exe when runAsAdmin is true and it exists
// alongside LunaTranslator.exe; otherwise it falls back to LunaTranslator.exe (launched with RunAsAdmin).
func ResolveLunaExecutable(configuredPath string, runAsAdmin bool) (string, error) {
	trimmed := strings.TrimSpace(configuredPath)
	if trimmed == "" {
		return "", domain.NewError(domain.ErrValidation, "请先在设置中配置 LunaTranslator 路径")
	}
	absPath, err := filepath.Abs(trimmed)
	if err != nil {
		return "", domain.WrapError(domain.ErrPathInvalid, "luna-path", "LunaTranslator 路径无效", trimmed, err)
	}
	dir := filepath.Dir(absPath)
	if st, statErr := os.Stat(absPath); statErr == nil && st.IsDir() {
		dir = absPath
	}

	if runAsAdmin {
		adminCandidate := filepath.Join(dir, "LunaTranslator_admin.exe")
		if info, err := os.Stat(adminCandidate); err == nil && !info.IsDir() {
			return adminCandidate, nil
		}
	}

	normalCandidate := filepath.Join(dir, "LunaTranslator.exe")
	info, err := os.Stat(normalCandidate)
	if err != nil || info.IsDir() {
		return "", domain.NewError(domain.ErrInvalidTarget, fmt.Sprintf("未找到 LunaTranslator.exe: %s", normalCandidate))
	}
	return normalCandidate, nil
}

// BuildLunaLaunchSpec constructs a win32.LaunchSpec with `--userconfig=<profileDir>`.
func BuildLunaLaunchSpec(exePath, profileDir string, runAsAdmin bool) win32.LaunchSpec {
	return win32.LaunchSpec{
		FilePath:         exePath,
		Arguments:        win32.QuoteWindowsArgument("--userconfig=" + profileDir),
		WorkingDirectory: filepath.Dir(exePath),
		RunAsAdmin:       runAsAdmin,
	}
}

// BuildLunaNounDictEntries generates non-empty-dst `noundictconfig_ex` entries
// from a game's titles, localized titles, aliases, and developer name.
func BuildLunaNounDictEntries(game domain.Game) []LunaNounDictEntry {
	var entries []LunaNounDictEntry
	seen := make(map[string]struct{})
	add := func(src, dst, info string) {
		s := strings.TrimSpace(src)
		d := strings.TrimSpace(dst)
		if s == "" || d == "" {
			return
		}
		if _, dup := seen[s]; dup {
			return
		}
		seen[s] = struct{}{}
		entries = append(entries, LunaNounDictEntry{
			Src:  s,
			Dst:  d,
			Info: info,
		})
	}

	zhTarget := strings.TrimSpace(game.Title)
	if game.LocalizedTitles != nil && strings.TrimSpace(game.LocalizedTitles.Zh) != "" {
		zhTarget = strings.TrimSpace(game.LocalizedTitles.Zh)
	}

	if orig := strings.TrimSpace(game.OriginalTitle); orig != "" && zhTarget != "" {
		add(orig, zhTarget, "作品原名")
	}
	if game.LocalizedTitles != nil {
		if ja := strings.TrimSpace(game.LocalizedTitles.Ja); ja != "" && zhTarget != "" {
			add(ja, zhTarget, "日文标题")
		}
		if en := strings.TrimSpace(game.LocalizedTitles.En); en != "" && zhTarget != "" {
			add(en, zhTarget, "英文标题")
		}
	}
	for _, alias := range game.TitleAliases {
		if a := strings.TrimSpace(alias.Title); a != "" && zhTarget != "" && a != zhTarget {
			add(a, zhTarget, "作品别名")
		}
	}
	if title := strings.TrimSpace(game.Title); title != "" {
		add(title, title, "作品标题")
	}
	if dev := strings.TrimSpace(game.Developer); dev != "" {
		add(dev, dev, "开发社团")
	}

	if entries == nil {
		return []LunaNounDictEntry{}
	}
	return entries
}

// ExportLunaNounDict writes `noundictconfig_ex` into <profileDir>/config.json while
// preserving any existing LunaTranslator configuration keys.
func ExportLunaNounDict(profileDir string, game domain.Game) (ExportDictResult, error) {
	if strings.TrimSpace(profileDir) == "" {
		return ExportDictResult{}, domain.NewError(domain.ErrPathInvalid, "LunaTranslator 配置目录不能为空")
	}
	if err := os.MkdirAll(profileDir, 0o755); err != nil {
		return ExportDictResult{}, domain.WrapError(domain.ErrIO, "mkdir-luna-profile", "创建 LunaTranslator 配置目录失败", profileDir, err)
	}

	configPath := filepath.Join(profileDir, "config.json")
	cfg := make(map[string]any)
	raw, err := os.ReadFile(configPath)
	if err != nil {
		if !os.IsNotExist(err) {
			return ExportDictResult{}, domain.WrapError(domain.ErrIO, "read-luna-config", "读取 LunaTranslator 配置文件失败", configPath, err)
		}
	} else {
		trimmed := bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
		trimmed = bytes.TrimSpace(trimmed)
		if len(trimmed) > 0 {
			var parsed map[string]any
			if uErr := json.Unmarshal(trimmed, &parsed); uErr != nil || parsed == nil {
				return ExportDictResult{}, domain.WrapError(
					domain.ErrPrefsUnreadable,
					"corrupt-luna-config",
					"现有 LunaTranslator 配置文件损坏或非 JSON 对象，已拒绝覆盖以防止配置丢失",
					configPath,
					uErr,
				)
			}
			cfg = parsed
		}
	}
	entries := BuildLunaNounDictEntries(game)
	cfg["noundictconfig_ex"] = entries

	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return ExportDictResult{}, domain.WrapError(domain.ErrIO, "marshal-luna-dict", "序列化 LunaTranslator 词典失败", configPath, err)
	}
	tmp, err := os.CreateTemp(profileDir, "config-*.tmp")
	if err != nil {
		return ExportDictResult{}, domain.WrapError(domain.ErrIO, "temp-luna-dict", "写入 LunaTranslator 配置临时文件失败", profileDir, err)
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return ExportDictResult{}, err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return ExportDictResult{}, err
	}
	if err := os.Rename(tmpName, configPath); err != nil {
		_ = os.Remove(tmpName)
		return ExportDictResult{}, domain.WrapError(domain.ErrIO, "save-luna-dict", "保存 LunaTranslator 词典失败", configPath, err)
	}

	return ExportDictResult{
		OK:         true,
		GameID:     game.ID,
		ProfileDir: profileDir,
		FilePath:   configPath,
		EntryCount: len(entries),
		Message:    fmt.Sprintf("已导出 %d 条专有名词词条", len(entries)),
	}, nil
}

// BuildTextractorAttachCommand constructs TextractorCLI stdin commands for attaching
// to pid with an optional H-code.
func BuildTextractorAttachCommand(pid uint32, hookCode string) []string {
	if pid == 0 {
		return nil
	}
	cmds := []string{fmt.Sprintf("attach -P%d", pid)}
	if hc := strings.TrimSpace(hookCode); hc != "" {
		cmds = append(cmds, hc)
	}
	return cmds
}

// WriteTextractorCommands writes TextractorCLI attach commands line-by-line to w.
func WriteTextractorCommands(w io.Writer, pid uint32, hookCode string) error {
	if w == nil {
		return domain.NewError(domain.ErrValidation, "TextractorCLI 管道不可用")
	}
	cmds := BuildTextractorAttachCommand(pid, hookCode)
	if len(cmds) == 0 {
		return domain.NewError(domain.ErrValidation, "无效的进程 PID")
	}
	for _, cmd := range cmds {
		if _, err := io.WriteString(w, cmd+"\n"); err != nil {
			return domain.WrapError(domain.ErrIO, "textractor-pipe", "写入 TextractorCLI 命令失败", "", err)
		}
	}
	return nil
}

// LaunchTextractorCLI spawns TextractorCLI.exe and sends attach commands via stdin.
func LaunchTextractorCLI(ctx context.Context, cliPath string, pid uint32, hookCode string) (*exec.Cmd, error) {
	trimmed := strings.TrimSpace(cliPath)
	if trimmed == "" {
		return nil, domain.NewError(domain.ErrValidation, "未配置 TextractorCLI 路径")
	}
	absPath, err := filepath.Abs(trimmed)
	if err != nil {
		return nil, domain.WrapError(domain.ErrPathInvalid, "textractor-path", "TextractorCLI 路径无效", trimmed, err)
	}
	info, err := os.Stat(absPath)
	if err != nil || info.IsDir() {
		return nil, domain.NewError(domain.ErrInvalidTarget, "找不到 TextractorCLI 可执行文件: "+absPath)
	}
	if pid == 0 {
		return nil, domain.NewError(domain.ErrValidation, "无效的目标进程 PID")
	}

	cmd := exec.CommandContext(ctx, absPath)
	cmd.Dir = filepath.Dir(absPath)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, domain.WrapError(domain.ErrIO, "textractor-stdin", "创建 TextractorCLI 输入管道失败", absPath, err)
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		return nil, domain.WrapError(domain.ErrIO, "textractor-start", "启动 TextractorCLI 失败", absPath, err)
	}
	if err := WriteTextractorCommands(stdin, pid, hookCode); err != nil {
		_ = stdin.Close()
		return cmd, err
	}
	return cmd, nil
}
