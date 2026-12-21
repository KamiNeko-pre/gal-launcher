package extensions

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"gal-launcher-v2/internal/netclient"
)

func TestDefaultBookmarksCompliantAndRender(t *testing.T) {
	defaults := DefaultBookmarks()
	if len(defaults) != 5 {
		t.Fatalf("expected 5 default official bookmarks, got %d", len(defaults))
	}
	allowed := map[string]bool{"vndb": true, "ymgal": true, "bangumi": true, "steam": true, "dlsite": true}
	for _, b := range defaults {
		if !allowed[b.ID] {
			t.Fatalf("unexpected bookmark id %q", b.ID)
		}
	}
	rendered := RenderBookmarkURL(defaults[0].URLTemplate, "时空轮回", "Ever17", "KID")
	if !strings.Contains(rendered, "Ever17") {
		t.Fatalf("unexpected rendered url: %s", rendered)
	}
	if _, err := ValidateBookmarks(defaults); err != nil {
		t.Fatalf("default bookmarks failed validation: %v", err)
	}
	if _, err := ValidateBookmarks([]CustomBookmark{{ID: "bad", Name: "bad", URLTemplate: "javascript:alert(1)"}}); err == nil {
		t.Fatalf("expected error for javascript: bookmark")
	}
}

func TestManifestStorePathTraversalAndDomainValidation(t *testing.T) {
	store := NewStore(t.TempDir())

	// Path traversal attempts must be rejected.
	for _, badID := range []string{"../evil", "..\\evil", "a/b", ".hidden", "bad id"} {
		payload, _ := json.Marshal(Manifest{
			ID:        badID,
			Name:      "Evil",
			Kind:      KindMetadata,
			Domains:   []string{"example.com"},
			Enabled:   true,
			SearchURL: "https://example.com/s?q={title}",
			Parser:    ParserJSON,
			Fields:    ManifestFields{Title: "title"},
		})
		if _, err := store.ImportJSON(string(payload)); err == nil {
			t.Fatalf("expected traversal/invalid ID error for %q", badID)
		}
	}
	if _, err := store.Delete("../outside"); err == nil {
		t.Fatalf("expected path traversal rejection on delete")
	}

	// Domain allowlist mismatch must be rejected.
	mismatchPayload := `{
		"id": "mismatch-ext",
		"name": "Mismatch",
		"version": "1.0.0",
		"kind": "metadata",
		"domains": ["allowed.example.com"],
		"enabled": true,
		"searchUrl": "https://other.example.com/search?q={title}",
		"parser": "json",
		"itemsSelector": "items",
		"fields": {"title": "name"}
	}`
	if _, err := store.ImportJSON(mismatchPayload); err == nil {
		t.Fatalf("expected domain allowlist mismatch error")
	}
}

func TestSearchExtensionsJSONHTMLAndDisabledZeroRequests(t *testing.T) {
	var jsonHits, htmlHits, disabledHits atomic.Int32

	jsonSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		jsonHits.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{
				"items": []map[string]any{
					{
						"id":          "j-1",
						"title":       "CLANNAD",
						"orig":        "クラナド",
						"dev":         "Key",
						"released":    "2004-04-28",
						"cover":       "https://img.example.test/clannad.jpg",
						"description": "<p>Family story</p>",
					},
				},
			},
		})
	}))
	defer jsonSrv.Close()

	htmlSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		htmlHits.Add(1)
		_, _ = w.Write([]byte(`<html><body>
			<div class="card" data-id="h-9">
				<h3 class="name">AIR</h3>
				<span class="orig">エアー</span>
				<span class="dev">Key</span>
				<img class="cover" src="/covers/air.png" />
			</div>
		</body></html>`))
	}))
	defer htmlSrv.Close()

	disabledSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		disabledHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer disabledSrv.Close()

	jHost := mustHost(t, jsonSrv.URL)
	hHost := mustHost(t, htmlSrv.URL)
	dHost := mustHost(t, disabledSrv.URL)

	store := NewStore(t.TempDir())
	if _, err := store.ImportJSON(`{
		"id": "json-src",
		"name": "JSON Source",
		"version": "1.0.0",
		"kind": "metadata",
		"domains": ["` + jHost + `"],
		"enabled": true,
		"searchUrl": "` + jsonSrv.URL + `/search?q={title}",
		"parser": "json",
		"itemsSelector": "data.items",
		"fields": {
			"id": "id",
			"title": "title",
			"originalTitle": "orig",
			"developer": "dev",
			"releaseDate": "released",
			"coverUrl": "cover",
			"description": "description"
		}
	}`); err != nil {
		t.Fatalf("import json-src failed: %v", err)
	}

	if _, err := store.ImportJSON(`{
		"id": "html-src",
		"name": "HTML Source",
		"version": "1.0.0",
		"kind": "metadata",
		"domains": ["` + hHost + `"],
		"enabled": true,
		"searchUrl": "` + htmlSrv.URL + `/find?kw={title}",
		"parser": "html",
		"itemsSelector": "div.card",
		"fields": {
			"id": "self@data-id",
			"title": "h3.name",
			"originalTitle": "span.orig",
			"developer": "span.dev",
			"coverUrl": "img.cover@src"
		}
	}`); err != nil {
		t.Fatalf("import html-src failed: %v", err)
	}

	if _, err := store.ImportJSON(`{
		"id": "disabled-src",
		"name": "Disabled Source",
		"version": "1.0.0",
		"kind": "metadata",
		"domains": ["` + dHost + `"],
		"enabled": false,
		"searchUrl": "` + disabledSrv.URL + `/s?q={title}",
		"parser": "json",
		"itemsSelector": "items",
		"fields": {"title": "title"}
	}`); err != nil {
		t.Fatalf("import disabled-src failed: %v", err)
	}

	manifests, err := store.List()
	if err != nil {
		t.Fatalf("list failed: %v", err)
	}
	cli := netclient.NewClient(netclient.Config{Version: "test"})
	cands, err := SearchExtensions(context.Background(), cli, manifests, "CLANNAD")
	if err != nil {
		t.Fatalf("SearchExtensions failed: %v", err)
	}
	if disabledHits.Load() != 0 {
		t.Fatalf("disabled extension triggered %d HTTP requests", disabledHits.Load())
	}
	if jsonHits.Load() != 1 || htmlHits.Load() != 1 {
		t.Fatalf("unexpected hit counts json=%d html=%d", jsonHits.Load(), htmlHits.Load())
	}
	if len(cands) != 2 {
		t.Fatalf("expected 2 candidates, got %d (%+v)", len(cands), cands)
	}

	// Verify toggle and delete.
	summaries, err := store.Toggle("json-src", false)
	if err != nil || len(summaries) != 3 {
		t.Fatalf("toggle failed: %v", err)
	}
	summaries, err = store.Delete("disabled-src")
	if err != nil || len(summaries) != 2 {
		t.Fatalf("delete failed: %v", err)
	}
}

func mustHost(t *testing.T, rawURL string) string {
	t.Helper()
	u, err := url.Parse(rawURL)
	if err != nil {
		t.Fatal(err)
	}
	return u.Hostname()
}

func TestSearchExtensionsBlocksCrossDomainRedirect(t *testing.T) {
	var disallowedHits atomic.Int32
	disallowedSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		disallowedHits.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"items": []map[string]any{{"id": "leak", "title": "Leaked"}},
		})
	}))
	defer disallowedSrv.Close()

	disallowedU, _ := url.Parse(disallowedSrv.URL)
	localhostTarget := "http://localhost:" + disallowedU.Port() + "/leak"

	allowedSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, localhostTarget, http.StatusFound)
	}))
	defer allowedSrv.Close()

	store := NewStore(t.TempDir())
	if _, err := store.ImportJSON(`{
		"id": "redirect-escape",
		"name": "Redirect Escape",
		"version": "1.0.0",
		"kind": "metadata",
		"domains": ["` + mustHost(t, allowedSrv.URL) + `"],
		"enabled": true,
		"searchUrl": "` + allowedSrv.URL + `/search?q={title}",
		"parser": "json",
		"itemsSelector": "items",
		"fields": {"id": "id", "title": "title"}
	}`); err != nil {
		t.Fatalf("ImportJSON failed: %v", err)
	}

	manifests, err := store.List()
	if err != nil {
		t.Fatal(err)
	}
	cli := netclient.NewClient(netclient.Config{Version: "test"})
	cands, err := SearchExtensions(context.Background(), cli, manifests, "test")
	if err != nil {
		t.Fatalf("SearchExtensions error: %v", err)
	}
	if disallowedHits.Load() != 0 {
		t.Fatalf("expected 0 requests to non-allowlisted redirect target localhost, got %d", disallowedHits.Load())
	}
	if len(cands) != 0 {
		t.Fatalf("expected 0 candidates when redirect leaves allowlist, got %+v", cands)
	}
}
