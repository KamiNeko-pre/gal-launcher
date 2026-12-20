package app_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"gal-launcher-v2/internal/app"
	"gal-launcher-v2/internal/cover"
	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/metadata"
	"gal-launcher-v2/internal/netclient"
)

func TestPlayStatsSummaryRichFieldsAndCoverCancel(t *testing.T) {
	tmp := t.TempDir()
	userData := filepath.Join(tmp, "userData")
	c, err := app.NewContainer(app.Config{
		UserDataDir:      userData,
		SkipStartupAsync: true,
		Emitter:          &recordingEmitter{},
		Dialogs:          &stubDialogs{},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Shutdown(context.Background())

	ctx := context.Background()
	day1 := time.Date(2026, 6, 15, 22, 0, 0, 0, time.Local)
	day2 := time.Date(2026, 6, 16, 23, 0, 0, 0, time.Local)
	adj := int64(36000)

	g1 := domain.Game{
		ID:                        "g-1",
		Title:                     "月姬 -A piece of blue glass moon-",
		Developer:                 "TYPE-MOON",
		CoverPath:                 filepath.Join(tmp, "tsukihime.jpg"),
		Status:                    domain.StatusCompleted,
		TotalPlaySeconds:          5400,
		PlayCount:                 2,
		PlayTimeAdjustmentSeconds: &adj,
		SteamPlaySeconds:          99999,
		Tags:                      []string{"奇幻", "燃"},
		CreatedAt:                 "2026-01-01T00:00:00Z",
		UpdatedAt:                 "2026-01-01T00:00:00Z",
		Sessions: []domain.PlaySession{
			{
				SessionID:       "s-1",
				StartedAt:       day1.Format(time.RFC3339),
				EndedAt:         day1.Add(30 * time.Minute).Format(time.RFC3339),
				DurationSeconds: 1800,
			},
			{
				SessionID:       "s-2",
				StartedAt:       day2.Format(time.RFC3339),
				EndedAt:         day2.Add(60 * time.Minute).Format(time.RFC3339),
				DurationSeconds: 3600,
			},
		},
	}
	g2 := domain.Game{
		ID:               "g-2",
		Title:            "宝石心学院",
		Developer:        "Cabbage Soft",
		CoverPath:        filepath.Join(tmp, "gemheart.jpg"),
		Status:           domain.StatusInProgress,
		TotalPlaySeconds: 4200,
		PlayCount:        1,
		Tags:             []string{"恋爱"},
		CreatedAt:        "2026-01-01T00:00:00Z",
		UpdatedAt:        "2026-01-01T00:00:00Z",
		Sessions: []domain.PlaySession{
			{
				SessionID:       "s-3",
				StartedAt:       day1.Add(1 * time.Hour).Format(time.RFC3339), // 23:00 on day1
				EndedAt:         day1.Add(130 * time.Minute).Format(time.RFC3339),
				DurationSeconds: 4200,
			},
		},
	}
	if err := c.Repo.UpsertGame(ctx, g1); err != nil {
		t.Fatal(err)
	}
	if err := c.Repo.UpsertGame(ctx, g2); err != nil {
		t.Fatal(err)
	}

	stats, err := c.Session.GetPlayStats(2026)
	if err != nil {
		t.Fatalf("GetPlayStats failed: %v", err)
	}
	if stats.TotalSeconds != 9600 || stats.TotalRecordedSeconds != 9600 {
		t.Fatalf("expected TotalSeconds=TotalRecordedSeconds=9600, got total=%d recorded=%d", stats.TotalSeconds, stats.TotalRecordedSeconds)
	}
	if stats.TotalSessions != 3 || stats.AverageSessionSeconds != 3200 {
		t.Fatalf("expected 3 sessions and avg 3200s, got sessions=%d avg=%d", stats.TotalSessions, stats.AverageSessionSeconds)
	}
	if stats.PeakHour != 23 {
		t.Fatalf("expected PeakHour=23 (3600s+3600s=7200s vs 1800s at 22), got %d", stats.PeakHour)
	}
	if stats.MonthlySessions[5] != 3 { // June = index 5
		t.Fatalf("expected June MonthlySessions=3, got %d", stats.MonthlySessions[5])
	}
	if stats.HourlySessions[22] != 1 || stats.HourlySessions[23] != 2 {
		t.Fatalf("unexpected HourlySessions: h22=%d h23=%d", stats.HourlySessions[22], stats.HourlySessions[23])
	}
	if len(stats.TopGames) != 2 || stats.TopGames[0].CoverPath != g1.CoverPath || stats.TopGames[1].CoverPath != g2.CoverPath {
		t.Fatalf("expected TopGames with CoverPath, got %+v", stats.TopGames)
	}

	var foundDay1, foundDay2 bool
	for _, d := range stats.Heatmap {
		switch d.Date {
		case "2026-06-15":
			foundDay1 = true
			if d.Seconds != 5400 || d.Sessions != 2 || d.Count != 90 {
				t.Fatalf("expected only pre-midnight seconds on day1, got %+v", d)
			}
			if len(d.Games) != 2 || d.Games[0].GameID != "g-2" || d.Games[0].Seconds != 3600 || d.Games[1].GameID != "g-1" || d.Games[1].Seconds != 1800 {
				t.Fatalf("expected day1 games sorted by seconds desc, got %+v", d.Games)
			}
		case "2026-06-16":
			foundDay2 = true
			if d.Seconds != 4200 || d.Sessions != 1 || d.Count != 70 {
				t.Fatalf("expected the 10-minute continuation but no extra launch on day2, got %+v", d)
			}
			if len(d.Games) != 2 || d.Games[0].GameID != "g-1" || d.Games[0].Seconds != 3600 || d.Games[1].GameID != "g-2" || d.Games[1].Seconds != 600 || d.Games[1].Sessions != 0 {
				t.Fatalf("expected day2 to include g-2's continuation without a launch, got %+v", d.Games)
			}
		}
	}
	if !foundDay1 || !foundDay2 {
		t.Fatalf("expected both cross-midnight dates in heatmap, got day1=%t day2=%t", foundDay1, foundDay2)
	}

	// Empty year must report PeakHour=-1 and AverageSessionSeconds=0.
	emptyStats, err := c.Session.GetPlayStats(2020)
	if err != nil {
		t.Fatal(err)
	}
	if emptyStats.PeakHour != -1 || emptyStats.AverageSessionSeconds != 0 || emptyStats.TotalSessions != 0 {
		t.Fatalf("expected PeakHour=-1 and zero averages for empty year, got %+v", emptyStats)
	}

	// Verify CoverService.CancelCoverSearch cancels an in-flight blocked search immediately.
	started := make(chan struct{})
	stopSrv := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-started:
		default:
			close(started)
		}
		select {
		case <-r.Context().Done():
		case <-stopSrv:
		}
	}))
	defer srv.Close()
	defer close(stopSrv)

	nc := netclient.NewClient(netclient.Config{Version: "test", DefaultTimeout: 5 * time.Second})
	c.Cover = &cover.Orchestrator{
		Client: nc,
		Cache:  c.CoverCache,
		VNDB:   &cover.VNDBCoverSource{Client: nc, VNDB: &metadata.VNDBClient{Client: nc, BaseURL: srv.URL}},
	}
	// Disable all providers except vndb so search blocks on srv.
	if _, err := c.Repo.SaveMachinePreferences(ctx, domain.MachinePreferences{
		MetadataProviders: domain.ProviderSettings{
			Disabled: []string{"steam", "steamgriddb", "ymgal", "bangumi", "community"},
		},
	}); err != nil {
		t.Fatal(err)
	}

	errCh := make(chan error, 1)
	go func() {
		_, findErr := c.CoverSvc.FindCoverCandidates("g-1", true)
		errCh <- findErr
	}()

	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("cover search never reached upstream server")
	}
	c.CoverSvc.CancelCoverSearch()

	select {
	case gotErr := <-errCh:
		if gotErr == nil {
			t.Fatal("expected error after CancelCoverSearch")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("CancelCoverSearch did not abort in-flight FindCoverCandidates promptly")
	}
}
