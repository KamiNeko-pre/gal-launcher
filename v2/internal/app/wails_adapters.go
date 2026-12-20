package app

import (
	"context"

	"gal-launcher-v2/internal/domain"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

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
		DefaultDirectory: defaultDir,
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
		DefaultDirectory: defaultDir,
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
		DefaultDirectory: defaultDir,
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
