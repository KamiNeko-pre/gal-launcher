package app

import (
	"os"
	"path/filepath"
	"strings"
	"sync"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/integration"
	"gal-launcher-v2/internal/metadata"
	"gal-launcher-v2/internal/win32"
)

const (
	settingKeyLLMTranslatorSettings = "llm_translator_settings"
	settingKeyTranslatorTools       = "translator_tool_settings"
)

// LLMTranslatorSettings exposes non-secret LLM translation settings to the UI.
type LLMTranslatorSettings struct {
	Enabled        bool   `json:"enabled"`
	Endpoint       string `json:"endpoint"`
	Model          string `json:"model"`
	HasAPIKey      bool   `json:"hasApiKey"`
	TargetLanguage string `json:"targetLanguage,omitempty"`
	TimeoutMs      int    `json:"timeoutMs,omitempty"`
}

// SaveLLMTranslatorSettingsRequest updates LLM translator configuration.
// APIKey is encrypted via Windows DPAPI and never logged or returned in plaintext.
type SaveLLMTranslatorSettingsRequest struct {
	Enabled        bool   `json:"enabled"`
	Endpoint       string `json:"endpoint"`
	Model          string `json:"model"`
	APIKey         string `json:"apiKey,omitempty"`
	ClearAPIKey    bool   `json:"clearApiKey,omitempty"`
	TargetLanguage string `json:"targetLanguage,omitempty"`
	TimeoutMs      int    `json:"timeoutMs,omitempty"`
}

type storedLLMTranslatorSettings struct {
	Enabled         bool   `json:"enabled"`
	Endpoint        string `json:"endpoint"`
	Model           string `json:"model"`
	EncryptedAPIKey string `json:"encryptedApiKey,omitempty"`
	TargetLanguage  string `json:"targetLanguage,omitempty"`
	TimeoutMs       int    `json:"timeoutMs,omitempty"`
}

var (
	translatorMu     sync.Mutex
	lunaLaunchTarget = win32.LaunchTarget
)

// EnsureTranslatorConfigured idempotently loads persisted LLM translator settings
// and mounts thread-safe dynamic provider/cache wrappers onto c.Metadata.Translator.
func (s *MetadataService) EnsureTranslatorConfigured() error {
	_, err := s.GetLLMTranslatorSettings()
	return err
}

// GetLLMTranslatorSettings loads LLM translation settings (without plaintext API key)
// and ensures the live c.Metadata.Translator reflects the persisted configuration and file cache.
func (s *MetadataService) GetLLMTranslatorSettings() (LLMTranslatorSettings, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return LLMTranslatorSettings{}, bErr
	}
	var stored storedLLMTranslatorSettings
	_, err := readAppSettingValue(repo, settingKeyLLMTranslatorSettings, &stored)
	if err != nil {
		return LLMTranslatorSettings{}, err
	}

	plainKey := ""
	if strings.TrimSpace(stored.EncryptedAPIKey) != "" {
		dec, decErr := win32.UnprotectBase64(stored.EncryptedAPIKey)
		if decErr != nil {
			return LLMTranslatorSettings{}, domain.WrapError(domain.ErrIO, "decrypt-llm-key", "解密已保存的 LLM API Key 失败，请重新填写或清除 API Key", "", decErr)
		}
		plainKey = dec
	}
	s.applyTranslatorConfig(stored, plainKey)

	return LLMTranslatorSettings{
		Enabled:        stored.Enabled,
		Endpoint:       stored.Endpoint,
		Model:          stored.Model,
		HasAPIKey:      strings.TrimSpace(plainKey) != "",
		TargetLanguage: stored.TargetLanguage,
		TimeoutMs:      stored.TimeoutMs,
	}, nil
}

// SaveLLMTranslatorSettings validates, DPAPI-encrypts any API key, persists settings,
// and hot-reloads c.Metadata.Translator immediately.
func (s *MetadataService) SaveLLMTranslatorSettings(req SaveLLMTranslatorSettingsRequest) (LLMTranslatorSettings, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return LLMTranslatorSettings{}, bErr
	}

	endpoint := strings.TrimSpace(req.Endpoint)
	model := strings.TrimSpace(req.Model)
	targetLang := strings.TrimSpace(req.TargetLanguage)
	if req.Enabled {
		if _, err := metadata.NormalizeChatCompletionsURL(endpoint); err != nil {
			return LLMTranslatorSettings{}, err
		}
		if model == "" {
			return LLMTranslatorSettings{}, domain.NewError(domain.ErrValidation, "启用 AI 翻译时必须填写模型名称")
		}
	} else if endpoint != "" {
		if _, err := metadata.NormalizeChatCompletionsURL(endpoint); err != nil {
			return LLMTranslatorSettings{}, err
		}
	}

	var prev storedLLMTranslatorSettings
	if _, err := readAppSettingValue(repo, settingKeyLLMTranslatorSettings, &prev); err != nil {
		return LLMTranslatorSettings{}, err
	}

	encKey := prev.EncryptedAPIKey
	plainKey := ""
	if req.ClearAPIKey {
		encKey = ""
	} else if trimmedKey := strings.TrimSpace(req.APIKey); trimmedKey != "" {
		protected, err := win32.ProtectBase64(trimmedKey)
		if err != nil {
			return LLMTranslatorSettings{}, domain.WrapError(domain.ErrIO, "encrypt-llm-key", "加密保存 API Key 失败", "", err)
		}
		encKey = protected
		plainKey = trimmedKey
	} else if encKey != "" {
		dec, decErr := win32.UnprotectBase64(encKey)
		if decErr != nil {
			return LLMTranslatorSettings{}, domain.WrapError(domain.ErrIO, "decrypt-llm-key", "解密现有 LLM API Key 失败，请重新填写或勾选清除 API Key", "", decErr)
		}
		plainKey = dec
	}

	next := storedLLMTranslatorSettings{
		Enabled:         req.Enabled,
		Endpoint:        endpoint,
		Model:           model,
		EncryptedAPIKey: encKey,
		TargetLanguage:  targetLang,
		TimeoutMs:       req.TimeoutMs,
	}
	if err := writeAppSettingValue(repo, settingKeyLLMTranslatorSettings, next); err != nil {
		return LLMTranslatorSettings{}, err
	}

	s.applyTranslatorConfig(next, plainKey)

	return LLMTranslatorSettings{
		Enabled:        next.Enabled,
		Endpoint:       next.Endpoint,
		Model:          next.Model,
		HasAPIKey:      next.EncryptedAPIKey != "",
		TargetLanguage: next.TargetLanguage,
		TimeoutMs:      next.TimeoutMs,
	}, nil
}

func (s *MetadataService) applyTranslatorConfig(cfg storedLLMTranslatorSettings, plainAPIKey string) {
	if s.c == nil || s.c.Metadata == nil || s.c.Metadata.Translator == nil {
		return
	}
	translatorMu.Lock()
	defer translatorMu.Unlock()

	cachePath := filepath.Join(s.c.userDataDir, "translation-cache.json")
	var fileCache *metadata.FileTranslationCache
	if dynCache, ok := s.c.Metadata.Translator.Cache.(*metadata.DynamicTranslationCache); ok && dynCache != nil {
		if existing, ok := dynCache.Current().(*metadata.FileTranslationCache); ok && existing != nil && existing.Path() == cachePath {
			fileCache = existing
		} else {
			fileCache = metadata.NewFileTranslationCache(cachePath, 2000)
			dynCache.Set(fileCache)
		}
	} else {
		if existing, ok := s.c.Metadata.Translator.Cache.(*metadata.FileTranslationCache); ok && existing != nil && existing.Path() == cachePath {
			fileCache = existing
		} else {
			fileCache = metadata.NewFileTranslationCache(cachePath, 2000)
		}
		s.c.Metadata.Translator.Cache = metadata.NewDynamicTranslationCache(fileCache)
	}

	var primary metadata.TranslateProvider = &metadata.GoogleTranslateProvider{Client: s.c.Net}
	var fallback metadata.TranslateProvider = &metadata.MyMemoryTranslateProvider{Client: s.c.Net}
	if cfg.Enabled && strings.TrimSpace(cfg.Endpoint) != "" && strings.TrimSpace(cfg.Model) != "" {
		primary = &metadata.LLMTranslateProvider{
			Client:    s.c.Net,
			Endpoint:  cfg.Endpoint,
			Model:     cfg.Model,
			APIKey:    plainAPIKey,
			TimeoutMs: cfg.TimeoutMs,
		}
		fallback = &metadata.GoogleTranslateProvider{Client: s.c.Net}
	}

	if dynPrimary, ok := s.c.Metadata.Translator.Primary.(*metadata.DynamicTranslateProvider); ok && dynPrimary != nil {
		dynPrimary.Set(primary)
	} else {
		s.c.Metadata.Translator.Primary = metadata.NewDynamicTranslateProvider(primary)
	}
	if dynFallback, ok := s.c.Metadata.Translator.Fallback.(*metadata.DynamicTranslateProvider); ok && dynFallback != nil {
		dynFallback.Set(fallback)
	} else {
		s.c.Metadata.Translator.Fallback = metadata.NewDynamicTranslateProvider(fallback)
	}
}

// GetTranslatorToolSettings loads LunaTranslator and TextractorCLI settings.
func (s *IntegrationService) GetTranslatorToolSettings() (integration.TranslatorToolSettings, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return integration.TranslatorToolSettings{}, bErr
	}
	var settings integration.TranslatorToolSettings
	_, err := readAppSettingValue(repo, settingKeyTranslatorTools, &settings)
	if err != nil {
		return integration.TranslatorToolSettings{}, err
	}
	return settings, nil
}

// SaveTranslatorToolSettings validates and persists LunaTranslator and TextractorCLI settings.
func (s *IntegrationService) SaveTranslatorToolSettings(settings integration.TranslatorToolSettings) (integration.TranslatorToolSettings, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return integration.TranslatorToolSettings{}, bErr
	}
	cleaned := integration.TranslatorToolSettings{
		LunaPath:             strings.TrimSpace(settings.LunaPath),
		TextractorPath:       strings.TrimSpace(settings.TextractorPath),
		AutoLaunchLuna:       settings.AutoLaunchLuna,
		AutoAttachTextractor: settings.AutoAttachTextractor,
	}
	if err := writeAppSettingValue(repo, settingKeyTranslatorTools, cleaned); err != nil {
		return integration.TranslatorToolSettings{}, err
	}
	return cleaned, nil
}

// LaunchLunaForGame starts LunaTranslator (or LunaTranslator_admin.exe when game.RunAsAdministrator
// is true) with an isolated --userconfig=<userDataDir>/luna-profiles/<gameId> directory.
func (s *IntegrationService) LaunchLunaForGame(gameId string) (integration.TranslatorLaunchResult, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return integration.TranslatorLaunchResult{}, bErr
	}
	ctx := s.c.Context()
	game, err := repo.GetGame(ctx, gameId)
	if err != nil {
		return integration.TranslatorLaunchResult{}, err
	}
	settings, err := s.GetTranslatorToolSettings()
	if err != nil {
		return integration.TranslatorLaunchResult{}, err
	}
	lunaPath := strings.TrimSpace(settings.LunaPath)
	if lunaPath == "" && s.c.Tools != nil {
		if st, stErr := s.c.Tools.Status(domain.ToolLunaTranslator); stErr == nil && st.Status == "available" && st.ExecutablePath != nil {
			lunaPath = strings.TrimSpace(*st.ExecutablePath)
		}
	}
	exePath, err := integration.ResolveLunaExecutable(lunaPath, game.RunAsAdministrator)
	if err != nil {
		return integration.TranslatorLaunchResult{}, err
	}
	profileDir, err := integration.LunaProfileDir(s.c.userDataDir, game.ID)
	if err != nil {
		return integration.TranslatorLaunchResult{}, err
	}
	if err := os.MkdirAll(profileDir, 0o755); err != nil {
		return integration.TranslatorLaunchResult{}, domain.WrapError(domain.ErrIO, "mkdir-luna-profile", "创建 LunaTranslator 配置目录失败", profileDir, err)
	}

	spec := integration.BuildLunaLaunchSpec(exePath, profileDir, game.RunAsAdministrator)
	info, err := lunaLaunchTarget(spec)
	if err != nil {
		return integration.TranslatorLaunchResult{}, err
	}
	return integration.TranslatorLaunchResult{
		Launched:       true,
		GameID:         game.ID,
		ExecutablePath: exePath,
		UserConfigDir:  profileDir,
		ProcessID:      info.ProcessID,
		RunAsAdmin:     game.RunAsAdministrator,
		Message:        "已启动 LunaTranslator（独立游戏配置）",
	}, nil
}

// ExportLunaDictionary writes `noundictconfig_ex` entries for gameId into its isolated
// LunaTranslator profile directory.
func (s *IntegrationService) ExportLunaDictionary(gameId string) (integration.ExportDictResult, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return integration.ExportDictResult{}, bErr
	}
	game, err := repo.GetGame(s.c.Context(), gameId)
	if err != nil {
		return integration.ExportDictResult{}, err
	}
	profileDir, err := integration.LunaProfileDir(s.c.userDataDir, game.ID)
	if err != nil {
		return integration.ExportDictResult{}, err
	}
	return integration.ExportLunaNounDict(profileDir, game)
}
