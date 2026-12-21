package extensions

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/netclient"
)

func TestResolveBookmarkURLOfflineAndKnownSites(t *testing.T) {
	cases := []struct {
		name         string
		input        string
		wantContains string
		wantKind     string
		wantName     string
	}{
		{
			name:         "preserves query parameters and drops page",
			input:        "https://example-gal.org/catalog?type=vn&q=Ever17&page=2",
			wantContains: "q={originalTitle}",
			wantKind:     "query_param",
			wantName:     "Example-gal",
		},
		{
			name:         "search path extraction for bangumi",
			input:        "https://bgm.tv/subject_search/%E6%97%B6%E7%A9%BA%E8%BD%AE%E5%9B%9E?cat=4&page=3",
			wantContains: "https://bgm.tv/subject_search/{title}?cat=4",
			wantKind:     "search_path",
			wantName:     "Bangumi",
		},
		{
			name:         "dlsite keyword path",
			input:        "https://www.dlsite.com/pro/fsr/=/language/jp/keyword/%E6%B2%99%E8%80%B6%E3%81%AE%E5%94%84",
			wantContains: "/keyword/{originalTitle}",
			wantKind:     "search_path",
			wantName:     "DLsite",
		},
		{
			name:         "game detail page maps known site vndb",
			input:        "https://vndb.org/v17",
			wantContains: "https://vndb.org/v?sq={originalTitle}",
			wantKind:     "known_site",
			wantName:     "VNDB",
		},
		{
			name:         "game detail page maps known site steam",
			input:        "https://store.steampowered.com/app/324160/CLANNAD/",
			wantContains: "https://store.steampowered.com/search/?term={title}",
			wantKind:     "known_site",
			wantName:     "Steam",
		},
		{
			name:         "dlsite game page preserves maniax channel",
			input:        "https://www.dlsite.com/maniax/work/=/product_id/RJ012345.html",
			wantContains: "https://www.dlsite.com/maniax/fsr/=/language/jp/keyword/{originalTitle}",
			wantKind:     "known_site",
			wantName:     "DLsite",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ResolveBookmarkURL(context.Background(), nil, tc.input)
			if err != nil {
				t.Fatalf("ResolveBookmarkURL(%q) error = %v", tc.input, err)
			}
			if got.SourceKind != tc.wantKind {
				t.Fatalf("sourceKind = %q, want %q (%+v)", got.SourceKind, tc.wantKind, got)
			}
			if !strings.Contains(got.URLTemplate, tc.wantContains) {
				t.Fatalf("urlTemplate = %q, want contains %q", got.URLTemplate, tc.wantContains)
			}
			if tc.wantName != "" && got.Name != tc.wantName {
				t.Fatalf("name = %q, want %q", got.Name, tc.wantName)
			}
		})
	}
}

func TestResolveBookmarkURLProbesArbitraryGamePageHTML(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/opensearch.xml":
			w.Header().Set("Content-Type", "application/opensearchdescription+xml")
			_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<OpenSearchDescription xmlns="http://a9.com/-/spec/opensearch/1.1/">
  <ShortName>Visual Novel Archive</ShortName>
  <Url type="text/html" template="` + srv.URL + `/games/search?word={searchTerms}&amp;mode=title" />
</OpenSearchDescription>`))
		case "/game/123":
			_, _ = w.Write([]byte(`<!doctype html><html><head>
<title>Clannad - Visual Novel Archive</title>
<link rel="search" type="application/opensearchdescription+xml" href="/opensearch.xml" />
</head><body><h1>Clannad</h1></body></html>`))
		case "/blog/post-42":
			_, _ = w.Write([]byte(`<!doctype html><html><head>
<meta property="og:site_name" content="月下游戏小站" />
<script type="application/ld+json">
{"@context":"https://schema.org","@type":"WebSite","potentialAction":{"@type":"SearchAction","target":"` + srv.URL + `/find?kw={search_term_string}"}}
</script>
</head><body></body></html>`))
		case "/forum/topic-99":
			_, _ = w.Write([]byte(`<!doctype html><html><head>
<title>White Album 2 | Galgame Forum</title>
</head><body>
<form role="search" action="/member/browse" method="get">
  <input type="hidden" name="cat" value="vn" />
  <input type="search" name="keyword" placeholder="搜索作品..." />
</form>
</body></html>`))
		case "/spa-no-search":
			_, _ = w.Write([]byte(`<!doctype html><html><head><title>Dynamic SPA</title></head><body><div id="app"></div></body></html>`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cli := netclient.NewClient(netclient.Config{Version: "test"})

	// 1. OpenSearch XML probe
	osRes, err := ResolveBookmarkURL(context.Background(), cli, srv.URL+"/game/123")
	if err != nil {
		t.Fatalf("opensearch resolve failed: %v", err)
	}
	if osRes.SourceKind != "opensearch" || osRes.Name != "Visual Novel Archive" || !strings.Contains(osRes.URLTemplate, "/games/search?word={originalTitle}") {
		t.Fatalf("unexpected opensearch result: %+v", osRes)
	}

	// 2. Schema.org JSON-LD SearchAction probe
	schemaRes, err := ResolveBookmarkURL(context.Background(), cli, srv.URL+"/blog/post-42")
	if err != nil {
		t.Fatalf("schema resolve failed: %v", err)
	}
	if schemaRes.SourceKind != "schema_org" || schemaRes.Name != "月下游戏小站" || schemaRes.URLTemplate != srv.URL+"/find?kw={originalTitle}" {
		t.Fatalf("unexpected schema result: %+v", schemaRes)
	}

	// 3. Static HTML <form> with hidden inputs
	formRes, err := ResolveBookmarkURL(context.Background(), cli, srv.URL+"/forum/topic-99")
	if err != nil {
		t.Fatalf("html form resolve failed: %v", err)
	}
	if formRes.SourceKind != "html_form" || formRes.Name != "Galgame Forum" || !strings.Contains(formRes.URLTemplate, "/member/browse?") || !strings.Contains(formRes.URLTemplate, "cat=vn") || !strings.Contains(formRes.URLTemplate, "keyword={originalTitle}") {
		t.Fatalf("unexpected html form result: %+v", formRes)
	}

	// 4. Explicit no-match actionable error on SPA with no static search form
	if _, err := ResolveBookmarkURL(context.Background(), cli, srv.URL+"/spa-no-search"); err == nil {
		t.Fatalf("expected ErrNoMatch for SPA page without static search endpoint")
	} else if code, ok := domain.ErrorCodeOf(err); !ok || code != domain.ErrNoMatch {
		t.Fatalf("expected ErrNoMatch, got %v", err)
	}
}
