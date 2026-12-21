package integration

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// IsSafeArchiveEntry rejects absolute paths, drive prefixes, NUL bytes, and .. traversal.
func IsSafeArchiveEntry(entry string) bool {
	norm := strings.TrimPrefix(strings.ReplaceAll(entry, `\`, "/"), "./")
	if norm == "" || strings.ContainsRune(norm, 0) || strings.HasPrefix(norm, "/") {
		return false
	}
	if len(norm) >= 2 && ((norm[0] >= 'A' && norm[0] <= 'Z') || (norm[0] >= 'a' && norm[0] <= 'z')) && norm[1] == ':' {
		return false
	}
	parts := strings.Split(norm, "/")
	for i, part := range parts {
		if part == ".." || (part == "" && i != len(parts)-1) {
			return false
		}
	}
	return true
}

// NormalizeArchiveEntries validates all archive entries against ZipSlip traversal and returns unique file entries.
func NormalizeArchiveEntries(entries []string) ([]string, error) {
	seen := make(map[string]struct{}, len(entries))
	var out []string
	for _, raw := range entries {
		norm := strings.TrimPrefix(strings.ReplaceAll(raw, `\`, "/"), "./")
		if norm == "" {
			continue
		}
		if !IsSafeArchiveEntry(norm) {
			return nil, &IntegrationError{Code: "archive-path-traversal", Message: "Archive entry escapes the deployment directory: " + norm}
		}
		if strings.HasSuffix(norm, "/") {
			continue
		}
		if _, dup := seen[norm]; !dup {
			seen[norm] = struct{}{}
			out = append(out, norm)
		}
	}
	return out, nil
}

func findArchiveFile(entries []string, fileName string) string {
	want := strings.ToLower(strings.ReplaceAll(fileName, `\`, "/"))
	for _, e := range entries {
		if strings.ToLower(e) == want {
			return e
		}
	}
	for _, e := range entries {
		if strings.ToLower(path.Base(e)) == want {
			return e
		}
	}
	return ""
}

func findArchiveFileRelative(entries []string, baseDir, fileName string) string {
	normReq := strings.TrimPrefix(strings.ReplaceAll(fileName, `\`, "/"), "./")
	if baseDir != "" && baseDir != "." {
		joined := strings.ToLower(path.Join(baseDir, normReq))
		for _, e := range entries {
			if strings.ToLower(e) == joined {
				return e
			}
		}
	}
	return findArchiveFile(entries, normReq)
}

// PrepareMagpiePortableConfig initializes an isolated Magpie portable config/config.json,
// safely copying user presets/shortcuts when valid and ignoring corrupt global configs.
func PrepareMagpiePortableConfig(stagingRoot, explicitSourcePath, localAppData string, fsAdapter FSAdapter) error {
	if fsAdapter == nil {
		fsAdapter = OSFS{}
	}
	cfgDir, err := ResolveInside(stagingRoot, "config")
	if err != nil {
		return err
	}
	if err := fsAdapter.MkdirAll(cfgDir, 0o755); err != nil {
		return err
	}

	srcPath := strings.TrimSpace(explicitSourcePath)
	if srcPath == "" {
		if strings.TrimSpace(localAppData) == "" {
			localAppData = os.Getenv("LOCALAPPDATA")
		}
		if localAppData != "" {
			srcPath = filepath.Join(localAppData, "Magpie", "config", "v4", "config.json")
		}
	}

	config := map[string]any{}
	if srcPath != "" && fsAdapter.Exists(srcPath) {
		if raw, rErr := fsAdapter.ReadFile(srcPath); rErr == nil {
			var parsed map[string]any
			if json.Unmarshal(bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF}), &parsed) == nil && parsed != nil {
				config = parsed
			}
		}
	}
	outBytes, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return err
	}
	cfgPath, err := ResolveInside(cfgDir, "config.json")
	if err != nil {
		return err
	}
	return fsAdapter.WriteFile(cfgPath, outBytes, 0o644)
}

func extractZipSafe(zr *zip.Reader, stagingRoot string, fsAdapter FSAdapter) error {
	for _, f := range zr.File {
		norm := strings.TrimPrefix(strings.ReplaceAll(f.Name, `\`, "/"), "./")
		if norm == "" || strings.HasSuffix(norm, "/") || f.FileInfo().IsDir() {
			continue
		}
		if !IsSafeArchiveEntry(norm) {
			return &IntegrationError{Code: "archive-path-traversal", Message: "Archive entry escapes directory: " + norm}
		}
		dst, err := ResolveInside(stagingRoot, strings.Split(norm, "/")...)
		if err != nil {
			return err
		}
		if err := fsAdapter.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		data, rErr := io.ReadAll(rc)
		_ = rc.Close()
		if rErr != nil {
			return rErr
		}
		if err := fsAdapter.WriteFile(dst, data, 0o644); err != nil {
			return err
		}
	}
	return nil
}
