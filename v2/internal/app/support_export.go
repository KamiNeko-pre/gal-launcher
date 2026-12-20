package app

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"gal-launcher-v2/internal/domain"
)

var shareableVersion = regexp.MustCompile(`^v?[0-9]+([.][0-9]+){1,3}(-(alpha|beta|rc)([.-]?[0-9]+)?)?$`)

// ExportSupportSummary writes a fixed, small allowlist only when the user picks
// a new file. No DB, logs, full errors, machine identifiers or paths are read.
func (s *WindowService) ExportSupportSummary() (bool, error) {
	target, err := s.c.dialogs.SaveFile("保存可分享的诊断摘要（不会上传）", "",
		"gal-launcher-diagnostic-"+time.Now().Format("20060102-150405")+".json",
		[]DialogFilter{{DisplayName: "诊断摘要 (*.json)", Pattern: "*.json"}})
	if err != nil {
		return false, domain.NewError(domain.ErrIO, "无法打开保存窗口，请重试。")
	}
	if strings.TrimSpace(target) == "" {
		return false, nil
	}
	if !strings.EqualFold(filepath.Ext(target), ".json") {
		return false, domain.NewError(domain.ErrValidation, "请选择以 .json 结尾的新文件名。")
	}
	version := "development"
	if shareableVersion.MatchString(s.c.cfg.Version) {
		version = s.c.cfg.Version
	}
	status := "ready"
	if _, blocked := s.c.requireRepo(); blocked != nil {
		switch blocked.Code {
		case domain.ErrFutureVersion, domain.ErrLibraryCorrupt, domain.ErrLibraryUnreadable:
			status = string(blocked.Code)
		default:
			status = "blocked"
		}
	}
	report := struct {
		Format         int    `json:"diagnosticFormat"`
		AppVersion     string `json:"appVersion"`
		OS             string `json:"os"`
		Architecture   string `json:"architecture"`
		LibraryStatus  string `json:"libraryStatus"`
		PortableFormat int    `json:"supportedPortableFormat"`
	}{1, version, runtime.GOOS, runtime.GOARCH, status, domain.CurrentLibraryVersion}
	out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		return false, domain.NewError(domain.ErrConflict, "同名文件已存在；请选择新名称，诊断导出不会覆盖任何文件。")
	}
	if err != nil {
		return false, domain.NewError(domain.ErrIO, "无法创建诊断文件，请选择自己的文档目录并检查写入权限。")
	}
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	writeErr := enc.Encode(report)
	closeErr := out.Close()
	if writeErr != nil || closeErr != nil {
		return false, domain.NewError(domain.ErrIO, "诊断摘要未完整写入，请勿分享该文件。请检查磁盘空间并换一个文件名重试。")
	}
	return true, nil
}
