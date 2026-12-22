package updater

import (
	"fmt"
	"net/url"
	"strings"
)

const (
	DefaultRepoOwner = "KamiNeko-pre"
	DefaultRepoName  = "gal-launcher"
)

// DefaultMirrorPrefixes lists curated China/HK GitHub release acceleration prefixes
// aligned with internal/integration/tool_download.go.
var DefaultMirrorPrefixes = []string{
	"https://ghfast.top/",
	"https://gh-proxy.com/",
	"https://ghproxy.net/",
	"https://hk.gh-proxy.com/",
	"https://gh-proxy.org/",
}

// SourceCandidate describes one ordered download or metadata source URL with a user-facing label.
type SourceCandidate struct {
	URL   string
	Label string
}

// NormalizeMirrorPrefix validates and normalizes an optional custom mirror prefix.
// Only http/https origins are accepted; invalid inputs return "".
func NormalizeMirrorPrefix(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	u, err := url.Parse(trimmed)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || strings.TrimSpace(u.Host) == "" {
		return ""
	}
	if !strings.HasSuffix(trimmed, "/") {
		trimmed += "/"
	}
	return trimmed
}

// DescribeSource returns a concise Chinese label for a source URL.
func DescribeSource(rawURL string) string {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Host == "" {
		return rawURL
	}
	host := strings.ToLower(u.Hostname())
	switch host {
	case "ghfast.top":
		return "国内镜像 ghfast.top"
	case "gh-proxy.com":
		return "国内镜像 gh-proxy.com"
	case "ghproxy.net":
		return "国内镜像 ghproxy.net"
	case "hk.gh-proxy.com":
		return "香港加速镜像 hk.gh-proxy.com"
	case "gh-proxy.org":
		return "国内镜像 gh-proxy.org"
	case "github.com", "api.github.com":
		return "GitHub 官方直连"
	default:
		return "加速源 " + u.Host
	}
}

// BuildMirrorCandidates returns deduplicated candidate URLs for a GitHub resource:
// optional custom mirror -> built-in domestic mirrors -> official GitHub URL.
// If preferOfficialFirst is true, official GitHub is tried first (used for API fallback).
func BuildMirrorCandidates(rawGitHubURL, customMirror string, preferOfficialFirst bool) []SourceCandidate {
	trimmed := strings.TrimSpace(rawGitHubURL)
	if trimmed == "" {
		return nil
	}
	seen := make(map[string]struct{}, len(DefaultMirrorPrefixes)+2)
	var out []SourceCandidate
	add := func(candidateURL, labelOverride string) {
		c := strings.TrimSpace(candidateURL)
		if c == "" {
			return
		}
		if _, dup := seen[c]; dup {
			return
		}
		seen[c] = struct{}{}
		label := labelOverride
		if label == "" {
			label = DescribeSource(c)
		}
		out = append(out, SourceCandidate{URL: c, Label: label})
	}

	u, err := url.Parse(trimmed)
	isGitHub := err == nil && (strings.EqualFold(u.Hostname(), "github.com") || strings.EqualFold(u.Hostname(), "api.github.com"))

	if custom := NormalizeMirrorPrefix(customMirror); custom != "" && isGitHub {
		add(custom+trimmed, "自定义镜像 "+hostOf(custom))
	}
	if preferOfficialFirst {
		add(trimmed, "")
	}
	if isGitHub {
		for _, prefix := range DefaultMirrorPrefixes {
			add(prefix+trimmed, "")
		}
	}
	if !preferOfficialFirst {
		add(trimmed, "")
	}
	return out
}

// ValidateOfficialAssetURL ensures a release download URL belongs strictly to
// https://github.com/<owner>/<repo>/releases/download/... so an untrusted mirror
// cannot redirect binary downloads to an arbitrary domain.
func ValidateOfficialAssetURL(rawURL, owner, repo string) error {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return fmt.Errorf("下载地址格式无效: %w", err)
	}
	if u.Scheme != "https" || !strings.EqualFold(u.Hostname(), "github.com") {
		return fmt.Errorf("仅允许从 GitHub 官方发布地址下载更新")
	}
	expectedPrefix := fmt.Sprintf("/%s/%s/releases/download/", strings.ToLower(owner), strings.ToLower(repo))
	if !strings.HasPrefix(strings.ToLower(u.Path), expectedPrefix) {
		return fmt.Errorf("更新包下载地址不属于当前项目仓库")
	}
	return nil
}

func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return raw
	}
	return u.Hostname()
}
