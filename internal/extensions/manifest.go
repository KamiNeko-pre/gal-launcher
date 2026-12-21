package extensions

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"

	"gal-launcher-v2/internal/domain"
)

var reSafeID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$`)

// ValidateSafeID ensures an extension or bookmark ID contains only safe filename characters.
func ValidateSafeID(id string) (string, error) {
	trimmed := strings.TrimSpace(id)
	if !reSafeID.MatchString(trimmed) {
		return "", domain.NewError(domain.ErrPathInvalid, "扩展 ID 仅允许字母、数字、下划线和连字符，且不能包含路径分隔符")
	}
	return trimmed, nil
}

// SafeExtensionPath resolves <baseDir>/<safeId>.json with strict traversal prevention.
func SafeExtensionPath(baseDir, id string) (string, error) {
	safeID, err := ValidateSafeID(id)
	if err != nil {
		return "", err
	}
	absBase, err := filepath.Abs(strings.TrimSpace(baseDir))
	if err != nil {
		return "", domain.WrapError(domain.ErrPathInvalid, "ext-base", "扩展目录无效", baseDir, err)
	}
	target := filepath.Join(absBase, safeID+".json")
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return "", domain.WrapError(domain.ErrPathInvalid, "ext-target", "扩展路径无效", target, err)
	}
	rel, err := filepath.Rel(absBase, absTarget)
	if err != nil || rel != safeID+".json" || filepath.Dir(absTarget) != absBase {
		return "", domain.NewError(domain.ErrPathInvalid, "检测到非法扩展路径穿越")
	}
	return absTarget, nil
}

// HostMatchesAllowlist verifies that host is non-empty and matches one of the declared domains.
func HostMatchesAllowlist(host string, domains []string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "" {
		return false
	}
	for _, raw := range domains {
		d := strings.ToLower(strings.TrimSpace(raw))
		d = strings.TrimPrefix(d, ".")
		if d == "" || strings.ContainsAny(d, "*/\\: ") {
			continue
		}
		if h == d || strings.HasSuffix(h, "."+d) {
			return true
		}
	}
	return false
}

// ValidateManifest validates Extension Manifest v1 fields and domain allowlist constraints.
func ValidateManifest(m Manifest) (Manifest, error) {
	safeID, err := ValidateSafeID(m.ID)
	if err != nil {
		return Manifest{}, err
	}
	m.ID = safeID
	m.Name = strings.TrimSpace(m.Name)
	if m.Name == "" {
		return Manifest{}, domain.NewError(domain.ErrValidation, "扩展名称不能为空")
	}
	m.Version = strings.TrimSpace(m.Version)
	if m.Version == "" {
		m.Version = "1.0.0"
	}

	m.Kind = strings.ToLower(strings.TrimSpace(m.Kind))
	switch m.Kind {
	case KindBookmark, KindMetadata, KindCover:
	default:
		return Manifest{}, domain.NewError(domain.ErrValidation, "不支持的扩展类型: "+m.Kind)
	}

	cleanDomains := make([]string, 0, len(m.Domains))
	seenDom := make(map[string]struct{})
	for _, raw := range m.Domains {
		d := strings.ToLower(strings.TrimSpace(raw))
		if d == "" || strings.ContainsAny(d, "*?/\\:@ ") || !strings.Contains(d, ".") {
			return Manifest{}, domain.NewError(domain.ErrValidation, "扩展域名白名单格式无效: "+raw)
		}
		if _, dup := seenDom[d]; !dup {
			seenDom[d] = struct{}{}
			cleanDomains = append(cleanDomains, d)
		}
	}
	if len(cleanDomains) == 0 {
		return Manifest{}, domain.NewError(domain.ErrValidation, "扩展必须声明至少一个允许访问的域名")
	}
	m.Domains = cleanDomains

	m.SearchURL = strings.TrimSpace(m.SearchURL)
	if err := validateURLTemplate(m.SearchURL); err != nil {
		return Manifest{}, err
	}
	sampleURL, err := url.Parse(replaceTemplateVars(m.SearchURL, "sample", "sample", "sample"))
	if err != nil || !HostMatchesAllowlist(sampleURL.Hostname(), m.Domains) {
		return Manifest{}, domain.NewError(domain.ErrValidation, "searchUrl 的域名必须包含在声明的 domains 白名单内")
	}

	method := strings.ToUpper(strings.TrimSpace(m.Method))
	if method == "" {
		method = http.MethodGet
	}
	if method != http.MethodGet && method != http.MethodPost {
		return Manifest{}, domain.NewError(domain.ErrValidation, "扩展仅支持 GET 或 POST 请求方法")
	}
	m.Method = method

	m.Parser = strings.ToLower(strings.TrimSpace(m.Parser))
	if m.Parser == "" && m.Kind == KindBookmark {
		m.Parser = ParserJSON
	}
	if m.Parser != ParserJSON && m.Parser != ParserHTML {
		return Manifest{}, domain.NewError(domain.ErrValidation, "扩展解析器仅支持 json 或 html")
	}
	if m.Kind != KindBookmark {
		if strings.TrimSpace(m.ItemsSelector) == "" && m.Parser == ParserHTML {
			return Manifest{}, domain.NewError(domain.ErrValidation, "HTML 扩展必须指定 itemsSelector")
		}
		if strings.TrimSpace(m.Fields.Title) == "" && m.Kind == KindMetadata {
			return Manifest{}, domain.NewError(domain.ErrValidation, "资料扩展必须指定 fields.title 选择器")
		}
		if strings.TrimSpace(m.Fields.CoverURL) == "" && m.Kind == KindCover {
			return Manifest{}, domain.NewError(domain.ErrValidation, "封面扩展必须指定 fields.coverUrl 选择器")
		}
	}
	return m, nil
}

// Store manages declarative Extension Manifest v1 files under <userDataDir>/extensions/.
type Store struct {
	mu  sync.RWMutex
	dir string
}

// NewStore creates a Store rooted at <userDataDir>/extensions.
func NewStore(userDataDir string) *Store {
	return &Store{
		dir: filepath.Join(strings.TrimSpace(userDataDir), "extensions"),
	}
}

// Dir returns the extensions directory path.
func (s *Store) Dir() string {
	return s.dir
}

// ImportJSON validates and atomically writes an Extension Manifest v1 JSON document.
func (s *Store) ImportJSON(jsonContent string) (Summary, error) {
	var raw Manifest
	if err := json.Unmarshal([]byte(jsonContent), &raw); err != nil {
		return Summary{}, domain.WrapError(domain.ErrValidation, "parse-extension", "扩展 JSON 解析失败", "", err)
	}
	manifest, err := ValidateManifest(raw)
	if err != nil {
		return Summary{}, err
	}
	target, err := SafeExtensionPath(s.dir, manifest.ID)
	if err != nil {
		return Summary{}, err
	}
	if err := s.writeManifestAtomic(target, manifest); err != nil {
		return Summary{}, err
	}
	return manifest.ToSummary(), nil
}

// List loads all valid extension manifests sorted by ID.
func (s *Store) List() ([]Manifest, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	entries, err := os.ReadDir(s.dir)
	if err != nil {
		if os.IsNotExist(err) {
			return []Manifest{}, nil
		}
		return nil, domain.WrapError(domain.ErrIO, "read-extensions", "读取扩展目录失败", s.dir, err)
	}

	out := make([]Manifest, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".json") {
			continue
		}
		id := strings.TrimSuffix(entry.Name(), filepath.Ext(entry.Name()))
		if _, err := ValidateSafeID(id); err != nil {
			continue
		}
		path, err := SafeExtensionPath(s.dir, id)
		if err != nil {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var m Manifest
		if err := json.Unmarshal(data, &m); err != nil {
			continue
		}
		valid, err := ValidateManifest(m)
		if err != nil {
			continue
		}
		out = append(out, valid)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// ListSummaries returns UI-safe extension summaries sorted by ID.
func (s *Store) ListSummaries() ([]Summary, error) {
	list, err := s.List()
	if err != nil {
		return nil, err
	}
	out := make([]Summary, 0, len(list))
	for _, m := range list {
		out = append(out, m.ToSummary())
	}
	return out, nil
}

// Toggle updates the Enabled state of extension id and returns updated summaries.
func (s *Store) Toggle(id string, enabled bool) ([]Summary, error) {
	target, err := SafeExtensionPath(s.dir, id)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	data, err := os.ReadFile(target)
	s.mu.Unlock()
	if err != nil {
		if os.IsNotExist(err) {
			return nil, domain.NewError(domain.ErrNotFound, "扩展不存在: "+id)
		}
		return nil, domain.WrapError(domain.ErrIO, "read-extension", "读取扩展失败", target, err)
	}
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, domain.WrapError(domain.ErrValidation, "parse-extension", "扩展文件损坏", target, err)
	}
	m.Enabled = enabled
	valid, err := ValidateManifest(m)
	if err != nil {
		return nil, err
	}
	if err := s.writeManifestAtomic(target, valid); err != nil {
		return nil, err
	}
	return s.ListSummaries()
}

// Delete removes extension id from disk and returns updated summaries.
func (s *Store) Delete(id string) ([]Summary, error) {
	target, err := SafeExtensionPath(s.dir, id)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	err = os.Remove(target)
	s.mu.Unlock()
	if err != nil && !os.IsNotExist(err) {
		return nil, domain.WrapError(domain.ErrIO, "delete-extension", "删除扩展失败", target, err)
	}
	return s.ListSummaries()
}

func (s *Store) writeManifestAtomic(target string, m Manifest) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return domain.WrapError(domain.ErrIO, "mkdir-extensions", "创建扩展目录失败", s.dir, err)
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.dir, "ext-*.tmp")
	if err != nil {
		return domain.WrapError(domain.ErrIO, "temp-extension", "写入扩展临时文件失败", s.dir, err)
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, target); err != nil {
		_ = os.Remove(tmpName)
		return domain.WrapError(domain.ErrIO, "save-extension", "保存扩展文件失败", target, err)
	}
	return nil
}
