package integration

import (
	"context"
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"gal-launcher-v2/internal/domain"
)

const (
	leToolName = "LEProc.exe"
	x86Machine = uint16(0x014c)
)

var requiredLERuntimeFiles = []string{
	"LEProc.exe",
	"LECommonLibrary.dll",
	"LoaderDll.dll",
	"LocaleEmulator.dll",
}

// PEMachineResult describes the PE machine architecture check for Locale Emulator compatibility.
type PEMachineResult struct {
	OK      bool   `json:"ok"`
	Code    string `json:"code,omitempty"`
	Message string `json:"message,omitempty"`
	Machine uint16 `json:"machine,omitempty"`
	Bits    int    `json:"bits,omitempty"`
}

// LocaleEmulatorPlan describes the prepared LEProc.exe launch command.
type LocaleEmulatorPlan struct {
	ToolPath   string   `json:"toolPath"`
	TargetPath string   `json:"targetPath"`
	Cwd        string   `json:"cwd"`
	Args       []string `json:"args"`
	Machine    uint16   `json:"machine"`
	Bits       int      `json:"bits"`
}

// ValidateLocaleEmulator validates LEProc.exe and all required companion DLLs in its directory.
func ValidateLocaleEmulator(executablePath string, fsAdapter FSAdapter) ValidationResult {
	if fsAdapter == nil {
		fsAdapter = OSFS{}
	}
	trimmed := strings.TrimSpace(executablePath)
	if trimmed == "" {
		return ValidationResult{OK: false, Code: "missing-tool-path", Message: "请先选择 Locale Emulator 的 LEProc.exe"}
	}
	toolPath, err := filepath.Abs(trimmed)
	if err != nil {
		return ValidationResult{OK: false, Code: "invalid-tool-path", Message: fmt.Sprintf("Locale Emulator 路径无效：%v", err)}
	}
	if !strings.EqualFold(filepath.Base(toolPath), leToolName) {
		return ValidationResult{OK: false, Code: "invalid-tool-path", Message: "路径必须指向 " + leToolName}
	}
	if !fsAdapter.Exists(toolPath) {
		return ValidationResult{OK: false, Code: "tool-not-found", Message: "找不到 " + leToolName + "：" + toolPath}
	}

	toolDir := filepath.Dir(toolPath)
	var missing []string
	for _, name := range requiredLERuntimeFiles {
		if !fsAdapter.Exists(filepath.Join(toolDir, name)) {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		msg := "Locale Emulator 缺少运行库文件：" + strings.Join(missing, "、")
		if len(missing) == 1 && missing[0] == "LECommonLibrary.dll" {
			msg += "（官方压缩包未直接包含该文件，请使用“一键安装”自动提取，或在原目录运行一次 LEInstaller.exe 后重试）"
		}
		return ValidationResult{
			OK:      false,
			Code:    "missing-tool-dependency",
			Message: msg,
			Missing: missing,
		}
	}
	return ValidationResult{OK: true, Path: toolPath}
}

// DefaultPrepareLocaleRuntime extracts LECommonLibrary.dll from LEInstaller.exe's embedded
// .NET resources without modifying Explorer shell registration or system settings.
func DefaultPrepareLocaleRuntime(ctx context.Context, toolDir string) error {
	dir := strings.TrimSpace(toolDir)
	if dir == "" {
		return &IntegrationError{Code: "missing-tool-path", Message: "缺少 Locale Emulator 部署目录"}
	}
	dllPath := filepath.Join(dir, "LECommonLibrary.dll")
	if info, err := os.Stat(dllPath); err == nil && !info.IsDir() && info.Size() >= 64 {
		return nil
	}
	installerPath := filepath.Join(dir, "LEInstaller.exe")
	if info, err := os.Stat(installerPath); err != nil || info.IsDir() {
		return &IntegrationError{
			Code:    "missing-tool-dependency",
			Message: "找不到 LEInstaller.exe，无法自动释放运行库 LECommonLibrary.dll",
			Missing: []string{"LEInstaller.exe", "LECommonLibrary.dll"},
		}
	}

	if ctx == nil {
		ctx = context.Background()
	}
	runCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	psScript := `$ErrorActionPreference = 'Stop'
$dir = $env:GAL_LE_DIR
$asm = [Reflection.Assembly]::LoadFrom((Join-Path $dir 'LEInstaller.exe'))
$rm = New-Object System.Resources.ResourceManager('LEInstaller.Properties.Resources', $asm)
try {
    $bytes = $rm.GetObject('LECommonLibrary')
    if ($bytes -isnot [byte[]] -or $bytes.Length -lt 64) { throw 'LEInstaller.exe missing LECommonLibrary resource' }
    [IO.File]::WriteAllBytes((Join-Path $dir 'LECommonLibrary.dll'), $bytes)
} finally {
    $rm.ReleaseAllResources()
}`
	cmd := exec.CommandContext(runCtx, "powershell.exe", "-NoProfile", "-NonInteractive", "-NoLogo", "-ExecutionPolicy", "Bypass", "-Command", psScript)
	cmd.Env = append(os.Environ(), "GAL_LE_DIR="+dir)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.CombinedOutput()
	if err != nil {
		detail := strings.TrimSpace(string(out))
		if detail == "" {
			detail = err.Error()
		}
		return &IntegrationError{
			Code:    "locale-runtime-prep-failed",
			Message: "自动释放 Locale Emulator 运行库 LECommonLibrary.dll 失败：" + detail,
			Missing: []string{"LECommonLibrary.dll"},
			Cause:   err,
		}
	}
	if info, statErr := os.Stat(dllPath); statErr != nil || info.IsDir() || info.Size() < 64 {
		return &IntegrationError{
			Code:    "locale-runtime-prep-failed",
			Message: "未能成功生成 LECommonLibrary.dll，请确认官方压缩包完整或手动运行一次 LEInstaller.exe",
			Missing: []string{"LECommonLibrary.dll"},
		}
	}
	return nil
}

// ReadPEMachine inspects the DOS/PE headers of targetPath without executing it,
// ensuring only x86 32-bit executables are passed to Locale Emulator.
func ReadPEMachine(targetPath string, fsAdapter FSAdapter) PEMachineResult {
	if fsAdapter == nil {
		fsAdapter = OSFS{}
	}
	trimmed := strings.TrimSpace(targetPath)
	if trimmed == "" {
		return PEMachineResult{OK: false, Code: "target-path-missing", Message: "未设置游戏启动程序路径"}
	}
	resolved, err := filepath.Abs(trimmed)
	if err != nil {
		return PEMachineResult{OK: false, Code: "target-not-readable", Message: fmt.Sprintf("游戏启动程序路径无效：%v", err)}
	}
	buf, err := fsAdapter.ReadFile(resolved)
	if err != nil {
		return PEMachineResult{OK: false, Code: "target-not-readable", Message: fmt.Sprintf("无法读取游戏主程序（请检查文件是否存在或权限是否足够）：%v", err)}
	}
	if len(buf) < 64 || binary.LittleEndian.Uint16(buf[0:2]) != 0x5a4d {
		return PEMachineResult{OK: false, Code: "invalid-pe", Message: "游戏主程序缺少有效的 DOS 文件头，可能不是 Windows 可执行文件"}
	}
	peOffset := int(binary.LittleEndian.Uint32(buf[0x3c:0x40]))
	if peOffset < 0x40 || peOffset > len(buf)-6 {
		return PEMachineResult{OK: false, Code: "invalid-pe", Message: "游戏主程序的 PE 文件头偏移无效，无法识别 32/64 位架构"}
	}
	if binary.LittleEndian.Uint32(buf[peOffset:peOffset+4]) != 0x00004550 {
		return PEMachineResult{OK: false, Code: "invalid-pe", Message: "游戏主程序不是有效的 Windows PE 可执行文件"}
	}

	machine := binary.LittleEndian.Uint16(buf[peOffset+4 : peOffset+6])
	if machine == x86Machine {
		return PEMachineResult{OK: true, Machine: machine, Bits: 32}
	}
	res := PEMachineResult{
		OK:      false,
		Code:    "unsupported-architecture",
		Machine: machine,
	}
	if machine == 0x8664 || machine == 0xaa64 {
		res.Bits = 64
		res.Message = fmt.Sprintf("Locale Emulator 仅支持 32 位游戏程序，当前游戏为 64 位（PE 架构 0x%04x），可关闭转区直接启动", machine)
	} else {
		res.Message = fmt.Sprintf("Locale Emulator 仅支持 32 位游戏程序，当前程序架构暂不支持（PE 架构 0x%04x），可关闭转区直接启动", machine)
	}
	return res
}

// PrepareLocaleEmulator validates Locale Emulator runtime files and 32-bit target PE architecture,
// returning nil without touching the filesystem if Locale Emulator is disabled.
func PrepareLocaleEmulator(game domain.Game, fsAdapter FSAdapter) (*LocaleEmulatorPlan, error) {
	if game.LocaleEmulator == nil || !game.LocaleEmulator.Enabled {
		return nil, nil
	}
	if strings.TrimSpace(game.ExecutablePath) == "" {
		return nil, &IntegrationError{Code: "target-path-missing", Message: "未设置游戏启动程序路径"}
	}
	targetPath, err := filepath.Abs(strings.TrimSpace(game.ExecutablePath))
	if err != nil {
		return nil, &IntegrationError{Code: "target-not-readable", Message: err.Error(), Cause: err}
	}
	if !strings.EqualFold(filepath.Ext(targetPath), ".exe") {
		return nil, &IntegrationError{
			Code:    "unsupported-target-type",
			Message: "转区启动仅支持 32 位 EXE，请选择实际游戏 EXE，或关闭转区后使用脚本、快捷方式启动",
		}
	}

	toolVal := ValidateLocaleEmulator(game.LocaleEmulator.ExecutablePath, fsAdapter)
	if !toolVal.OK {
		return nil, &IntegrationError{Code: toolVal.Code, Message: toolVal.Message, Missing: toolVal.Missing}
	}
	pe := ReadPEMachine(targetPath, fsAdapter)
	if !pe.OK {
		return nil, &IntegrationError{Code: pe.Code, Message: pe.Message, Machine: pe.Machine, Bits: pe.Bits}
	}

	cwd := strings.TrimSpace(game.WorkingDirectory)
	if cwd == "" {
		cwd = filepath.Dir(targetPath)
	}
	return &LocaleEmulatorPlan{
		ToolPath:   toolVal.Path,
		TargetPath: targetPath,
		Cwd:        cwd,
		Args:       []string{targetPath},
		Machine:    pe.Machine,
		Bits:       pe.Bits,
	}, nil
}

// LocaleRecoveryAction maps Locale Emulator preparation errors to user recovery actions.
func LocaleRecoveryAction(err error) domain.LaunchRecovery {
	ie, ok := err.(*IntegrationError)
	if !ok {
		return domain.LaunchRecoverySelectLaunchFile
	}
	switch ie.Code {
	case "missing-tool-path", "invalid-tool-path", "tool-not-found", "missing-tool-dependency":
		return domain.LaunchRecoverySelectLocaleTool
	case "unsupported-target-type", "unsupported-architecture":
		return domain.LaunchRecoveryLaunchWithoutLocale
	default:
		return domain.LaunchRecoverySelectLaunchFile
	}
}
