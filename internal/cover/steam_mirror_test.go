package cover

import (
	"strings"
	"testing"
)

func TestSteamCDNMirrorFallbackURLs(t *testing.T) {
	cfURL := "https://cdn.cloudflare.steamstatic.com/steam/apps/1144400/library_hero_2x.jpg"
	mirrors := steamCDNMirrorFallbackURLs(cfURL)
	if len(mirrors) != 3 {
		t.Fatalf("expected 3 steam CDN mirrors, got %d: %+v", len(mirrors), mirrors)
	}
	if mirrors[0] != "https://media.st.dl.eccdnx.com/steam/apps/1144400/library_hero_2x.jpg" {
		t.Fatalf("expected domestic Steam CDN first, got %q", mirrors[0])
	}
	if !strings.Contains(mirrors[1], "shared.akamai.steamstatic.com/store_item_assets/steam/apps/1144400/library_hero_2x.jpg") {
		t.Fatalf("expected Akamai mirror second, got %q", mirrors[1])
	}
	if !strings.Contains(mirrors[2], "shared.fastly.steamstatic.com/store_item_assets/steam/apps/1144400/library_hero_2x.jpg") {
		t.Fatalf("expected Fastly mirror third, got %q", mirrors[2])
	}

	// Non-Steam / local test URLs must never be rewritten.
	if got := steamCDNMirrorFallbackURLs("http://127.0.0.1:8080/steam/apps/1144400/header.jpg"); len(got) != 0 {
		t.Fatalf("expected no mirrors for localhost test server, got %+v", got)
	}
}
