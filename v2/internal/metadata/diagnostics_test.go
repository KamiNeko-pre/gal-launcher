package metadata

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/netclient"
)

func TestSearchCandidatesWithDiagnostics_FailuresAndGenuineNoMatch(t *testing.T) {
	var mode string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch mode {
		case "all_429":
			w.WriteHeader(http.StatusTooManyRequests)
		case "genuine_empty":
			if r.URL.Path == "/kana/vn" {
				_ = json.NewEncoder(w).Encode(map[string]any{"results": []any{}})
				return
			}
			w.WriteHeader(http.StatusNotFound)
		case "partial":
			if r.URL.Path == "/kana/vn" {
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			if r.URL.Path == "/open/archive/search-game" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"success": true,
					"data": map[string]any{
						"result": []map[string]any{{
							"id":          1001,
							"name":        "CLANNAD",
							"chineseName": "CLANNAD",
						}},
					},
				})
				return
			}
			if r.URL.Path == "/oauth/token" {
				_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok", "expires_in": 3600})
				return
			}
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	nc := netclient.NewClient(netclient.Config{Version: "test", DefaultTimeout: 2 * time.Second, MaxRetries: 0})
	svc := &Service{
		VNDB:  &VNDBClient{Client: nc, BaseURL: srv.URL},
		YmGal: &YmGalClient{Client: nc, BaseURL: srv.URL},
	}
	game := domain.Game{ID: "g-meta", Title: "CLANNAD"}

	// 1. All enabled sources fail with 429 -> returns ErrRateLimited + diagnostics
	mode = "all_429"
	onlyVNDB := domain.ProviderSettings{Disabled: []string{"ymgal", "bangumi", "steam", "community"}}
	_, diagRL, err := svc.SearchCandidatesWithDiagnostics(context.Background(), game, "CLANNAD", onlyVNDB)
	if err == nil {
		t.Fatal("expected error when all enabled metadata sources return 429")
	}
	if code, ok := domain.ErrorCodeOf(err); !ok || code != domain.ErrRateLimited {
		t.Fatalf("expected ErrRateLimited, got %v", err)
	}
	if len(diagRL.FailedSources) != 1 || diagRL.FailedSources[0].Status != "rate_limited" {
		t.Fatalf("expected VNDB rate_limited diagnostic, got %+v", diagRL)
	}

	// 2. Genuine empty match (200 OK with 0 results) -> nil, nil
	mode = "genuine_empty"
	candsEmpty, diagEmpty, err := svc.SearchCandidatesWithDiagnostics(context.Background(), game, "NonExistentTitleXYZ", onlyVNDB)
	if err != nil || len(candsEmpty) != 0 {
		t.Fatalf("expected genuine empty no-match (nil, nil), got cands=%v err=%v", candsEmpty, err)
	}
	if diagEmpty.SucceededSources != 1 || len(diagEmpty.FailedSources) != 0 {
		t.Fatalf("expected 1 succeeded source and 0 failed sources, got %+v", diagEmpty)
	}

	// 3. Partial failure: VNDB 429, YmGal succeeds -> returns candidates + VNDB failure diagnostic
	mode = "partial"
	both := domain.ProviderSettings{Disabled: []string{"bangumi", "steam", "community"}}
	candsPart, diagPart, err := svc.SearchCandidatesWithDiagnostics(context.Background(), game, "CLANNAD", both)
	if err != nil {
		t.Fatalf("expected partial search to succeed, got %v", err)
	}
	if len(candsPart) == 0 {
		t.Fatal("expected YmGal candidate despite VNDB 429")
	}
	if diagPart.SucceededSources == 0 || len(diagPart.FailedSources) != 1 || diagPart.FailedSources[0].Source != "VNDB" || diagPart.FailedSources[0].Status != "rate_limited" {
		t.Fatalf("unexpected partial metadata diagnostics: %+v", diagPart)
	}
}

func TestQueueMarkFailureHumanizesErrors(t *testing.T) {
	store := NewMemoryQueueStore(
		domain.Game{ID: "g-timeout", Title: "Timeout Game"},
		domain.Game{ID: "g-429", Title: "RateLimited Game"},
	)
	q, err := NewQueue(context.Background(), store, func(_ context.Context, game domain.Game) (domain.BulkMetadataEnrichmentResult, error) {
		if game.ID == "g-timeout" {
			return domain.BulkMetadataEnrichmentResult{}, context.DeadlineExceeded
		}
		return domain.BulkMetadataEnrichmentResult{}, domain.WrapError(domain.ErrRateLimited, "rate_limited", "资料源触发请求限流（VNDB），请稍后重试", "", errors.New("429"))
	}, QueueOptions{Concurrency: 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.Enqueue(context.Background(), []string{"g-timeout", "g-429"}); err != nil {
		t.Fatal(err)
	}
	res, err := q.Run(context.Background(), nil)
	if err != nil || res.Summary.Failed != 2 {
		t.Fatalf("expected 2 failed queue tasks, got %+v err=%v", res.Summary, err)
	}
	tTimeout, _ := q.Get("g-timeout")
	if tTimeout.Error == nil || !strings.Contains(tTimeout.Error.Message, "超时") {
		t.Fatalf("expected humanized Chinese timeout message, got %+v", tTimeout.Error)
	}
	t429, _ := q.Get("g-429")
	if t429.Error == nil || !strings.Contains(t429.Error.Message, "限流") || strings.Contains(t429.Error.Message, "[ERR:") {
		t.Fatalf("expected clean Chinese rate-limit message without raw tag prefix, got %+v", t429.Error)
	}
}
