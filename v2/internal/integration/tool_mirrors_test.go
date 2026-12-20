package integration

import (
	"strings"
	"testing"

	"gal-launcher-v2/internal/domain"
)

func TestAllThreeOneClickToolsHaveFiveVerifiedDomesticMirrors(t *testing.T) {
	expectedHosts := []string{
		"ghfast.top",
		"gh-proxy.com",
		"ghproxy.net",
		"hk.gh-proxy.com",
		"gh-proxy.org",
	}
	for _, id := range []domain.EnhancementToolID{
		domain.ToolLocaleEmulator,
		domain.ToolMagpie,
		domain.ToolLunaTranslator,
	} {
		def, ok := ToolDefinitions[id]
		if !ok {
			t.Fatalf("missing tool definition for %s", id)
		}
		joined := strings.Join(def.MirrorURLs, "\n")
		for _, host := range expectedHosts {
			if !strings.Contains(joined, "https://"+host+"/https://github.com/") {
				t.Fatalf("tool %s missing domestic mirror %s in %+v", id, host, def.MirrorURLs)
			}
		}
		sources := buildDownloadSources(def)
		if len(sources) < len(expectedHosts)+1 {
			t.Fatalf("tool %s expected >= %d download sources (mirrors + official), got %d", id, len(expectedHosts)+1, len(sources))
		}
		if !strings.Contains(sources[len(sources)-1].URL, "https://github.com/") {
			t.Fatalf("tool %s should keep official GitHub URL as final fallback, got %+v", id, sources[len(sources)-1])
		}
	}

	// Dynamic latest-version GitHub mirror helper must also emit all 5 verified mirrors.
	dyn := githubProxyMirrors("https://github.com/HIllya51/LunaTranslator/releases/download/v99.0/LunaTranslator_x64.zip")
	if len(dyn) != len(expectedHosts) {
		t.Fatalf("expected %d dynamic mirrors, got %d: %+v", len(expectedHosts), len(dyn), dyn)
	}
	luna := ToolDefinitions[domain.ToolLunaTranslator]
	apiJoined := strings.Join(luna.LatestReleaseAPIURLs, "\n")
	for _, host := range expectedHosts {
		if !strings.Contains(apiJoined, "https://"+host+"/https://api.github.com/") {
			t.Fatalf("LunaTranslator LatestReleaseAPIURLs missing mirror %s: %+v", host, luna.LatestReleaseAPIURLs)
		}
	}
}
