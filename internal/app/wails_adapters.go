package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"gal-launcher-v2/internal/domain"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// resolveDialogDefaultDir normalizes a file or directory path into the nearest
// existing directory acceptable to Wails' native Open/Save/Directory dialogs.
// When rawPath points to a file (existing or deleted), it opens that file's
// parent folder; if ancestor folders were moved or the drive is unavailable, it
// walks up to the nearest existing directory or falls back to "" (OS default).
func resolveDialogDefaultDir(rawPath string) string {
	trimmed := strings.TrimSpace(rawPath)
	if trimmed == "" {
		return ""
	}
	candidate := filepath.Clean(trimmed)
	if !filepath.IsAbs(candidate) {
		return ""
	}
	for {
		info, err := os.Stat(candidate)
		if err == nil && info.IsDir() {
			return candidate
		}
		parent := filepath.Dir(candidate)
		if parent == candidate {
			return ""
		}
		candidate = parent
	}
}

// EventEmitter abstracts Wails runtime event emission for headless testing.
type EventEmitter interface {
	Emit(eventName string, data ...any)
}

type noopEmitter struct{}

func (noopEmitter) Emit(string, ...any) {}

type wailsEmitter struct {
	getCtx func() context.Context
}

func (e wailsEmitter) Emit(eventName string, data ...any) {
	ctx := e.getCtx()
	if ctx == nil {
		return
	}
	wailsruntime.EventsEmit(ctx, eventName, data...)
}

// DialogFilter specifies a file extension filter for open/save dialogs.
type DialogFilter struct {
	DisplayName string
	Pattern     string
}

// DialogProvider abstracts native OS file/folder/message dialogs.
type DialogProvider interface {
	OpenFile(title, defaultDir string, filters []DialogFilter) (string, error)
	SaveFile(title, defaultDir, defaultFilename string, filters []DialogFilter) (string, error)
	OpenDirectory(title, defaultDir string) (string, error)
	ConfirmChoice(title, message string, buttons []string, defaultIdx, cancelIdx int) (int, error)
}

type wailsDialogProvider struct {
	getCtx func() context.Context
}

func (d *wailsDialogProvider) OpenFile(title, defaultDir string, filters []DialogFilter) (string, error) {
	ctx := d.getCtx()
	if ctx == nil {
		return "", domain.NewError(domain.ErrValidation, "窗口上下文尚未就绪")
	}
	wf := make([]wailsruntime.FileFilter, len(filters))
	for i, f := range filters {
		wf[i] = wailsruntime.FileFilter{DisplayName: f.DisplayName, Pattern: f.Pattern}
	}
	return wailsruntime.OpenFileDialog(ctx, wailsruntime.OpenDialogOptions{
		Title:            title,
		DefaultDirectory: resolveDialogDefaultDir(defaultDir),
		Filters:          wf,
	})
}

func (d *wailsDialogProvider) SaveFile(title, defaultDir, defaultFilename string, filters []DialogFilter) (string, error) {
	ctx := d.getCtx()
	if ctx == nil {
		return "", domain.NewError(domain.ErrValidation, "窗口上下文尚未就绪")
	}
	wf := make([]wailsruntime.FileFilter, len(filters))
	for i, f := range filters {
		wf[i] = wailsruntime.FileFilter{DisplayName: f.DisplayName, Pattern: f.Pattern}
	}
	return wailsruntime.SaveFileDialog(ctx, wailsruntime.SaveDialogOptions{
		Title:            title,
		DefaultDirectory: resolveDialogDefaultDir(defaultDir),
		DefaultFilename:  defaultFilename,
		Filters:          wf,
	})
}

func (d *wailsDialogProvider) OpenDirectory(title, defaultDir string) (string, error) {
	ctx := d.getCtx()
	if ctx == nil {
		return "", domain.NewError(domain.ErrValidation, "窗口上下文尚未就绪")
	}
	return wailsruntime.OpenDirectoryDialog(ctx, wailsruntime.OpenDialogOptions{
		Title:            title,
		DefaultDirectory: resolveDialogDefaultDir(defaultDir),
	})
}

func (d *wailsDialogProvider) ConfirmChoice(title, message string, buttons []string, defaultIdx, cancelIdx int) (int, error) {
	ctx := d.getCtx()
	if ctx == nil {
		return cancelIdx, nil
	}
	opts := wailsruntime.MessageDialogOptions{
		Type:    wailsruntime.QuestionDialog,
		Title:   title,
		Message: message,
		Buttons: buttons,
	}
	if defaultIdx >= 0 && defaultIdx < len(buttons) {
		opts.DefaultButton = buttons[defaultIdx]
	}
	if cancelIdx >= 0 && cancelIdx < len(buttons) {
		opts.CancelButton = buttons[cancelIdx]
	}
	chosen, err := wailsruntime.MessageDialog(ctx, opts)
	if err != nil {
		return cancelIdx, err
	}
	for i, b := range buttons {
		if b == chosen {
			return i, nil
		}
	}
	return cancelIdx, nil
}
