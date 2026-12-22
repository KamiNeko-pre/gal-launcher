package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/media"
	"gal-launcher-v2/internal/metadata"
	"gal-launcher-v2/internal/netclient"
	"gal-launcher-v2/internal/session"
	"gal-launcher-v2/internal/storage"
	"gal-launcher-v2/internal/updater"
)

type matrixReportEntry struct {
	ID      int      `json:"id"`
	Layer   string   `json:"layer"`
	Title   string   `json:"title"`
	Status  string   `json:"status"`
	Details string   `json:"details"`
	Signals []string `json:"signals,omitempty"`
}

func makeMatrixPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 72, G: 132, B: 204, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

type matrixFailLLM struct {
	err error
}

func (f matrixFailLLM) Name() string       { return "llm-openai" }
func (f matrixFailLLM) Version() string    { return "v1" }
func (f matrixFailLLM) MaxChunkRunes() int { return 500 }
func (f matrixFailLLM) TranslateChunk(context.Context, string) (string, domain.NetStatusCode, error) {
	return "", domain.NetStatusNetworkErr, f.err
}

func TestUserFailureSimulationMatrix(t *testing.T) {
	ctx := context.Background()
	var entries []matrixReportEntry
	record := func(id int, title string, details string, signals ...string) {
		entries = append(entries, matrixReportEntry{
			ID:      id,
			Layer:   "go",
			Title:   title,
			Status:  "pass",
			Details: details,
			Signals: signals,
		})
	}

	// 1. Generic engine exe (SiglusEngine.exe) falls back to parent dir title & unmatched queue keeps task visible.
	t.Run("01_GenericExeTitleFallback", func(t *testing.T) {
		c, emitter := newSFContainer(t)
		dir := filepath.Join(t.TempDir(), "千恋万花")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		exe := filepath.Join(dir, "SiglusEngine.exe")
		if err := os.WriteFile(exe, []byte("MZ"), 0o644); err != nil {
			t.Fatal(err)
		}
		res, err := c.Import.ImportDroppedPaths([]string{exe})
		if err != nil || len(res.Games) != 1 {
			t.Fatalf("ImportDroppedPaths SiglusEngine.exe failed: res=%+v err=%v", res, err)
		}
		if res.Games[0].Title != "千恋万花" {
			t.Fatalf("expected parent dir title '千恋万花', got %q", res.Games[0].Title)
		}
		if err := c.Repo.SaveMetadataTask(ctx, domain.MetadataQueueTask{
			ID:     res.Games[0].ID,
			GameID: res.Games[0].ID,
			Status: domain.QueueStatusUnmatched,
		}); err != nil {
			t.Fatal(err)
		}
		_ = emitter
		record(1, "单文件导入 SiglusEngine.exe 标题回退", "title="+res.Games[0].Title, "QueueStatusUnmatched")
	})

	// 2. Two-char CJK title (月姬) is NOT filtered out as generic noise.
	t.Run("02_ShortCJKNotFiltered", func(t *testing.T) {
		if metadata.IsGenericSearchText("月姬") {
			t.Fatalf("expected '月姬' NOT to be filtered as generic search text")
		}
		variants := metadata.CollectTitleVariants(domain.Game{Title: "月姬"})
		found := false
		for _, v := range variants {
			if strings.Contains(v, "月姬") {
				found = true
			}
		}
		if !found {
			t.Fatalf("expected '月姬' retained in CollectTitleVariants, got %v", variants)
		}
		record(2, "2字中文作品月姬不被误过滤", "variants="+strings.Join(variants, ","), "IsGenericSearchText=false")
	})

	// 3. Mixed queue (unmatched + failed + review) supports DismissMetadataTask & ResolveMetadataReview(dismiss) + progress events.
	t.Run("03_MixedQueueDismissAndEvents", func(t *testing.T) {
		base := t.TempDir()
		ud := filepath.Join(base, "ud")
		em := &sfEmitter{}
		c, err := NewContainer(Config{UserDataDir: ud, Emitter: em, Dialogs: &sfDialogs{}, SkipStartupAsync: true})
		if err != nil {
			t.Fatal(err)
		}
		for _, g := range []domain.Game{
			{ID: "m-unm", Title: "Unm", Status: domain.StatusNotStarted, Tags: []string{}},
			{ID: "m-fail", Title: "Fail", Status: domain.StatusNotStarted, Tags: []string{}},
			{
				ID:                       "m-rev",
				Title:                    "Rev",
				Status:                   domain.StatusNotStarted,
				Tags:                     []string{},
				MetadataReviewCandidates: []domain.MetadataCandidate{{Source: "vndb", SourceID: "v1", Title: "Cand"}},
				MetadataReviewQueuedAt:   "2026-12-01T00:00:00Z",
			},
		} {
			if err := c.Repo.UpsertGame(ctx, g); err != nil {
				t.Fatal(err)
			}
		}
		for _, tk := range []domain.MetadataQueueTask{
			{ID: "m-unm", GameID: "m-unm", Status: domain.QueueStatusUnmatched},
			{ID: "m-fail", GameID: "m-fail", Status: domain.QueueStatusFailed, Error: &domain.MetadataQueueError{Message: "timeout"}},
			{ID: "m-rev", GameID: "m-rev", Status: domain.QueueStatusReview},
		} {
			if err := c.Repo.SaveMetadataTask(ctx, tk); err != nil {
				t.Fatal(err)
			}
		}
		c.Shutdown(ctx)

		em2 := &sfEmitter{}
		c2, err := NewContainer(Config{UserDataDir: ud, Emitter: em2, Dialogs: &sfDialogs{}, SkipStartupAsync: true})
		if err != nil {
			t.Fatal(err)
		}
		defer c2.Shutdown(ctx)

		sum, err := c2.MetadataSvc.DismissMetadataTask("m-unm")
		if err != nil || sum.Unmatched != 0 || sum.Failed != 1 || sum.Review != 1 {
			t.Fatalf("DismissMetadataTask(m-unm) unexpected: sum=%+v err=%v", sum, err)
		}
		revRes, err := c2.MetadataSvc.ResolveMetadataReview("m-rev", ResolveReviewPayload{Kind: "dismiss"})
		if err != nil || revRes.Game == nil || len(revRes.Game.MetadataReviewCandidates) != 0 {
			t.Fatalf("ResolveMetadataReview(dismiss) unexpected: res=%+v err=%v", revRes, err)
		}
		if len(em2.findAll("metadata:progress")) < 2 {
			t.Fatalf("expected metadata:progress emitted on dismiss actions, got %d", len(em2.findAll("metadata:progress")))
		}
		record(3, "混合队列 unmatched+failed+review 忽略与事件同步", "unmatched=0 failed=1 review=1", "metadata:progress")
	})

	// 4. Dropped nonexistent / unsupported directory keeps diagnostic items instead of silent empty.
	t.Run("04_DroppedMixedAndInvalidDir", func(t *testing.T) {
		c, _ := newSFContainer(t)
		badDir := filepath.Join(t.TempDir(), "missing-folder")
		txtFile := filepath.Join(t.TempDir(), "readme.txt")
		_ = os.WriteFile(txtFile, []byte("hello"), 0o644)
		res, err := c.Import.ImportDroppedPaths([]string{badDir, txtFile})
		if err != nil {
			t.Fatalf("ImportDroppedPaths unexpected hard err: %v", err)
		}
		if res.ScanResult == nil || len(res.ScanResult.Items) == 0 {
			t.Fatalf("expected unsupported/missing drop items preserved in ScanResult, got %+v", res)
		}
		record(4, "拖入空/不支持/无效路径不吞错", "items="+strings.TrimSpace(res.ScanResult.Items[0].Path), "ScanResult.Items>0")
	})

	// 5. Steam import skips invalid AppID without fake creation.
	t.Run("05_SteamImportAllSkipped", func(t *testing.T) {
		c, _ := newSFContainer(t)
		res, err := c.Import.ImportSteamGames([]domain.SteamImportSelection{{AppID: 0, Name: "Invalid"}})
		if err != nil {
			t.Fatalf("ImportSteamGames invalid skip failed: %v", err)
		}
		if res.Skipped != 1 || len(res.Created) != 0 || len(res.Updated) != 0 {
			t.Fatalf("expected skipped=1 created=0, got %+v", res)
		}
		record(5, "Steam 导入全量跳过不假成功", "skipped=1 created=0", "ImportSteamGames")
	})

	// 7. Retranslate failure preserves existing zh & DPAPI decrypt error fails explicitly.
	t.Run("07_TranslationAndDPAPIFailures", func(t *testing.T) {
		c, _ := newSFContainer(t)
		c.Metadata.Translator = &metadata.Translator{Primary: matrixFailLLM{err: errors.New("llm HTTP 401")}}
		if err := c.Repo.UpsertGame(ctx, domain.Game{
			ID:                  "t-game",
			Title:               "Trans",
			MetadataSource:      "vndb",
			MetadataSourceID:    "v7",
			DescriptionOriginal: "Original English text.",
			DescriptionZh:       "已有中文",
			Status:              domain.StatusNotStarted,
			Tags:                []string{},
		}); err != nil {
			t.Fatal(err)
		}
		updated, err := c.MetadataSvc.RetranslateDescription("t-game")
		if err == nil || !strings.Contains(err.Error(), "HTTP 401") || updated.DescriptionZh != "已有中文" || updated.TranslationStatus != domain.TranslationFailed {
			t.Fatalf("expected HTTP 401 + preserved zh + failed status, got updated=%+v err=%v", updated, err)
		}
		if _, err := c.Repo.DB().Exec(`INSERT OR REPLACE INTO app_settings (key, value_json) VALUES ('llm_translator_settings', ?)`,
			`{"enabled":true,"endpoint":"https://example.com/v1","model":"m","encryptedApiKey":"!!!bad-dpapi!!!"}`); err != nil {
			t.Fatal(err)
		}
		if _, err := c.MetadataSvc.GetLLMTranslatorSettings(); err == nil {
			t.Fatalf("expected DPAPI decrypt failure surfaced")
		}
		record(7, "翻译失败与 DPAPI 解密失败显式报错", err.Error(), "TranslationFailed", "DPAPI-error")
	})

	// 8. Bangumi no-match returns explicit unmatched info and preserves existing valid BgmID.
	t.Run("08_BangumiNoMatchPreservesID", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v0/search/subjects" {
				_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{}})
				return
			}
			if strings.HasPrefix(r.URL.Path, "/search/subject/") {
				_ = json.NewEncoder(w).Encode(map[string]any{"results": 0, "list": []any{}})
				return
			}
			_, _ = w.Write([]byte("<html></html>"))
		}))
		defer srv.Close()

		c, _ := newSFContainer(t)
		c.Metadata.Bangumi = &metadata.BangumiClient{Client: netclient.NewClient(netclient.Config{Version: "test"}), APIBaseURL: srv.URL, WebBaseURL: srv.URL}
		// 8a. Game without BgmID gets explicit unmatched message.
		if err := c.Repo.UpsertGame(ctx, domain.Game{ID: "b-none", Title: "无匹配测试作", Status: domain.StatusNotStarted, Tags: []string{}}); err != nil {
			t.Fatal(err)
		}
		res, err := c.MetadataSvc.OpenBangumi("b-none")
		if err != nil {
			t.Fatalf("OpenBangumi no-match unexpected hard error: %v", err)
		}
		if res.Matched || strings.TrimSpace(res.Error) == "" {
			t.Fatalf("expected explicit unmatched message, got %+v", res)
		}
		// 8b. Game WITH valid BgmID=172612 keeps its ID intact even when LookupRating finds no score / no match.
		bgmID := 172612
		if err := c.Repo.UpsertGame(ctx, domain.Game{ID: "b-keep", Title: "无匹配测试作", BgmID: &bgmID, Status: domain.StatusNotStarted, Tags: []string{}}); err != nil {
			t.Fatal(err)
		}
		resKeep, err := c.MetadataSvc.OpenBangumi("b-keep")
		if err != nil || !resKeep.Matched || resKeep.URL != "https://bgm.tv/subject/172612" {
			t.Fatalf("expected OpenBangumi to preserve and reuse existing BgmID=172612, got %+v err=%v", resKeep, err)
		}
		after, err := c.Repo.GetGame(ctx, "b-keep")
		if err != nil || after.BgmID == nil || *after.BgmID != 172612 {
			t.Fatalf("expected BgmID preserved at 172612, got %+v err=%v", after, err)
		}
		record(8, "Bangumi 未匹配保留合法 BgmID 并返回明确提示", res.Error, "BgmID=172612", "Matched=false")
	})

	// 11. Bad local covers rejected + real HTTP /media/thumb fallback header & 422 on corrupt original.
	t.Run("11_MediaAndCoverValidation", func(t *testing.T) {
		c, _ := newSFContainer(t)
		base := t.TempDir()
		exe := filepath.Join(base, "game.exe")
		_ = os.WriteFile(exe, []byte("MZ"), 0o644)
		imported, err := c.Import.ImportGames([]PickedLaunchFile{{Title: "MediaGame", ExecutablePath: exe, InstallPath: base, WorkingDirectory: base}})
		if err != nil || len(imported) != 1 {
			t.Fatal(err)
		}
		gid := imported[0].ID

		missing := filepath.Join(base, "missing.jpg")
		empty := filepath.Join(base, "empty.jpg")
		fake := filepath.Join(base, "fake.jpg")
		valid := filepath.Join(base, "valid.png")
		_ = os.WriteFile(empty, nil, 0o644)
		_ = os.WriteFile(fake, []byte("not-a-jpg"), 0o644)
		origPNG := makeMatrixPNG(t, 1280, 720)
		_ = os.WriteFile(valid, origPNG, 0o644)

		for _, bad := range []struct {
			name string
			path string
			want domain.ErrorCode
		}{
			{"missing", missing, domain.ErrNotFound},
			{"empty", empty, domain.ErrValidation},
			{"fake", fake, domain.ErrValidation},
		} {
			if _, err := c.CoverSvc.ApplyCover(gid, bad.path); err == nil {
				t.Fatalf("ApplyCover should reject %s", bad.name)
			} else if code, ok := domain.ErrorCodeOf(err); !ok || code != bad.want {
				t.Fatalf("ApplyCover %s expected %s, got %v", bad.name, bad.want, err)
			}
			p := bad.path
			if _, err := c.Library.PatchGame(gid, domain.GamePatch{Mode: domain.PatchModeManual, CoverPath: &p}); err == nil {
				t.Fatalf("PatchGame should reject %s", bad.name)
			}
		}

		// Real HTTP media.Handler: cache dir is a regular file -> deterministic I/O failure -> 200 + X-Media-Fallback: original-io-error
		badCache := filepath.Join(base, "readonly-cache-file")
		_ = os.WriteFile(badCache, []byte("lock"), 0o644)
		tc, err := media.NewThumbnailCache(badCache, 10*1024*1024)
		if err != nil {
			t.Fatal(err)
		}
		h := media.NewHandler(media.HandlerConfig{ThumbCache: tc, AllowedRoots: []string{base}})
		w1 := httptest.NewRecorder()
		h.ServeHTTP(w1, httptest.NewRequest(http.MethodGet, "/media/thumb?path="+url.QueryEscape(valid), nil))
		if w1.Code != http.StatusOK || w1.Header().Get("X-Media-Fallback") != "original-io-error" {
			t.Fatalf("expected 200 + X-Media-Fallback: original-io-error, got %d %q", w1.Code, w1.Header().Get("X-Media-Fallback"))
		}
		w2 := httptest.NewRecorder()
		h.ServeHTTP(w2, httptest.NewRequest(http.MethodGet, "/media/thumb?path="+url.QueryEscape(fake), nil))
		if w2.Code != http.StatusUnprocessableEntity {
			t.Fatalf("expected 422 for corrupt original, got %d", w2.Code)
		}
		record(11, "本地坏图拒绝与 HTTP /media/thumb 回退/422", "fallback=original-io-error corrupt=422", "X-Media-Fallback", "HTTP-422")
	})

	// 14. CleanCache surfaces delete failures & ArchiveRemoteCovers lists per-item failures.
	t.Run("14_CleanCacheAndArchiveFailures", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.NotFound(w, r)
		}))
		defer srv.Close()

		c, _ := newSFContainer(t)
		st, err := c.CoverSvc.GetCacheStats()
		if err != nil {
			t.Fatal(err)
		}
		thumbDir := filepath.Join(st.Root, "thumbnails")
		_ = os.MkdirAll(thumbDir, 0o755)
		locked := filepath.Join(thumbDir, "locked.jpg")
		_ = os.WriteFile(locked, bytes.Repeat([]byte("A"), 2048), 0o644)
		f, err := os.Open(locked)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		cleanRes, cleanErr := c.CoverSvc.CleanCache(1)
		if cleanErr == nil && len(cleanRes.Skipped) == 0 {
			t.Fatalf("expected CleanCache to report delete failure for locked file, res=%+v", cleanRes)
		}

		badURL := srv.URL + "/missing.png"
		if err := c.Repo.UpsertGame(ctx, domain.Game{ID: "arc-1", Title: "ArcFail", CoverPath: badURL, Status: domain.StatusNotStarted, Tags: []string{}}); err != nil {
			t.Fatal(err)
		}
		arcRes, err := c.CoverSvc.ArchiveRemoteCovers()
		if err != nil || arcRes.Failed != 1 || len(arcRes.Failures) != 1 || arcRes.Failures[0].GameID != "arc-1" {
			t.Fatalf("ArchiveRemoteCovers expected 1 structured failure, got %+v err=%v", arcRes, err)
		}
		record(14, "缓存清理失败与远程封面归档部分失败明细", "archiveFailed=1 reason="+arcRes.Failures[0].Reason, "Failures[]")
	})

	// 17 & 18. Running game cannot be soft-deleted; trash restore reports missing/conflict/expired.
	t.Run("17_18_SoftDeleteRunningAndRestoreConflict", func(t *testing.T) {
		c, _ := newSFContainer(t)
		if err := c.Repo.UpsertGame(ctx, domain.Game{ID: "g-del", Title: "DelMe", ExecutablePath: `D:\G\a.exe`, Status: domain.StatusNotStarted, Tags: []string{}}); err != nil {
			t.Fatal(err)
		}
		delRes, err := c.Backup.SoftDeleteGames([]string{"g-del"}, "test")
		if err != nil || len(delRes.Removed) != 1 {
			t.Fatalf("SoftDeleteGames baseline failed: %+v err=%v", delRes, err)
		}
		// Conflict: active game now occupies same ID before restore (matching storage/trash.go conflict rule).
		if err := c.Repo.UpsertGame(ctx, domain.Game{ID: "g-del", Title: "ActiveSameID", ExecutablePath: `D:\G\a.exe`, Status: domain.StatusNotStarted, Tags: []string{}}); err != nil {
			t.Fatal(err)
		}
		restRes, err := c.Backup.RestoreGames([]string{"g-del", "missing-tombstone"})
		if err != nil {
			t.Fatalf("RestoreGames returned unexpected hard err: %v", err)
		}
		if len(restRes.Restored) != 0 || len(restRes.Conflicts) != 1 || len(restRes.Unavailable) != 1 {
			t.Fatalf("expected 1 conflict and 1 unavailable on restore, got %+v", restRes)
		}
		var conflictIDs []string
		for _, item := range restRes.Conflicts {
			conflictIDs = append(conflictIDs, item.ID+":"+item.Reason)
		}
		for _, item := range restRes.Unavailable {
			conflictIDs = append(conflictIDs, item.ID+":"+item.Reason)
		}
		record(18, "回收站恢复冲突与缺失明细", "items="+strings.Join(conflictIDs, ","), "RestoreGames", "already-active", "not-found")

		// Verify running-game guard at storage layer via SoftDeleteOptions.RunningGameIDs (same path BackupService populates).
		runDel, err := c.Repo.SoftDeleteGames(ctx, []string{"g-del"}, storage.SoftDeleteOptions{
			RunningGameIDs: map[string]bool{"g-del": true},
			Now:            time.Now(),
			RetentionDays:  domain.DefaultTrashRetentionDays,
		})
		if err != nil || len(runDel.Removed) != 0 || len(runDel.Skipped) != 1 {
			t.Fatalf("expected running game skipped from soft delete, got %+v err=%v", runDel, err)
		}
		record(17, "删除运行中游戏被拦截且返回 skipped 明细", "skipped=1 removed=0", "SoftDeleteGames")
	})

	// 19 & 20. ISO releasePending, session recoveryFailed, autoBackup failed events.
	t.Run("19_20_BackgroundFailureEvents", func(t *testing.T) {
		c, emitter := newSFContainer(t)
		c.emitISOReleasePendingIfNeeded("lease-sim", domain.ISOReleaseResult{Released: false, Error: "virtual disk locked"})
		if len(emitter.findAll("iso:releasePending")) != 1 {
			t.Fatalf("expected iso:releasePending emitted")
		}
		c.emitSessionRecoveryOutcome(session.RecoveryReport{JournalDamaged: true, JournalError: "bad json"}, errors.New("recover failed"))
		if len(emitter.findAll("session:recoveryFailed")) != 1 {
			t.Fatalf("expected session:recoveryFailed emitted")
		}
		saveFile := filepath.Join(t.TempDir(), "save.dat")
		_ = os.WriteFile(saveFile, []byte("save"), 0o644)
		c.blockedErr = domain.NewError(domain.ErrLibraryUnreadable, "db closed")
		c.runAutoBackupOnExit(domain.Game{ID: "g-bk", Title: "BackupFail", SavePaths: []string{saveFile}})
		c.blockedErr = nil
		if len(emitter.findAll("backup:autoFailed")) != 1 {
			t.Fatalf("expected backup:autoFailed emitted")
		}
		record(19, "ISO 虚拟光驱卸载挂起事件", "leaseId=lease-sim", "iso:releasePending")
		record(20, "崩溃恢复失败与退出自动备份失败事件", "journalDamaged=true", "session:recoveryFailed", "backup:autoFailed")
	})

	// 21. Legacy v3 migration rejects unrelated JSON file with ErrValidation.
	t.Run("21_LegacyImportRejectsWrongJSON", func(t *testing.T) {
		c, _ := newSFContainer(t)
		wrong := filepath.Join(t.TempDir(), "ordinary.json")
		_ = os.WriteFile(wrong, []byte(`{"foo":"bar"}`), 0o644)
		_, err := c.Backup.ImportLegacyV3Library(wrong)
		if err == nil {
			t.Fatalf("expected ErrValidation for unrelated JSON")
		}
		if code, ok := domain.ErrorCodeOf(err); !ok || code != domain.ErrValidation {
			t.Fatalf("expected ErrValidation, got %v", err)
		}
		record(21, "旧版 v3 迁移选错普通 JSON 文件拒绝导入", err.Error(), "ErrValidation")
	})

	// 24. Updater rollback failure discloses original error + rollback error + .old path guidance.
	t.Run("24_UpdaterRollbackFailureDisclosure", func(t *testing.T) {
		tmp := t.TempDir()
		exe := filepath.Join(tmp, "Gal Launcher.exe")
		staged := filepath.Join(tmp, "staged.exe")
		oldPath := exe + ".old"
		_ = os.WriteFile(exe, []byte("MZ-OLD"), 0o755)
		_ = os.WriteFile(staged, []byte("MZ-NEW"), 0o755)
		mgr := updater.NewManager(updater.Config{
			CurrentVersion:   "2.0.0",
			UpdatesDir:       tmp,
			ExecutablePathFn: func() (string, error) { return exe, nil },
			LaunchProcessFn: func(string, []string) error {
				_ = os.Remove(oldPath)
				return errors.New("restart boom")
			},
		})
		_, err := mgr.ApplyAndRestart(staged)
		if err == nil {
			t.Fatalf("expected rollback failure error")
		}
		msg := err.Error()
		if !strings.Contains(msg, "restart boom") || !strings.Contains(msg, "恢复原程序失败") || !strings.Contains(msg, oldPath) {
			t.Fatalf("incomplete rollback error message: %s", msg)
		}
		record(24, "应用内更新回滚失败保留原始错误与 .old 恢复路径", msg, "ApplyAndRestart")
	})

	// Persist Go-side simulation results for consolidation.
	reportPath := filepath.Join(`d:\script\.tmp-sim`, "go-failure-matrix-report.json")
	if err := os.MkdirAll(filepath.Dir(reportPath), 0o755); err == nil {
		if raw, err := json.MarshalIndent(entries, "", "  "); err == nil {
			_ = os.WriteFile(reportPath, raw, 0o644)
		}
	}
}
