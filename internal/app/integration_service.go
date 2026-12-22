package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/integration"
)

// IntegrationService exposes Locale Emulator, Magpie, LunaTranslator, and VirtDisk ISO bindings.
type IntegrationService struct {
	c *Container
}

// GetEnhancementTools inspects installation status for Locale Emulator, Magpie, and LunaTranslator,
// reflecting both managed installations and persisted custom executable paths.
func (s *IntegrationService) GetEnhancementTools() ([]domain.EnhancementToolStatus, error) {
	var customLE, customMagpie, customLuna string
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return nil, bErr
	}
	prefs, err := repo.GetMachinePreferences(s.c.Context())
	if err != nil {
		return nil, err
	}
	customLE = strings.TrimSpace(prefs.Integration.LocaleEmulatorPath)
	customMagpie = strings.TrimSpace(prefs.Integration.MagpiePath)
	trSettings, err := s.GetTranslatorToolSettings()
	if err != nil {
		return nil, err
	}
	customLuna = normalizeLunaToolPath(strings.TrimSpace(trSettings.LunaPath))

	toolOrder := []domain.EnhancementToolID{
		domain.ToolLocaleEmulator,
		domain.ToolMagpie,
		domain.ToolLunaTranslator,
	}
	out := make([]domain.EnhancementToolStatus, 0, len(toolOrder))
	for _, id := range toolOrder {
		st, err := s.c.Tools.Status(id)
		if err != nil {
			return nil, err
		}
		if st.Status != "available" {
			customPath := customLE
			switch id {
			case domain.ToolMagpie:
				customPath = customMagpie
			case domain.ToolLunaTranslator:
				customPath = customLuna
			}
			if customPath != "" && !s.c.Tools.IsManagedPath(customPath) {
				if customSt, selErr := s.c.Tools.SelectExisting(id, customPath); selErr == nil {
					st = customSt
				} else {
					st.ConfiguredPath = customPath
					st.Error = selErr.Error()
					var ie *integration.IntegrationError
					if errors.As(selErr, &ie) {
						st.ErrorCode = ie.Code
					}
				}
			} else if brokenPath, diagErr := s.c.Tools.DiagnoseBrokenManaged(id); diagErr != nil {
				st.ConfiguredPath = brokenPath
				st.Error = diagErr.Error()
				var ie *integration.IntegrationError
				if errors.As(diagErr, &ie) {
					st.ErrorCode = ie.Code
				}
			}
		}
		out = append(out, st)
	}
	return out, nil
}

func normalizeLunaToolPath(raw string) string {
	if raw == "" {
		return ""
	}
	if info, err := os.Stat(raw); err == nil && info.IsDir() {
		return filepath.Join(raw, "LunaTranslator.exe")
	}
	if strings.EqualFold(filepath.Base(raw), "LunaTranslator_admin.exe") {
		return filepath.Join(filepath.Dir(raw), "LunaTranslator.exe")
	}
	return raw
}

// InstallEnhancementTool installs or deploys Locale Emulator / Magpie while emitting progress,
// persisting the resolved executable path into MachinePreferences.Integration.
func (s *IntegrationService) InstallEnhancementTool(toolId domain.EnhancementToolID, localArchivePath string) (domain.EnhancementToolStatus, error) {
	st, err := s.c.Tools.Install(s.c.Context(), toolId, integration.InstallOptions{
		LocalArchivePath: strings.TrimSpace(localArchivePath),
		OnProgress: func(p domain.EnhancementToolProgress) {
			s.c.emitter.Emit("enhancement:progress", p)
		},
	})
	if err != nil {
		return st, wrapIntegrationError(err)
	}
	if st.ExecutablePath != nil && strings.TrimSpace(*st.ExecutablePath) != "" {
		if pErr := s.persistToolPath(toolId, *st.ExecutablePath); pErr != nil {
			return st, pErr
		}
	}
	return st, nil
}

// SelectExistingEnhancementTool validates, registers, and persists an existing tool executable.
func (s *IntegrationService) SelectExistingEnhancementTool(toolId domain.EnhancementToolID, executablePath string) (domain.EnhancementToolStatus, error) {
	st, err := s.c.Tools.SelectExisting(toolId, executablePath)
	if err != nil {
		return st, wrapIntegrationError(err)
	}
	if st.ExecutablePath != nil && strings.TrimSpace(*st.ExecutablePath) != "" {
		if pErr := s.persistToolPath(toolId, *st.ExecutablePath); pErr != nil {
			return st, pErr
		}
	}
	return st, nil
}

func (s *IntegrationService) persistToolPath(toolId domain.EnhancementToolID, executablePath string) error {
	trimmed := strings.TrimSpace(executablePath)
	if toolId == domain.ToolLunaTranslator {
		cur, err := s.GetTranslatorToolSettings()
		if err != nil {
			return err
		}
		cur.LunaPath = trimmed
		_, err = s.SaveTranslatorToolSettings(cur)
		return err
	}
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return bErr
	}
	_, err := repo.UpdateMachinePreferences(s.c.Context(), func(prefs *domain.MachinePreferences) {
		switch toolId {
		case domain.ToolLocaleEmulator:
			prefs.Integration.LocaleEmulatorPath = trimmed
		case domain.ToolMagpie:
			prefs.Integration.MagpiePath = trimmed
			prefs.Integration.MagpieEnabled = true
		}
	})
	return err
}

// ValidateEnhancementTool checks whether executablePath satisfies the tool's runtime requirements.
func (s *IntegrationService) ValidateEnhancementTool(toolId domain.EnhancementToolID, executablePath string) (*domain.EnhancementToolStatus, error) {
	st, err := s.c.Tools.SelectExisting(toolId, executablePath)
	if err != nil {
		return nil, wrapIntegrationError(err)
	}
	return &st, nil
}

func wrapIntegrationError(err error) error {
	if err == nil {
		return nil
	}
	var de *domain.DomainError
	if errors.As(err, &de) {
		return err
	}
	var ie *integration.IntegrationError
	if errors.As(err, &ie) && ie != nil {
		code := domain.ErrValidation
		switch ie.Code {
		case "download-http-error", "download-timeout":
			code = domain.ErrNetwork
		case "cancelled":
			code = domain.ErrCancelled
		case "local-archive-not-found", "tool-not-found", "missing-tool-dependency", "runtime-quarantined-or-missing",
			"deployment-invalid", "checksum-mismatch", "archive-list-invalid", "archive-missing-runtime",
			"locale-runtime-prep-failed", "magpie-config-invalid", "file-in-use", "permission-denied":
			code = domain.ErrIO
		case "invalid-tool-path", "unsafe-path", "archive-path-traversal", "missing-tool-path":
			code = domain.ErrPathInvalid
		}
		return domain.WrapError(code, ie.Code, ie.Message, "", ie)
	}
	return err
}

// PickEnhancementToolArchive opens a file picker for a local tool .zip archive.
func (s *IntegrationService) PickEnhancementToolArchive(toolId domain.EnhancementToolID) (*string, error) {
	title := "选择增强工具压缩包"
	switch toolId {
	case domain.ToolLocaleEmulator:
		title = "选择 Locale Emulator 压缩包"
	case domain.ToolMagpie:
		title = "选择 Magpie 压缩包"
	case domain.ToolLunaTranslator:
		title = "选择 LunaTranslator 压缩包"
	}
	selected, err := s.c.dialogs.OpenFile(title, "", []DialogFilter{
		{DisplayName: "ZIP 压缩包 (*.zip)", Pattern: "*.zip"},
	})
	if err != nil || strings.TrimSpace(selected) == "" {
		return nil, err
	}
	return &selected, nil
}

// GetMagpiePresets returns the four curated Magpie scaling presets.
func (s *IntegrationService) GetMagpiePresets() []domain.MagpiePresetOption {
	return integration.PublicMagpiePresets()
}

// MountIso mounts imagePath via Windows VirtDisk and returns a lease-tracked result.
func (s *IntegrationService) MountIso(imagePath string, purpose domain.ISOPurpose) (domain.ISOMountResult, error) {
	return s.c.ISO.Mounts().Mount(imagePath, purpose)
}

// ReleaseIso releases an ISO mount lease unless a game session is running or unconfirmed.
func (s *IntegrationService) ReleaseIso(leaseId string) domain.ISOReleaseResult {
	return s.c.ISO.Release(leaseId)
}
