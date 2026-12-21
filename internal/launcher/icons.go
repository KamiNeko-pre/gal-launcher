package launcher

import (
	"fmt"
	"net/url"
	"path/filepath"
	"strings"

	"gal-launcher-v2/internal/domain"
)

type launchTypeInfo struct {
	Extension    string
	FileType     domain.LaunchFileType
	Kind         string
	Label        string
	FallbackKind string
}

var launchTypeMap = map[string]launchTypeInfo{
	".exe": {Extension: ".exe", FileType: domain.LaunchFileEXE, Kind: "exe", Label: "应用程序", FallbackKind: "application"},
	".lnk": {Extension: ".lnk", FileType: domain.LaunchFileLNK, Kind: "shortcut", Label: "快捷方式", FallbackKind: "shortcut"},
	".bat": {Extension: ".bat", FileType: domain.LaunchFileBAT, Kind: "script", Label: "批处理脚本", FallbackKind: "script"},
	".cmd": {Extension: ".cmd", FileType: domain.LaunchFileCMD, Kind: "script", Label: "命令脚本", FallbackKind: "script"},
}

// LaunchIconPlan describes candidate paths to inspect for icon extraction.
type LaunchIconPlan struct {
	Metadata       domain.LaunchIconMetadata
	Kind           string
	FallbackKind   string
	IconCandidates []string
	PrimarySource  string
	FallbackSource string
}

// BuildLaunchIconPlan resolves file metadata, shortcut target (for .lnk), and candidate icon paths.
func BuildLaunchIconPlan(filePath string, fsAdapter FSAdapter, readShortcut ShortcutReader) LaunchIconPlan {
	if fsAdapter == nil {
		fsAdapter = OSFS{}
	}
	cleaned := strings.TrimSpace(filePath)
	fileName := filepath.Base(cleaned)
	if cleaned == "" {
		fileName = ""
	}
	ext := strings.ToLower(filepath.Ext(fileName))
	info, known := launchTypeMap[ext]
	if !known {
		info = launchTypeInfo{
			Extension:    ext,
			FileType:     domain.LaunchFileUnknown,
			Kind:         "unknown",
			Label:        "文件",
			FallbackKind: "file",
		}
	}

	meta := domain.LaunchIconMetadata{
		FileName: fileName,
		FileType: info.FileType,
	}
	if cleaned != "" {
		if st, err := fsAdapter.Stat(cleaned); err == nil && st != nil {
			meta.Exists = true
			size := st.Size()
			mtime := st.ModTime().UnixMilli()
			meta.FileSize = &size
			meta.ModifiedAt = &mtime
		}
	}

	plan := LaunchIconPlan{
		Metadata:     meta,
		Kind:         info.Kind,
		FallbackKind: info.FallbackKind,
	}
	if !known || cleaned == "" {
		return plan
	}

	switch info.Kind {
	case "shortcut":
		if readShortcut == nil {
			msg := "当前环境不提供快捷方式读取器"
			plan.Metadata.ShortcutError = &msg
		} else {
			sc, err := readShortcut(cleaned)
			if err != nil {
				msg := err.Error()
				plan.Metadata.ShortcutError = &msg
			} else {
				if t := strings.TrimSpace(sc.TargetPath); t != "" {
					plan.Metadata.TargetPath = &t
				}
				if a := strings.TrimSpace(sc.Arguments); a != "" {
					plan.Metadata.TargetArguments = &a
				}
				if w := strings.TrimSpace(sc.WorkingDirectory); w != "" {
					plan.Metadata.TargetWorkingDirectory = &w
				}
			}
		}

		if plan.Metadata.TargetPath != nil {
			if _, err := fsAdapter.Stat(*plan.Metadata.TargetPath); err == nil {
				plan.IconCandidates = []string{*plan.Metadata.TargetPath, cleaned}
				plan.PrimarySource = "shortcut-target"
				plan.FallbackSource = "shortcut-file"
				return plan
			}
		}
		plan.IconCandidates = []string{cleaned}
		plan.PrimarySource = "shortcut-file"
	case "exe":
		plan.IconCandidates = []string{cleaned}
		plan.PrimarySource = "exe-file"
	case "script":
		plan.IconCandidates = []string{cleaned}
		plan.PrimarySource = "script-association"
	}
	return plan
}

// FallbackSVGDataURL generates a deterministic SVG badge icon when native extraction fails.
func FallbackSVGDataURL(kind string) string {
	glyph := "·"
	fill := "#9a6cf2"
	fontSize := 28
	switch kind {
	case "shortcut":
		glyph = "↗"
		fill = "#7c5cff"
	case "script":
		glyph = ">_"
		fill = "#4b9cff"
		fontSize = 20
	case "application":
		glyph = "◆"
		fill = "#9a6cf2"
	}
	svg := fmt.Sprintf(
		`<svg xmlns="http://www.w3.org/2000/svg" width="64" height="64" viewBox="0 0 64 64"><rect x="4" y="4" width="56" height="56" rx="12" fill="%s"/><text x="32" y="40" text-anchor="middle" font-family="Segoe UI,Arial,sans-serif" font-size="%d" font-weight="700" fill="#fff">%s</text></svg>`,
		fill, fontSize, glyph,
	)
	return "data:image/svg+xml," + url.PathEscape(svg)
}

// ReadLaunchIconMetadata extracts an icon data URL for filePath with clean fallback to SVG.
func ReadLaunchIconMetadata(filePath string, fsAdapter FSAdapter, readShortcut ShortcutReader, extractIcon IconExtractor) domain.LaunchIconMetadata {
	plan := BuildLaunchIconPlan(filePath, fsAdapter, readShortcut)
	if extractIcon != nil {
		for idx, candidate := range plan.IconCandidates {
			dataURL, err := extractIcon(candidate)
			if err == nil && strings.HasPrefix(dataURL, "data:") {
				source := plan.PrimarySource
				if idx > 0 && plan.FallbackSource != "" {
					source = plan.FallbackSource
				}
				plan.Metadata.IconDataUrl = dataURL
				plan.Metadata.IconSource = source
				plan.Metadata.IconFallback = false
				return plan.Metadata
			}
		}
	}

	plan.Metadata.IconDataUrl = FallbackSVGDataURL(plan.FallbackKind)
	plan.Metadata.IconSource = "fallback"
	plan.Metadata.IconFallback = true
	return plan.Metadata
}
