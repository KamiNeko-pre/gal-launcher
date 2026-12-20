import { describe, expect, it } from "vitest";
import {
  applyManualOrder,
  collectionKey,
  compareCollectionGames,
  defaultDirectionFor,
  directionAfterSortChange,
  mergeVisibleOrder,
  moveInOrder,
  pruneOrder,
  seedManualOrder,
  sortCollectionGames
} from "./collectionOrder";
import {
  displaySortKey,
  resolveDisplayTitle,
  searchTitleHaystack,
  titleCandidates,
  titleInitial,
  titleLanguage
} from "./displayTitle";
import {
  COLLECTION_REORDER_TYPE,
  isCollectionReorderDrag,
  isExternalFileDrag
} from "./dragProtocol";
import {
  buildBulkImportPayload,
  groupLaunchCandidates,
  increasedLaunchScanOptions
} from "./bulkImport";
import {
  MEDIA_HERO_WIDTH,
  MEDIA_THUMB_WIDTH,
  heroMediaUrl,
  rawMediaUrl,
  selectGameHeroUrl,
  selectGameThumbUrl,
  thumbMediaUrl
} from "./mediaUrl";
import {
  adjustmentBlockedReason,
  adjustmentForTarget,
  displayPlaySeconds,
  formatPlayTime,
  getRecentTwoWeeksSeconds,
  hasPlayTimeAdjustment,
  liveSessionSeconds,
  parseTargetSeconds,
  splitPlayTimeDisplay
} from "./playTime";
import {
  createEditableDraft,
  diffGameDraft,
  formatBgmRating,
  formatPersonalRating,
  parseRatingInput
} from "./gameUtils";
import { resolveBookmarkUrlOffline } from "./bookmarkUrlResolver";
import type { Game } from "./types";

describe("displayTitle", () => {
  it("never misclassifies Japanese kanji-only titles as Chinese", () => {
    expect(titleLanguage("雨港の謎")).toBe("japanese");
    expect(titleLanguage("ミステリー")).toBe("japanese");
    expect(titleLanguage("미스테리")).toBe("korean");
    expect(titleLanguage("Fate/stay night")).toBe("latin");
    // Ambiguous Han-only text stays 'cjk', never falsely tagged 'chinese'
    expect(titleLanguage("銀色")).toBe("cjk");
    expect(titleLanguage("謎研究")).toBe("cjk");
    expect(titleLanguage("")).toBe("unknown");
    expect(titleLanguage(null)).toBe("unknown");
  });

  it("uses explicit provider language fields and aliases without misclassifying kanji", () => {
    const game = {
      title: "Silver",
      originalTitle: "銀色",
      localizedTitles: { ja: "銀色", en: "Silver" },
      titleAliases: [{ title: "银色", language: "zh" }, "Gin'iro"]
    };
    expect(resolveDisplayTitle(game, "chinese")).toBe("银色");
    expect(resolveDisplayTitle(game, "original")).toBe("銀色");
    expect(resolveDisplayTitle(game, "english")).toBe("Silver");

    // When no Chinese localized title or zh alias exists and primary title is Latin,
    // kanji-only originalTitle is NOT mistaken for Chinese.
    const noZh = {
      title: "Silver",
      originalTitle: "銀色",
      localizedTitles: { ja: "銀色", en: "Silver" }
    };
    expect(resolveDisplayTitle(noZh, "chinese")).toBe("銀色"); // falls back via ja/original, not mislabeled
    expect(titleCandidates(noZh).find((c) => c.title === "銀色")?.language).not.toBe("chinese");
  });

  it("respects manual title edits unless preferProviderName is enabled", () => {
    const renamed = {
      title: "我改的名字",
      originalTitle: "雨港の謎",
      localizedTitles: { ja: "雨港の謎", en: "Rainport" },
      metadataManualFields: ["title"],
      preferProviderName: false
    };
    expect(resolveDisplayTitle(renamed, "original")).toBe("我改的名字");
    expect(resolveDisplayTitle(renamed, "english")).toBe("我改的名字");

    const withProviderView = { ...renamed, preferProviderName: true };
    expect(resolveDisplayTitle(withProviderView, "original")).toBe("雨港の謎");
    expect(withProviderView.title).toBe("我改的名字");
  });

  it("covers all aliases in search haystack and aligns sort key with displayed name", () => {
    const game = {
      title: "雨港谜案",
      originalTitle: "雨港の謎",
      titleAliases: ["Rainport Case", { title: "う港", language: "ja" }]
    };
    const haystack = searchTitleHaystack(game);
    expect(haystack).toContain("雨港谜案");
    expect(haystack).toContain("雨港の謎");
    expect(haystack).toContain("rainport case");
    expect(haystack).toContain("う港");
    expect(displaySortKey(game, "original")).toBe("雨港の謎");
    expect(resolveDisplayTitle({}, "chinese")).toBe("");
    expect(titleInitial("1234")).toBe("0-9");
    expect(titleInitial("clannad")).toBe("C");
    expect(titleInitial("")).toBe("#");
  });
});

describe("collectionOrder", () => {
  it("preserves target slot for forward and backward adjacent and distant drags", () => {
    const base = ["a", "b", "c", "d"];
    expect(moveInOrder(base, "a", "b")).toEqual(["b", "a", "c", "d"]);
    expect(moveInOrder(base, "b", "a")).toEqual(["b", "a", "c", "d"]);
    expect(moveInOrder(base, "a", "d")).toEqual(["b", "c", "d", "a"]);
    expect(moveInOrder(base, "d", "b")).toEqual(["a", "d", "b", "c"]);
    expect(moveInOrder(base, "a", "a")).toEqual(base);
    expect(moveInOrder(base, "missing", "b")).toEqual(base);
  });

  it("rewrites only visible slots when reordering inside a filtered view", () => {
    expect(mergeVisibleOrder(["a", "b", "c", "d"], ["b", "d"], ["d", "b"])).toEqual([
      "a",
      "d",
      "c",
      "b"
    ]);
    expect(mergeVisibleOrder(["a", "b", "c", "d"], ["b", "d"], ["e", "b"])).toEqual([
      "a",
      "e",
      "c",
      "b"
    ]);
    expect(mergeVisibleOrder(["a", "b"], [], ["a"])).toEqual(["a", "b"]);
  });

  it("seeds manual order, applies unknown ids last, and prunes cleanly", () => {
    const seeded = seedManualOrder({ sort: "lastPlayed", direction: "desc", gameOrderIds: [] }, ["c", "a", "b"]);
    expect(seeded.sort).toBe("manual");
    expect(seeded.gameOrderIds).toEqual(["c", "a", "b"]);

    const manual = { sort: "manual" as const, direction: "asc" as const, gameOrderIds: ["a", "b"] };
    expect(seedManualOrder(manual, ["b", "a"])).toBe(manual);

    expect(
      applyManualOrder([{ id: "x" }, { id: "a" }, { id: "b" }], ["b", "a"]).map((g) => g.id)
    ).toEqual(["b", "a", "x"]);
    expect(pruneOrder(["a", "b", "c"], ["a", "c", "d"])).toEqual(["a", "c", "d"]);
  });

  it("handles collection keys, sort directions, and shared play-time/title sorting", () => {
    expect(collectionKey("all")).toBe("all");
    expect(collectionKey("unfiled")).toBe("unfiled");
    expect(collectionKey("shelf", "fav")).toBe("shelf:fav");
    expect(defaultDirectionFor("title")).toBe("asc");
    expect(defaultDirectionFor("lastPlayed")).toBe("desc");
    expect(directionAfterSortChange({ sort: "lastPlayed", direction: "desc" }, "title")).toBe("asc");
    expect(directionAfterSortChange({ sort: "title", direction: "desc" }, "title")).toBe("desc");

    const games: Game[] = [
      { id: "1", title: "Alpha", totalPlaySeconds: 100, playTimeAdjustmentSeconds: 3600 },
      { id: "2", title: "Beta", totalPlaySeconds: 1800, playTimeAdjustmentSeconds: 0 }
    ];
    const sorted = sortCollectionGames(
      games,
      { sort: "playTime", direction: "desc", gameOrderIds: [] },
      "chinese"
    );
    expect(sorted.map((g) => g.id)).toEqual(["1", "2"]);
    expect(
      games.slice().sort(compareCollectionGames("title", "asc", "chinese")).map((g) => g.id)
    ).toEqual(["1", "2"]);
  });
});

describe("playTime", () => {
  it("computes display total from automatic + adjustment + observed live session", () => {
    const now = Date.parse("2026-10-01T12:00:00.000Z");
    expect(
      displayPlaySeconds(
        {
          totalPlaySeconds: 7200,
          playTimeAdjustmentSeconds: 3600,
          currentSessionStartedAt: "2026-10-01T11:30:00.000Z",
          currentSessionObservedSeconds: 120
        },
        now
      )
    ).toBe(7200 + 3600 + 120);

    expect(displayPlaySeconds({ totalPlaySeconds: 100, playTimeAdjustmentSeconds: -500 })).toBe(0);
    expect(liveSessionSeconds({ currentSessionStartedAt: "invalid" })).toBe(0);
    expect(parseTargetSeconds({ hours: "2", minutes: "30" })).toBe(9000);
    expect(parseTargetSeconds({ hours: 1.5, minutes: 0 })).toBeNull();
    expect(parseTargetSeconds({ hours: 0, minutes: 60 })).toBeNull();
    expect(adjustmentForTarget(7200, 10800)).toBe(3600);
    expect(hasPlayTimeAdjustment({ playTimeAdjustmentSeconds: 60 })).toBe(true);
    expect(adjustmentBlockedReason({ currentSessionStartedAt: "2026-10-01T11:00:00Z" })).toBe("running");
    expect(formatPlayTime(0)).toBe("0 小时");
    expect(formatPlayTime(30)).toBe("不到 1 小时");
    expect(formatPlayTime(5400)).toBe("1.5 小时");
  });

  it("keeps recent two weeks based on real sessions only", () => {
    const now = Date.parse("2026-10-15T00:00:00.000Z");
    const total = getRecentTwoWeeksSeconds(
      {
        playTimeAdjustmentSeconds: 99999,
        sessions: [
          { sessionId: "old", startedAt: "2026-09-01T00:00:00Z", endedAt: "2026-09-01T01:00:00Z", durationSeconds: 3600 },
          { sessionId: "new", startedAt: "2026-10-10T00:00:00Z", endedAt: "2026-10-10T01:00:00Z", durationSeconds: 1800 }
        ]
      },
      now
    );
    expect(total).toBe(1800);
  });
});

describe("mediaUrl", () => {
  it("constructs /media/thumb, /media/hero, /media/raw URLs and preserves http/data fallbacks", () => {
    expect(thumbMediaUrl("D:\\Games\\雪色\\cover 1.png")).toBe(
      `/media/thumb?path=D%3A%5CGames%5C%E9%9B%AA%E8%89%B2%5Ccover+1.png&w=${MEDIA_THUMB_WIDTH}`
    );
    expect(heroMediaUrl("D:\\Games\\bg.jpg")).toBe(
      `/media/hero?path=D%3A%5CGames%5Cbg.jpg&w=${MEDIA_HERO_WIDTH}`
    );
    expect(rawMediaUrl("D:\\Games\\cover.png")).toBe("/media/raw?path=D%3A%5CGames%5Ccover.png");

    const sha = "a".repeat(64);
    expect(thumbMediaUrl(`sha256:${sha}`)).toBe(`/media/thumb/${sha}?w=${MEDIA_THUMB_WIDTH}`);
    expect(heroMediaUrl(sha)).toBe(`/media/hero/${sha}?w=${MEDIA_HERO_WIDTH}`);
    expect(rawMediaUrl(sha)).toBe(`/media/raw/${sha}`);

    expect(thumbMediaUrl("https://cdn.example.com/a.jpg")).toBe("https://cdn.example.com/a.jpg");
    expect(heroMediaUrl("data:image/png;base64,AAA")).toBe("data:image/png;base64,AAA");
    expect(selectGameThumbUrl({ coverPath: "c.jpg", backgroundPath: "b.jpg" })).toContain("/media/thumb");
    expect(selectGameHeroUrl({ coverPath: "c.jpg", backgroundPath: "b.jpg" })).toContain("/media/hero");
    expect(selectGameHeroUrl({ coverPath: "c.jpg" })).toContain("c.jpg");
  });
});

describe("dragProtocol", () => {
  it("isolates internal collection reorder drags from external OS file drops", () => {
    expect(isExternalFileDrag({ types: ["Files", "text/uri-list", COLLECTION_REORDER_TYPE] })).toBe(false);
    expect(isExternalFileDrag({ types: ["Files", COLLECTION_REORDER_TYPE] })).toBe(false);
    expect(isExternalFileDrag({ types: [COLLECTION_REORDER_TYPE] })).toBe(false);
    expect(isExternalFileDrag({ types: ["Files"] })).toBe(true);
    expect(isExternalFileDrag({ types: ["text/uri-list"] })).toBe(false);
    expect(isCollectionReorderDrag({ types: [COLLECTION_REORDER_TYPE] })).toBe(true);
  });
});

describe("bulkImport", () => {
  it("raises scan limits strictly above backend defaults and builds merge/split payloads accurately", () => {
    const raised = increasedLaunchScanOptions();
    expect(raised.maxDepth).toBeGreaterThanOrEqual(10);
    expect(raised.maxFiles).toBeGreaterThanOrEqual(12000);
    expect(raised.maxGameFolders).toBeGreaterThanOrEqual(4000);
    expect(raised.maxDurationMs).toBeGreaterThanOrEqual(240000);

    const candidates = [
      {
        title: "合集",
        executablePath: "D:\\Gal\\合集\\作品1\\a.exe",
        installPath: "D:\\Gal\\合集",
        workingDirectory: "D:\\Gal\\合集\\作品1",
        relativePath: "合集\\作品1\\a.exe",
        recommended: true,
        needsReview: false
      },
      {
        title: "合集",
        executablePath: "D:\\Gal\\合集\\作品2\\b.exe",
        installPath: "D:\\Gal\\合集",
        workingDirectory: "D:\\Gal\\合集\\作品2",
        relativePath: "合集\\作品2\\b.exe",
        recommended: false,
        needsReview: true
      }
    ];
    const groups = groupLaunchCandidates(candidates);
    const merged = buildBulkImportPayload(groups, [candidates[0].executablePath], []);
    expect(merged).toHaveLength(1);
    expect(merged[0].alternateLaunchPaths).toEqual(["D:\\Gal\\合集\\作品2\\b.exe"]);

    const split = buildBulkImportPayload(
      groups,
      [candidates[0].executablePath, candidates[1].executablePath],
      [groups[0].id]
    );
    expect(split).toHaveLength(2);
    expect(split.map((item) => item.title)).toEqual(["作品1", "作品2"]);
    expect(split.map((item) => item.installPath)).toEqual(["D:\\Gal\\合集\\作品1", "D:\\Gal\\合集\\作品2"]);
  });
});

describe("gameUtils rating & draft diff", () => {
  it("parses, formats, and diffs personal rating cleanly including clearing back to 0", () => {
    expect(parseRatingInput("")).toBe(0);
    expect(parseRatingInput("8.74")).toBe(8.7);
    expect(parseRatingInput("10")).toBe(10);
    expect(parseRatingInput("-1")).toBeNull();
    expect(parseRatingInput("10.5")).toBeNull();
    expect(formatPersonalRating(undefined)).toBe("未评分");
    expect(formatPersonalRating(0)).toBe("未评分");
    expect(formatPersonalRating(8.5)).toBe("8.5 / 10");

    const base = createEditableDraft({ id: "g1", title: "A", rating: 8.5, ratingNote: "节奏舒服" });
    expect(base.rating).toBe(8.5);
    expect(base.ratingNote).toBe("节奏舒服");
    expect(diffGameDraft(base, { ...base })).toBeNull();
    expect(diffGameDraft(base, { ...base, rating: 9.2 })).toEqual({ mode: "manual", rating: 9.2 });
    expect(diffGameDraft(base, { ...base, ratingNote: "二周目神作" })).toEqual({ mode: "manual", ratingNote: "二周目神作" });
    expect(diffGameDraft(base, { ...base, rating: 0 })).toEqual({ mode: "manual", rating: 0 });

    expect(splitPlayTimeDisplay(0)).toEqual({ value: "0", unit: "小时" });
    expect(splitPlayTimeDisplay(30)).toEqual({ prefix: "不到 ", value: "1", unit: "小时" });
    expect(splitPlayTimeDisplay(3.8 * 3600)).toEqual({ value: "3.8", unit: "小时" });
    expect(splitPlayTimeDisplay(78 * 3600)).toEqual({ value: "78", unit: "小时" });
  });

  it("formats Bangumi rating honestly without false 查询中 when idle", () => {
    expect(formatBgmRating({ id: "g1", title: "A" })).toBe("尚未查询");
    expect(formatBgmRating({ id: "g1", title: "A" }, { busy: true })).toBe("查询中");
    expect(formatBgmRating({ id: "g1", title: "A", bgmRatingStatus: "network_error" })).toBe("暂时无法连接");
    expect(formatBgmRating({ id: "g1", title: "A", bgmRatingCheckedAt: "2026-12-01T00:00:00Z" })).toBe("暂无");
    expect(formatBgmRating({ id: "g1", title: "A", bgmScore: 8.8, bgmScoreCount: 1200 })).toBe("8.8 / 1200人");
    expect(collectionKey("wishlist")).toBe("wishlist");
  });

  it("resolves search URLs and known game page URLs into clean bookmark templates", () => {
    const qRes = resolveBookmarkUrlOffline("https://example.org/list?tag=adv&keyword=Clannad&page=2");
    expect(qRes.urlTemplate).toContain("keyword={originalTitle}");
    expect(qRes.urlTemplate).not.toContain("page=2");

    const bgmRes = resolveBookmarkUrlOffline("https://bgm.tv/subject/1145");
    expect(bgmRes.name).toBe("Bangumi");
    expect(bgmRes.urlTemplate).toBe("https://bgm.tv/subject_search/{title}?cat=4");

    const dlsiteRes = resolveBookmarkUrlOffline("https://www.dlsite.com/maniax/work/=/product_id/RJ012345.html");
    expect(dlsiteRes.urlTemplate).toBe("https://www.dlsite.com/maniax/fsr/=/language/jp/keyword/{originalTitle}");
  });
});
