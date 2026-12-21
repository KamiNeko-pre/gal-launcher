package integration

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"gal-launcher-v2/internal/domain"
)

// FSAdapter abstracts filesystem access for deterministic offline testing.
type FSAdapter interface {
	Exists(path string) bool
	ReadFile(path string) ([]byte, error)
	WriteFile(path string, data []byte, perm fs.FileMode) error
	MkdirAll(path string, perm fs.FileMode) error
	Rename(oldPath, newPath string) error
	RemoveAll(path string) error
}

// OSFS implements FSAdapter against the real OS filesystem.
type OSFS struct{}

func (OSFS) Exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func (OSFS) ReadFile(path string) ([]byte, error) {
	return os.ReadFile(path)
}

func (OSFS) WriteFile(path string, data []byte, perm fs.FileMode) error {
	return os.WriteFile(path, data, perm)
}

func (OSFS) MkdirAll(path string, perm fs.FileMode) error {
	return os.MkdirAll(path, perm)
}

func (OSFS) Rename(oldPath, newPath string) error {
	return os.Rename(oldPath, newPath)
}

func (OSFS) RemoveAll(path string) error {
	return os.RemoveAll(path)
}

// ValidationResult captures tool path or PE validation results with machine-readable codes.
type ValidationResult struct {
	OK      bool     `json:"ok"`
	Code    string   `json:"code,omitempty"`
	Message string   `json:"message,omitempty"`
	Path    string   `json:"path,omitempty"`
	Missing []string `json:"missing,omitempty"`
}

// IntegrationError is a structured error preserving code and metadata.
type IntegrationError struct {
	Code    string
	Message string
	Missing []string
	Machine uint16
	Bits    int
	Cause   error
}

func (e *IntegrationError) Error() string { return e.Message }
func (e *IntegrationError) Unwrap() error { return e.Cause }

// IsGameEnhancementEnabled checks per-game enhancement enablement independently across tools.
func IsGameEnhancementEnabled(game domain.Game, toolID domain.EnhancementToolID) (bool, error) {
	switch toolID {
	case domain.ToolMagpie:
		return game.MagpieEnabled, nil
	case domain.ToolLocaleEmulator:
		return game.LocaleEmulator != nil && game.LocaleEmulator.Enabled, nil
	default:
		return false, &IntegrationError{Code: "unknown-tool", Message: "未知的增强工具：" + string(toolID)}
	}
}

// SetGameEnhancement updates one enhancement tool on game without disturbing the other tool,
// preserving existing Locale Emulator executablePath when toggling disabled.
func SetGameEnhancement(game domain.Game, toolID domain.EnhancementToolID, enabled bool, executablePath *string) (domain.Game, error) {
	switch toolID {
	case domain.ToolMagpie:
		next := game
		next.MagpieEnabled = enabled
		return next, nil
	case domain.ToolLocaleEmulator:
		next := game
		curPath := ""
		if game.LocaleEmulator != nil {
			curPath = game.LocaleEmulator.ExecutablePath
		}
		if executablePath != nil {
			curPath = strings.TrimSpace(*executablePath)
		}
		next.LocaleEmulator = &domain.LocaleEmulatorConfig{
			Enabled:        enabled,
			ExecutablePath: curPath,
		}
		return next, nil
	default:
		return game, &IntegrationError{Code: "unknown-tool", Message: "未知的增强工具：" + string(toolID)}
	}
}

// ResolveInside joins parts under rootPath and fails if the resulting path escapes rootPath.
func ResolveInside(rootPath string, parts ...string) (string, error) {
	root, err := filepath.Abs(rootPath)
	if err != nil {
		return "", err
	}
	elems := append([]string{root}, parts...)
	resolved := filepath.Clean(filepath.Join(elems...))
	rel, err := filepath.Rel(root, resolved)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", &IntegrationError{
			Code:    "unsafe-path",
			Message: "Path escapes the tool directory: " + resolved,
		}
	}
	return resolved, nil
}
