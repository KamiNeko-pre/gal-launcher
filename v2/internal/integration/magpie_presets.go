package integration

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gal-launcher-v2/internal/domain"
)

const magpiePresetPrefix = "Gal Launcher · "

// MagpiePresetSpec defines a curated Magpie scaling mode preset and its effects pipeline.
type MagpiePresetSpec struct {
	Option  domain.MagpiePresetOption
	Effects []map[string]any
}

// MagpiePresets mirrors the four curated Galgame Magpie ScalingModes presets.
// Note: Magpie v0.12.1 uses ScalingType::Fit (scalingType: 1) inside each mode so output adapts
// to the active scaling target (fullscreen monitor by default, or resizable window via Alt+Shift+Q);
// config.json has no per-preset fixed windowed pixel resolution (e.g., 2K window on 4K display).
var MagpiePresets = []MagpiePresetSpec{
	{
		Option: domain.MagpiePresetOption{
			ID:             domain.MagpiePresetLight,
			Label:          "轻量",
			Target:         "轻量超分（自适应画幅）",
			Description:    "中下负载，适合原生 720p / 较低分辨率 Galgame；随 Magpie 当前缩放模式适配全屏或窗口尺寸",
			Recommendation: "建议核显（Iris Xe / Radeon 780M）或入门独显（GTX 1050 / RX 560 及以上）",
		},
		Effects: []map[string]any{
			{"name": "Bicubic", "scalingType": 1, "scale": map[string]int{"x": 1, "y": 1}},
			{"name": `Anime4K\Anime4K_Restore_S`},
		},
	},
	{
		Option: domain.MagpiePresetOption{
			ID:             domain.MagpiePresetBalanced,
			Label:          "均衡",
			Target:         "均衡超分（自适应画幅）",
			Description:    "中等负载，兼顾文字锐度、人物线条与稳定帧率；默认触发全屏缩放，需窗口缩放可按 Alt+Shift+Q 切换",
			Recommendation: "建议主流独显（GTX 1660 / RTX 3050 / RX 6600 及以上）",
		},
		Effects: []map[string]any{
			{"name": `Anime4K\Anime4K_Upscale_S`},
			{"name": "Bicubic", "scalingType": 1, "scale": map[string]int{"x": 1, "y": 1}},
			{"name": `Anime4K\Anime4K_Restore_Soft_M`},
		},
	},
	{
		Option: domain.MagpiePresetOption{
			ID:             domain.MagpiePresetQuality,
			Label:          "高清",
			Target:         "高清超分（自适应画幅）",
			Description:    "高负载，强化线条与 CG 细节，适合 2K / 4K 高分辨率屏幕；需窗口缩放可按 Alt+Shift+Q 切换",
			Recommendation: "建议中高端独显（RTX 3060 / RTX 4060 / RX 6700 XT 及以上）",
		},
		Effects: []map[string]any{
			{"name": `Anime4K\Anime4K_Upscale_VL`},
			{"name": "Lanczos", "scalingType": 1, "scale": map[string]int{"x": 1, "y": 1}},
			{"name": `Anime4K\Anime4K_Restore_VL`},
		},
	},
	{
		Option: domain.MagpiePresetOption{
			ID:             domain.MagpiePresetFourK,
			Label:          "4K",
			Target:         "极高画质（适合 4K 全屏）",
			Description:    "很高负载，双路 Anime4K 强化输出，优先保证 4K 全屏画质；长时间运行前请观察显存与帧率",
			Recommendation: "建议高性能独显（RTX 4070 / RTX 3080 / RX 7800 XT 及以上）",
		},
		Effects: []map[string]any{
			{"name": `Anime4K\Anime4K_Upscale_VL`},
			{"name": `Anime4K\Anime4K_Restore_VL`},
			{"name": "Lanczos", "scalingType": 1, "scale": map[string]int{"x": 1, "y": 1}},
			{"name": `Anime4K\Anime4K_Upscale_VL`},
		},
	},
}

// PublicMagpiePresets returns selectable UI metadata for all curated Magpie presets.
func PublicMagpiePresets() []domain.MagpiePresetOption {
	out := make([]domain.MagpiePresetOption, 0, len(MagpiePresets))
	for _, p := range MagpiePresets {
		out = append(out, p.Option)
	}
	return out
}

// ResolveMagpieConfigPath prefers portable <magpieDir>/config/config.json if present,
// otherwise falling back to <LocalAppData>/Magpie/config/v4/config.json.
func ResolveMagpieConfigPath(magpiePath string, fsAdapter FSAdapter, localAppData string) (string, error) {
	if fsAdapter == nil {
		fsAdapter = OSFS{}
	}
	absMagpie, err := filepath.Abs(strings.TrimSpace(magpiePath))
	if err != nil {
		return "", err
	}
	portable := filepath.Join(filepath.Dir(absMagpie), "config", "config.json")
	if fsAdapter.Exists(portable) {
		return portable, nil
	}
	if strings.TrimSpace(localAppData) == "" {
		localAppData = os.Getenv("LOCALAPPDATA")
		if localAppData == "" {
			if profile := os.Getenv("USERPROFILE"); profile != "" {
				localAppData = filepath.Join(profile, "AppData", "Local")
			}
		}
	}
	if strings.TrimSpace(localAppData) == "" {
		return "", &IntegrationError{
			Code:    "magpie-config-location-missing",
			Message: "无法确定 Magpie 配置目录",
		}
	}
	return filepath.Join(localAppData, "Magpie", "config", "v4", "config.json"), nil
}

// ApplyPresetResult summarizes the result of updating Magpie's config.json preset selection.
type ApplyPresetResult struct {
	Changed     bool                  `json:"changed"`
	ConfigPath  string                `json:"configPath"`
	PresetID    domain.MagpiePresetID `json:"presetId"`
	ScalingMode int                   `json:"scalingMode"`
}

// NeedsMagpiePresetApply checks without modifying disk whether applying presetID would change Magpie's config.json.
func NeedsMagpiePresetApply(
	magpiePath string,
	presetID domain.MagpiePresetID,
	fsAdapter FSAdapter,
	localAppData string,
) (ApplyPresetResult, error) {
	res, _, err := planMagpiePreset(magpiePath, presetID, fsAdapter, localAppData)
	return res, err
}

// ApplyMagpiePreset idempotently upserts the 4 launcher presets into Magpie's config.json
// without overwriting user-defined scalingModes, shortcuts, or other profile settings.
func ApplyMagpiePreset(
	magpiePath string,
	presetID domain.MagpiePresetID,
	fsAdapter FSAdapter,
	localAppData string,
) (ApplyPresetResult, error) {
	if fsAdapter == nil {
		fsAdapter = OSFS{}
	}
	res, pretty, err := planMagpiePreset(magpiePath, presetID, fsAdapter, localAppData)
	if err != nil {
		return ApplyPresetResult{}, err
	}
	if res.Changed {
		if err := fsAdapter.MkdirAll(filepath.Dir(res.ConfigPath), 0o755); err != nil {
			return ApplyPresetResult{}, err
		}
		tmp := res.ConfigPath + ".gal-launcher.tmp"
		if err := fsAdapter.WriteFile(tmp, pretty, 0o644); err != nil {
			return ApplyPresetResult{}, err
		}
		if err := fsAdapter.Rename(tmp, res.ConfigPath); err != nil {
			return ApplyPresetResult{}, err
		}
	}
	return res, nil
}

func planMagpiePreset(
	magpiePath string,
	presetID domain.MagpiePresetID,
	fsAdapter FSAdapter,
	localAppData string,
) (ApplyPresetResult, []byte, error) {
	if fsAdapter == nil {
		fsAdapter = OSFS{}
	}
	presetIdx := -1
	for i, p := range MagpiePresets {
		if p.Option.ID == presetID {
			presetIdx = i
			break
		}
	}
	if presetIdx < 0 {
		return ApplyPresetResult{}, nil, &IntegrationError{
			Code:    "unknown-magpie-preset",
			Message: fmt.Sprintf("未知的超分方案：%s", presetID),
		}
	}

	configPath, err := ResolveMagpieConfigPath(magpiePath, fsAdapter, localAppData)
	if err != nil {
		return ApplyPresetResult{}, nil, err
	}

	config := make(map[string]any)
	if fsAdapter.Exists(configPath) {
		raw, err := fsAdapter.ReadFile(configPath)
		if err != nil {
			return ApplyPresetResult{}, nil, &IntegrationError{
				Code:    "magpie-config-invalid",
				Message: "Magpie 配置文件不可读取，无法安全切换方案",
				Cause:   err,
			}
		}
		trimmed := bytes.TrimSpace(bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF}))
		if len(trimmed) > 0 {
			if err := json.Unmarshal(trimmed, &config); err != nil || config == nil {
				return ApplyPresetResult{}, nil, &IntegrationError{
					Code:    "magpie-config-invalid",
					Message: "Magpie 配置文件损坏，无法安全切换方案",
					Cause:   err,
				}
			}
		}
	}

	beforeBytes, _ := json.Marshal(config)

	var userModes []any
	if rawModes, ok := config["scalingModes"].([]any); ok {
		for _, item := range rawModes {
			obj, ok := item.(map[string]any)
			if !ok {
				userModes = append(userModes, item)
				continue
			}
			name, _ := obj["name"].(string)
			if !strings.HasPrefix(name, magpiePresetPrefix) {
				userModes = append(userModes, obj)
			}
		}
	}

	mergedModes := make([]any, 0, len(userModes)+len(MagpiePresets))
	mergedModes = append(mergedModes, userModes...)
	for _, p := range MagpiePresets {
		mergedModes = append(mergedModes, map[string]any{
			"name":    magpiePresetPrefix + p.Option.Label,
			"effects": p.Effects,
		})
	}
	config["scalingModes"] = mergedModes

	selectedIdx := len(userModes) + presetIdx
	profiles, ok := config["profiles"].([]any)
	if !ok || len(profiles) == 0 {
		profiles = []any{map[string]any{}}
	}
	firstProfile, ok := profiles[0].(map[string]any)
	if !ok || firstProfile == nil {
		firstProfile = map[string]any{}
	}
	firstProfile["scalingMode"] = selectedIdx
	profiles[0] = firstProfile
	config["profiles"] = profiles

	afterBytes, _ := json.Marshal(config)
	changed := !bytes.Equal(beforeBytes, afterBytes)
	var pretty []byte
	if changed {
		pretty, err = json.MarshalIndent(config, "", "  ")
		if err != nil {
			return ApplyPresetResult{}, nil, err
		}
	}

	return ApplyPresetResult{
		Changed:     changed,
		ConfigPath:  configPath,
		PresetID:    presetID,
		ScalingMode: selectedIdx,
	}, pretty, nil
}
