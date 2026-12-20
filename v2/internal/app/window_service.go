package app

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"gal-launcher-v2/internal/domain"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// MachinePreferencesPatch supports partial updates from the settings UI.
type MachinePreferencesPatch struct {
	ThemeID               *string                     `json:"themeId,omitempty"`
	DisplayLanguage       *string                     `json:"displayLanguage,omitempty"`
	StartFullscreen       *bool                       `json:"startFullscreen,omitempty"`
	CollectionScope       *string                     `json:"collectionScope,omitempty"`
	CollectionBookshelfID *string                     `json:"collectionBookshelfId,omitempty"`
	Privacy               *domain.PrivacySettings     `json:"privacy,omitempty"`
	MetadataProviders     *domain.ProviderSettings    `json:"metadataProviders,omitempty"`
	Integration           *domain.IntegrationSettings `json:"integrationSettings,omitempty"`
}

// ProviderSettingsResponse matches frontend WindowServiceAPI.getProviderSettings.
type ProviderSettingsResponse struct {
	OK         bool                    `json:"ok"`
	Configured bool                    `json:"configured"`
	Settings   domain.ProviderSettings `json:"settings"`
}

// ProviderSettingsSaveResponse matches frontend WindowServiceAPI.setProviderSettings.
type ProviderSettingsSaveResponse struct {
	OK       bool                    `json:"ok"`
	Settings domain.ProviderSettings `json:"settings"`
}

// WindowService exposes window fullscreen, machine preference, and OS path bindings.
type WindowService struct {
	c *Container
}

// ToggleFullscreen toggles Wails window fullscreen state and emits window:fullscreenChanged.
func (s *WindowService) ToggleFullscreen() (bool, error) {
	ctx := s.c.wailsContext()
	if ctx == nil {
		return false, nil
	}
	next := !wailsruntime.WindowIsFullscreen(ctx)
	if next {
		wailsruntime.WindowFullscreen(ctx)
	} else {
		wailsruntime.WindowUnfullscreen(ctx)
	}
	s.c.emitter.Emit("window:fullscreenChanged", next)
	return next, nil
}

// IsFullscreen reports whether the Wails window is currently fullscreen.
func (s *WindowService) IsFullscreen() bool {
	ctx := s.c.wailsContext()
	if ctx == nil {
		return false
	}
	return wailsruntime.WindowIsFullscreen(ctx)
}

// GetMachinePreferences loads machine-local preferences.
func (s *WindowService) GetMachinePreferences() (domain.MachinePreferences, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return domain.MachinePreferences{
			MetadataProviders: domain.DefaultProviderSettings(),
		}, bErr
	}
	return maskedPreferences(repo.GetMachinePreferences(s.c.Context()))
}

// SetMachinePreferences merges partial preference changes atomically.
func (s *WindowService) SetMachinePreferences(patch MachinePreferencesPatch) (domain.MachinePreferences, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return domain.MachinePreferences{}, bErr
	}
	apply := func(current *domain.MachinePreferences) {
		if patch.ThemeID != nil {
			current.ThemeID = strings.TrimSpace(*patch.ThemeID)
		}
		if patch.DisplayLanguage != nil {
			current.DisplayLanguage = strings.TrimSpace(*patch.DisplayLanguage)
		}
		if patch.StartFullscreen != nil {
			current.StartFullscreen = *patch.StartFullscreen
		}
		if patch.CollectionScope != nil {
			current.CollectionScope = strings.TrimSpace(*patch.CollectionScope)
		}
		if patch.CollectionBookshelfID != nil {
			current.CollectionBookshelfID = strings.TrimSpace(*patch.CollectionBookshelfID)
		}
		if patch.Privacy != nil {
			current.Privacy = domain.NormalizePrivacySettings(*patch.Privacy)
		}
		if patch.MetadataProviders != nil {
			current.MetadataProviders = mergeMaskedProviders(current.MetadataProviders, *patch.MetadataProviders)
		}
		if patch.Integration != nil {
			current.Integration = *patch.Integration
		}
	}
	if patch.MetadataProviders != nil {
		return maskedPreferences(repo.UpdateProviderPreferences(s.c.Context(), apply))
	}
	return maskedPreferences(repo.UpdateMachinePreferences(s.c.Context(), apply))
}

// GetProviderSettings returns normalized metadata/cover provider capability settings.
func (s *WindowService) GetProviderSettings() (ProviderSettingsResponse, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return ProviderSettingsResponse{}, bErr
	}
	prefs, err := repo.GetMachinePreferencesStrict(s.c.Context())
	if err != nil {
		return ProviderSettingsResponse{}, err
	}
	configured := len(prefs.MetadataProviders.Disabled) > 0 ||
		len(prefs.MetadataProviders.Priority) > 0 ||
		len(prefs.MetadataProviders.CapabilityOff) > 0
	return ProviderSettingsResponse{
		OK:         true,
		Configured: configured,
		Settings:   maskedProviders(prefs.MetadataProviders),
	}, nil
}

// SetProviderSettings persists normalized provider settings.
func (s *WindowService) SetProviderSettings(settings domain.ProviderSettings) (ProviderSettingsSaveResponse, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return ProviderSettingsSaveResponse{}, bErr
	}
	saved, err := repo.UpdateProviderPreferences(s.c.Context(), func(prefs *domain.MachinePreferences) {
		prefs.MetadataProviders = mergeMaskedProviders(prefs.MetadataProviders, settings)
	})
	if err != nil {
		return ProviderSettingsSaveResponse{}, err
	}
	return ProviderSettingsSaveResponse{
		OK:       true,
		Settings: maskedProviders(saved.MetadataProviders),
	}, nil
}

// ProviderSettingsPatch distinguishes omitted fields from an intentional clear.
type ProviderSettingsPatch struct {
	Disabled          *[]string                               `json:"disabled,omitempty"`
	Priority          *map[string]int                         `json:"priority,omitempty"`
	CapabilityOff     *map[string][]domain.MetadataCapability `json:"capabilityOff,omitempty"`
	SteamGridDBAPIKey *string                                 `json:"steamGridDBApiKey,omitempty"`
	IGDBClientID      *string                                 `json:"igdbClientId,omitempty"`
	IGDBClientSecret  *string                                 `json:"igdbClientSecret,omitempty"`
	BraveSearchAPIKey *string                                 `json:"braveSearchApiKey,omitempty"`
	GoogleCSEAPIKey   *string                                 `json:"googleCseApiKey,omitempty"`
	GoogleCSECX       *string                                 `json:"googleCseCx,omitempty"`
	CoverGatewayURL   *string                                 `json:"coverGatewayUrl,omitempty"`
	CoverGatewayToken *string                                 `json:"coverGatewayToken,omitempty"`
}

func (s *WindowService) PatchProviderSettings(patch ProviderSettingsPatch) (ProviderSettingsSaveResponse, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return ProviderSettingsSaveResponse{}, bErr
	}
	saved, err := repo.UpdateProviderPreferences(s.c.Context(), func(prefs *domain.MachinePreferences) {
		p := &prefs.MetadataProviders
		if patch.Disabled != nil {
			p.Disabled = *patch.Disabled
		}
		if patch.Priority != nil {
			p.Priority = *patch.Priority
		}
		if patch.CapabilityOff != nil {
			p.CapabilityOff = *patch.CapabilityOff
		}
		if patch.SteamGridDBAPIKey != nil && *patch.SteamGridDBAPIKey != configuredSecret {
			p.SteamGridDBAPIKey = *patch.SteamGridDBAPIKey
		}
		if patch.IGDBClientID != nil {
			p.IGDBClientID = *patch.IGDBClientID
		}
		if patch.IGDBClientSecret != nil && *patch.IGDBClientSecret != configuredSecret {
			p.IGDBClientSecret = *patch.IGDBClientSecret
		}
		if patch.BraveSearchAPIKey != nil && *patch.BraveSearchAPIKey != configuredSecret {
			p.BraveSearchAPIKey = *patch.BraveSearchAPIKey
		}
		if patch.GoogleCSEAPIKey != nil && *patch.GoogleCSEAPIKey != configuredSecret {
			p.GoogleCSEAPIKey = *patch.GoogleCSEAPIKey
		}
		if patch.GoogleCSECX != nil {
			p.GoogleCSECX = *patch.GoogleCSECX
		}
		if patch.CoverGatewayURL != nil {
			if endpointKey(p.CoverGatewayURL) != endpointKey(*patch.CoverGatewayURL) {
				p.CoverGatewayToken = ""
			}
			p.CoverGatewayURL = *patch.CoverGatewayURL
		}
		if patch.CoverGatewayToken != nil && *patch.CoverGatewayToken != configuredSecret {
			p.CoverGatewayToken = *patch.CoverGatewayToken
		}
	})
	if err != nil {
		return ProviderSettingsSaveResponse{}, err
	}
	return ProviderSettingsSaveResponse{OK: true, Settings: maskedProviders(saved.MetadataProviders)}, nil
}

// ResetUnreadableProviderCredentials requires explicit acknowledgement from the recovery UI.
func (s *WindowService) ResetUnreadableProviderCredentials(confirmed bool) error {
	if !confirmed {
		return domain.NewError(domain.ErrValidation, "请先确认仅清除资料源密钥。")
	}
	repo, blocked := s.c.requireRepo()
	if blocked != nil {
		return blocked
	}
	return repo.ResetUnreadableProviderCredentials(s.c.Context())
}

// OpenPath opens a local directory or file in Windows Explorer without executing arbitrary binaries.
func (s *WindowService) OpenPath(targetPath string) error {
	trimmed := strings.TrimSpace(targetPath)
	if trimmed == "" {
		return domain.NewError(domain.ErrValidation, "路径不能为空")
	}
	abs, err := filepath.Abs(trimmed)
	if err != nil {
		return domain.WrapError(domain.ErrPathInvalid, "open-path", "路径无效", trimmed, err)
	}
	info, err := os.Stat(abs)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return domain.NewError(domain.ErrNotFound, "找不到指定路径: "+abs)
		}
		return domain.WrapError(domain.ErrIO, "stat-open-path", "无法访问指定路径", abs, err)
	}
	if info.IsDir() {
		return exec.Command("explorer.exe", abs).Start()
	}
	return exec.Command("explorer.exe", "/select,", abs).Start()
}

// ReportFirstPaint records the frontend's initial paint mark for startup benchmarking.
func (s *WindowService) ReportFirstPaint() error {
	s.c.RecordPerfMark("first-paint-ack")
	return nil
}
