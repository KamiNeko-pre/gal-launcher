import { beforeEach, describe, expect, it, vi } from "vitest";
import { createPreviewLauncherApi, type LauncherAPI } from "../api/client";
import type { Game } from "../domain/types";
import {
  selectCollectionGames,
  selectFilteredGames,
  selectLibraryCounts,
  selectPopularTags,
  selectRecentGames,
  useFilterStore
} from "./filterStore";
import { useLibraryStore } from "./libraryStore";
import { useSessionStore } from "./sessionStore";
import { useTaskStore } from "./taskStore";
import { useUiStore } from "./uiStore";

const makeSampleGame = (overrides: Partial<Game> = {}): Game => ({
  id: "g1",
  title: "雪之恋",
  originalTitle: "雪の恋",
  developer: "Studio A",
  status: "进行中",
  tags: ["纯爱", "校园"],
  bookshelfIds: ["shelf-1"],
  totalPlaySeconds: 3600,
  lastPlayedAt: "2026-10-01T10:00:00Z",
  createdAt: "2026-09-01T10:00:00Z",
  ...overrides
});

describe("5 orthogonal Zustand stores", () => {
  beforeEach(() => {
    useLibraryStore.getState().reset();
    useFilterStore.getState().reset();
    useSessionStore.getState().reset();
    useTaskStore.getState().reset();
    useUiStore.getState().reset();
  });

  it("libraryStore hydrates, handles blocked state without wiping, and patches single games atomically", async () => {
    const api = createPreviewLauncherApi([makeSampleGame({ id: "g1" }), makeSampleGame({ id: "g2", title: "星之梦" })]);
    const patchSpy = vi.spyOn(api.library, "patchGame");

    const res = await useLibraryStore.getState().hydrate(api);
    expect(res.blocked).toBeNull();
    expect(useLibraryStore.getState().games).toHaveLength(2);

    const updated = await useLibraryStore.getState().patchGame("g1", { title: "新标题", mode: "manual", metadataManualFields: ["title"] }, api);
    expect(updated.title).toBe("新标题");
    expect((updated as unknown as Record<string, unknown>).mode).toBeUndefined();
    expect((useLibraryStore.getState().gamesById["g1"] as unknown as Record<string, unknown>).mode).toBeUndefined();
    expect(patchSpy).toHaveBeenCalledTimes(1);
    expect(patchSpy).toHaveBeenCalledWith("g1", { title: "新标题", mode: "manual", metadataManualFields: ["title"] });

    // Rollback on patch failure preserves concurrent committed updates to other fields
    let rejectPatchB!: (err: Error) => void;
    patchSpy.mockImplementationOnce(
      () => new Promise((_, reject) => {
        rejectPatchB = reject;
      })
    );
    const patchBPromise = useLibraryStore.getState().patchGame("g1", { developer: "Bad Dev", mode: "manual" }, api);
    expect((useLibraryStore.getState().gamesById["g1"] as unknown as Record<string, unknown>).mode).toBeUndefined();

    // Concurrent Patch A succeeds while Patch B is still in flight
    patchSpy.mockImplementationOnce(async () => ({
      ...useLibraryStore.getState().gamesById["g1"],
      title: "Committed Title",
      developer: "Studio A"
    }));
    await useLibraryStore.getState().patchGame("g1", { title: "Committed Title", mode: "manual" }, api);

    // Now Patch B rejects: developer rolls back, Committed Title survives!
    rejectPatchB(new Error("disk write failed"));
    await expect(patchBPromise).rejects.toThrow("disk write failed");
    expect(useLibraryStore.getState().gamesById["g1"].title).toBe("Committed Title");
    expect(useLibraryStore.getState().gamesById["g1"].developer).toBe("Studio A");

    // Blocked library state never masks corrupt file as empty library
    const blockedApi: LauncherAPI = {
      ...api,
      library: {
        ...api.library,
        loadLibraryDocument: async () => ({
          version: 3,
          state: "blocked",
          code: "LIBRARY_CORRUPT",
          kind: "corrupt",
          message: "JSON syntax error",
          path: "D:\\data\\games.json",
          games: [],
          bookshelves: []
        })
      }
    };
    const blockedRes = await useLibraryStore.getState().hydrate(blockedApi);
    expect(blockedRes.blocked?.kind).toBe("corrupt");
    expect(useLibraryStore.getState().blocked?.path).toBe("D:\\data\\games.json");
  });

  it("libraryStore reorders visible slots without displacing hidden games", async () => {
    const api = createPreviewLauncherApi([
      makeSampleGame({ id: "a", title: "A" }),
      makeSampleGame({ id: "b", title: "B" }),
      makeSampleGame({ id: "c", title: "C" })
    ]);
    await useLibraryStore.getState().hydrate(api);
    await useLibraryStore.getState().reorderVisibleGames("all", "", ["a", "c"], ["c", "a"], ["a", "b", "c"], api);

    const pref = useLibraryStore.getState().collectionPreferences["all"];
    expect(pref.sort).toBe("manual");
    expect(pref.gameOrderIds).toEqual(["c", "b", "a"]);
  });

  it("filterStore derives shared collection/home order and survives missing optional fields", () => {
    const games: Game[] = [
      { id: "g1", title: "Clannad", titleAliases: [{ title: "团子大家族", language: "zh" }] }, // missing tags, bookshelfIds, status
      makeSampleGame({ id: "g2", title: "星之梦", status: "已通关", bookshelfIds: [] })
    ];
    const store = useFilterStore.getState();
    store.setQuery("团子");
    const collection = selectCollectionGames(games, useFilterStore.getState(), {});
    expect(collection.map((g) => g.id)).toEqual(["g1"]);

    store.setQuery("");
    const allSorted = selectCollectionGames(games, useFilterStore.getState(), {
      all: { sort: "title", direction: "asc", gameOrderIds: [] }
    });
    expect(allSorted.map((g) => g.id)).toEqual(["g1", "g2"]);

    // openCollectionGame preserves browse subset while keeping shared sort order
    store.openCollectionGame("g2", ["g1", "g2"]);
    expect(useFilterStore.getState().viewMode).toBe("library");
    expect(selectFilteredGames(allSorted, useFilterStore.getState().collectionBrowseIds).map((g) => g.id)).toEqual([
      "g1",
      "g2"
    ]);
    expect(selectLibraryCounts(games)).toEqual({ total: 2, active: 0, done: 1 });
    expect(selectRecentGames(games)).toHaveLength(1);
    expect(selectPopularTags(games)).toEqual(["纯爱", "校园"]);

    // Virtual wishlist entries are separated from main library ("all") and shown in dedicated "wishlist" scope
    const withWishlist: Game[] = [
      ...games,
      makeSampleGame({ id: "g-wish", title: "Ever17", status: "想玩", executablePath: "", isoPath: "", tags: ["悬疑"] })
    ];
    store.selectCollectionScope("all");
    expect(
      selectCollectionGames(withWishlist, useFilterStore.getState(), {
        all: { sort: "title", direction: "asc", gameOrderIds: [] }
      }).map((g) => g.id)
    ).toEqual(["g1", "g2"]);
    expect(selectLibraryCounts(withWishlist)).toEqual({ total: 2, active: 0, done: 1 });
    expect(selectPopularTags(withWishlist)).toEqual(["纯爱", "校园"]);
    store.selectCollectionScope("wishlist");
    expect(selectCollectionGames(withWishlist, useFilterStore.getState(), {}).map((g) => g.id)).toEqual(["g-wish"]);
  });

  it("sessionStore tracks live observations, frozen states, recovery notices, and save failures", () => {
    const s = useSessionStore.getState();
    s.startSession({ gameId: "g1", sessionId: "s1", startedAt: "2026-10-01T10:00:00Z" });
    s.applyObservation({
      gameId: "g1",
      sessionId: "s1",
      seconds: 95,
      observedAt: "2026-10-01T10:01:35Z",
      state: "frozen",
      reason: "access-denied"
    });
    expect(useSessionStore.getState().activeSessions["g1"]).toMatchObject({
      observedSeconds: 95,
      monitoringState: "frozen",
      reason: "access-denied"
    });

    s.endSession({
      gameId: "g1",
      sessionId: "s1",
      startedAt: "2026-10-01T10:00:00Z",
      endedAt: "2026-10-01T10:02:00Z",
      durationSeconds: 95
    });
    expect(useSessionStore.getState().activeSessions["g1"]).toBeUndefined();

    s.setRecoveredNotices([{ gameId: "g1", title: "雪之恋", durationSeconds: 120 }]);
    expect(useSessionStore.getState().recoveredNotices).toHaveLength(1);
    s.recordSaveFailure({ gameId: "g1", sessionId: "s1", durationSeconds: 95, error: "locked" });
    expect(useSessionStore.getState().sessionSaveFailures["s1"].error).toBe("locked");
    s.clearSaveFailure("s1");
    expect(useSessionStore.getState().sessionSaveFailures["s1"]).toBeUndefined();
  });

  it("taskStore tracks bulk scan, metadata queue, and enhancement tool progress", () => {
    const t = useTaskStore.getState();
    t.startBulkScan("D:\\Gal");
    expect(useTaskStore.getState().bulkScan.active).toBe(true);
    t.updateBulkScanProgress({
      scannedFiles: 120,
      candidateCount: 3,
      skippedDirectories: 1,
      skippedLinks: 0,
      limitReached: false
    });
    expect(useTaskStore.getState().bulkScan.progress?.scannedFiles).toBe(120);
    t.finishBulkScan({
      rootPath: "D:\\Gal",
      scannedFiles: 120,
      skippedLinks: 0,
      skippedDirectories: 1,
      limitReached: false,
      candidates: [],
      items: []
    });
    expect(useTaskStore.getState().bulkScan.active).toBe(false);

    t.updateMetadataProgress({
      total: 4,
      processed: 1,
      autoCompleted: 1,
      review: 0,
      unmatched: 0,
      failed: 0,
      remaining: 3,
      pending: 2,
      processing: 1,
      task: { id: "t1", gameId: "g1", status: "auto-completed" }
    });
    expect(useTaskStore.getState().metadataQueue.active).toBe(true);
    expect(useTaskStore.getState().metadataQueue.tasksById["t1"].status).toBe("auto-completed");

    t.updateEnhancementProgress({
      phase: "downloading",
      toolId: "magpie",
      version: "0.11.0",
      percent: 45
    });
    expect(useTaskStore.getState().enhancementTool.active).toBe(true);
    t.updateEnhancementProgress({
      phase: "available",
      toolId: "magpie",
      version: "0.11.0",
      percent: 100
    });
    expect(useTaskStore.getState().enhancementTool.active).toBe(false);

    t.setSearchDiagnostics({
      gameId: "g1",
      scope: "cover",
      totalSources: 2,
      succeededSources: 1,
      failedSources: [{ source: "VNDB", status: "timeout", message: "请求超时" }]
    });
    expect(useTaskStore.getState().searchDiagnostics.cover["g1"].failedSources).toHaveLength(1);
    t.clearSearchDiagnostics("cover", "g1");
    expect(useTaskStore.getState().searchDiagnostics.cover["g1"]).toBeUndefined();
  });

  it("uiStore manages theme selection, overlay stack with modal error priority, and actionable recovery notices", async () => {
    const u = useUiStore.getState();
    u.setActiveTheme("aurora");
    expect(useUiStore.getState().activeTheme).toBe("aurora");

    u.setIsInfoOpen(true);
    u.openContextMenu("g1", 100, 200);
    const modalId = u.pushErrorNotice({
      title: "关键错误",
      guidance: "请处理"
    });
    expect(useUiStore.getState().errorNotices.find((n) => n.id === modalId)?.severity).toBe("modal");

    // closeTopOverlay closes modal error notice FIRST before contextMenu and DetailSheet
    expect(u.closeTopOverlay()).toBe(true);
    expect(useUiStore.getState().errorNotices).toHaveLength(0);
    expect(u.closeTopOverlay()).toBe(true);
    expect(useUiStore.getState().contextMenu).toBeNull();
    expect(u.closeTopOverlay()).toBe(true);
    expect(useUiStore.getState().isInfoOpen).toBe(false);

    let recovered = false;
    const id = u.pushErrorNotice({
      title: "保存失败",
      guidance: "点击重试",
      actions: [{ label: "重试", variant: "primary", run: async () => { recovered = true; } }]
    });
    await u.runRecoveryAction(id, 0);
    expect(recovered).toBe(true);
    expect(useUiStore.getState().errorNotices).toHaveLength(0);
  });
});
