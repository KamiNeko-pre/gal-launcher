import type {
  Bookshelf,
  CloudSyncSettings,
  CollectionPreference,
  CustomBookmark,
  EnhancementToolStatus,
  ExtensionSummary,
  Game,
  LLMTranslatorSettings,
  MachinePreferences,
  MetadataQueueSummary,
  PlayStatsSummary,
  SaveBackup,
  TranslatorToolSettings
} from "../domain/types";
import { normalizeProviderSettings } from "../domain/providerSettings";
import type { LauncherAPI } from "./contract";
import { resolveBookmarkUrlOffline } from "../domain/bookmarkUrlResolver";
import { ApiError } from "./errors";

const DEFAULT_BOOKMARKS: CustomBookmark[] = [
  { id: "vndb", name: "VNDB", urlTemplate: "https://vndb.org/v?sq={originalTitle}", builtIn: true },
  { id: "ymgal", name: "月幕 Galgame", urlTemplate: "https://www.ymgal.games/search?type=game&keyword={title}", builtIn: true },
  { id: "bgm", name: "Bangumi", urlTemplate: "https://bgm.tv/subject_search/{originalTitle}?cat=4", builtIn: true },
  { id: "steam", name: "Steam", urlTemplate: "https://store.steampowered.com/search/?term={originalTitle}", builtIn: true },
  { id: "dlsite", name: "DLsite", urlTemplate: "https://www.dlsite.com/maniax/fsr/=/keyword/{originalTitle}", builtIn: true }
];

function computePreviewPlayStats(allGames: Game[], year: number): PlayStatsSummary {
  const statusCounts: Record<string, number> = {};
  const monthlySeconds = new Array<number>(12).fill(0);
  const monthlySessions = new Array<number>(12).fill(0);
  const hourlySeconds = new Array<number>(24).fill(0);
  const hourlySessions = new Array<number>(24).fill(0);
  const dayMap = new Map<
    string,
    { seconds: number; sessions: number; games: Map<string, { gameId: string; title: string; seconds: number }> }
  >();
  const devSeconds = new Map<string, number>();
  const tagSeconds = new Map<string, number>();
  let totalSeconds = 0;
  let totalSessions = 0;

  const topGames = allGames
    .map((g) => {
      let yearSessions = 0;
      const secs = (g.sessions || []).reduce((acc, s) => {
        const d = new Date(s.startedAt);
        if (!Number.isFinite(d.getTime()) || d.getFullYear() !== year) return acc;
        const dur = Math.max(0, s.durationSeconds || 0);
        if (dur <= 0) return acc;
        monthlySeconds[d.getMonth()] += dur;
        monthlySessions[d.getMonth()] += 1;
        hourlySeconds[d.getHours()] += dur;
        hourlySessions[d.getHours()] += 1;
        const isoDate = `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
        const prev = dayMap.get(isoDate) || { seconds: 0, sessions: 0, games: new Map() };
        const prevGame = prev.games.get(g.id) || { gameId: g.id, title: g.title, seconds: 0 };
        prev.games.set(g.id, { ...prevGame, seconds: prevGame.seconds + dur });
        dayMap.set(isoDate, { seconds: prev.seconds + dur, sessions: prev.sessions + 1, games: prev.games });
        totalSeconds += dur;
        totalSessions += 1;
        yearSessions += 1;
        return acc + dur;
      }, 0);
      const st = g.status || "未开始";
      statusCounts[st] = (statusCounts[st] || 0) + 1;
      if (secs > 0) {
        if (g.developer) devSeconds.set(g.developer, (devSeconds.get(g.developer) || 0) + secs);
        for (const tag of g.tags || []) tagSeconds.set(tag, (tagSeconds.get(tag) || 0) + secs);
      }
      return { id: g.id, name: g.title, seconds: secs, sessionCount: yearSessions, coverPath: g.coverPath };
    })
    .filter((item) => item.seconds > 0)
    .sort((a, b) => b.seconds - a.seconds)
    .slice(0, 8);

  let peakHour = -1;
  let maxHourSecs = 0;
  for (let h = 0; h < 24; h += 1) {
    if (hourlySeconds[h] > maxHourSecs) {
      maxHourSecs = hourlySeconds[h];
      peakHour = h;
    }
  }

  const heatmap = Array.from(dayMap.entries())
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([date, info]) => {
      const mins = Math.round(info.seconds / 60);
      const level = mins >= 180 ? 4 : mins >= 90 ? 3 : mins >= 30 ? 2 : 1;
      const games = Array.from(info.games.values()).sort((a, b) => b.seconds - a.seconds);
      return { date, count: mins, level, seconds: info.seconds, sessions: info.sessions, games };
    });

  return {
    year,
    availableYears: [year],
    totalSeconds,
    totalRecordedSeconds: totalSeconds,
    totalSessions,
    activeDays: dayMap.size,
    longestStreakDays: dayMap.size > 0 ? 1 : 0,
    averageSessionSeconds: totalSessions > 0 ? Math.round(totalSeconds / totalSessions) : 0,
    peakHour,
    heatmap,
    monthlySeconds,
    monthlySessions,
    hourlySeconds,
    hourlySessions,
    statusCounts,
    topGames,
    topDevelopers: Array.from(devSeconds.entries()).map(([name, seconds]) => ({ name, seconds })).sort((a, b) => b.seconds - a.seconds).slice(0, 6),
    topTags: Array.from(tagSeconds.entries()).map(([name, seconds]) => ({ name, seconds })).sort((a, b) => b.seconds - a.seconds).slice(0, 8)
  };
}

/**
 * Browser-only fallback API for standalone Vite dev preview and unit tests
 * when `window.go` Wails bindings are not present.
 */
export function createPreviewLauncherApi(initialGames: Game[] = []): LauncherAPI {
  const games = new Map(initialGames.map((g) => [g.id, { ...g }]));
  const bookshelves: Bookshelf[] = [];
  const preferences: Record<string, CollectionPreference> = {};
  const saveBackups = new Map<string, SaveBackup[]>();
  let customBookmarks: CustomBookmark[] = DEFAULT_BOOKMARKS.map((b) => ({ ...b }));
  let extensions: ExtensionSummary[] = [];
  let cloudSync: CloudSyncSettings = {
    enabled: false,
    provider: "",
    hasPassword: false,
    autoBackupOnExit: false,
    maxBackupsPerGame: 10
  };
  let llmSettings: LLMTranslatorSettings = { enabled: false, endpoint: "", model: "", hasApiKey: false };
  let translatorTools: TranslatorToolSettings = {
    lunaPath: "",
    textractorPath: "",
    autoLaunchLuna: false,
    autoAttachTextractor: false
  };
  let machinePrefs: MachinePreferences = {
    themeId: "cinema",
    displayLanguage: "chinese",
    startFullscreen: false
  };
  let previewProviders = normalizeProviderSettings({});
  let fullscreen = false;

  const emptyQueueSummary: MetadataQueueSummary = {
    total: 0,
    processed: 0,
    autoCompleted: 0,
    review: 0,
    unmatched: 0,
    failed: 0,
    remaining: 0,
    pending: 0,
    processing: 0
  };

  return {
    library: {
      loadLibraryDocument: async () => ({
        version: 3,
        state: games.size ? "ok" : "empty",
        games: Array.from(games.values()),
        bookshelves: bookshelves.slice(),
        collectionPreferences: { ...preferences },
        recentlyRemoved: []
      }),
      getLibraryStatus: async () => ({ state: games.size ? "ok" : "empty" }),
      patchGame: async (id, patch) => {
        const existing = games.get(id);
        if (!existing) throw new ApiError(`找不到游戏: ${id}`, { code: "NOT_FOUND" });
        const { mode: _mode, clearNsfw, ...fields } = patch;
        const next: Game = { ...existing, ...fields, updatedAt: new Date().toISOString() };
        if (clearNsfw) delete next.nsfw;
        games.set(id, next);
        return next;
      },
      setCollectionPreference: async (key, pref) => {
        preferences[key] = { ...pref, gameOrderIds: pref.gameOrderIds.slice() };
      },
      createBookshelf: async (name) => {
        const shelf: Bookshelf = {
          id: crypto.randomUUID(),
          name: name.trim(),
          createdAt: new Date().toISOString()
        };
        bookshelves.push(shelf);
        return shelf;
      },
      renameBookshelf: async (id, name) => {
        const shelf = bookshelves.find((item) => item.id === id);
        if (!shelf) throw new ApiError("找不到书架", { code: "NOT_FOUND" });
        shelf.name = name.trim();
        return { ...shelf };
      },
      reorderBookshelves: async (orderedIds) => {
        const order = new Map(orderedIds.map((id, i) => [id, i]));
        bookshelves.sort(
          (a, b) =>
            (order.get(a.id) ?? Number.MAX_SAFE_INTEGER) -
            (order.get(b.id) ?? Number.MAX_SAFE_INTEGER)
        );
        return bookshelves.slice();
      },
      deleteBookshelf: async (id) => {
        const idx = bookshelves.findIndex((item) => item.id === id);
        if (idx >= 0) bookshelves.splice(idx, 1);
      },
      assignBookshelves: async (gameIds, bookshelfIds) => {
        const updated: Game[] = [];
        for (const id of gameIds) {
          const game = games.get(id);
          if (!game) continue;
          const nextIds = Array.from(new Set([...(game.bookshelfIds || []), ...bookshelfIds]));
          const next = { ...game, bookshelfIds: nextIds };
          games.set(id, next);
          updated.push(next);
        }
        return updated;
      },
      removeGamesFromBookshelf: async (gameIds, bookshelfId) => {
        const updated: Game[] = [];
        for (const id of gameIds) {
          const game = games.get(id);
          if (!game) continue;
          const next = {
            ...game,
            bookshelfIds: (game.bookshelfIds || []).filter((s) => s !== bookshelfId)
          };
          games.set(id, next);
          updated.push(next);
        }
        return updated;
      }
    },
    session: {
      launchGame: async () => ({ launched: false, reason: "missing-executable" }),
      getActiveSessions: async () => [],
      retryMagpieScaling: async (gameId, sessionId) => ({ gameId, sessionId, code: "session_ended", message: "预览模式没有运行中的游戏。" }),
      retrySessionSave: async () => ({ ok: true }),
      forceEndSession: async () => undefined,
      applyPlayTimeAdjustment: async ({ gameId }) => ({
        ok: false,
        reason: "preview",
        game: games.get(gameId)
      }),
      getPlayStats: async (year) => computePreviewPlayStats(Array.from(games.values()), year),
      addManualPlaySession: async (req) => {
        const existing = games.get(req.gameId);
        if (!existing) throw new ApiError("游戏不存在", { code: "NOT_FOUND" });
        const dur = Math.max(60, Math.round(req.durationMinutes * 60));
        const startedAt = `${req.date}T12:00:00Z`;
        const next: Game = {
          ...existing,
          playCount: (existing.playCount || 0) + 1,
          totalPlaySeconds: (existing.totalPlaySeconds || 0) + dur,
          sessions: [...(existing.sessions || []), { sessionId: crypto.randomUUID(), startedAt, endedAt: startedAt, durationSeconds: dur }]
        };
        games.set(req.gameId, next);
        return next;
      }
    },
    import: {
      scanLaunchRoots: async (roots) => ({ rootPaths: roots, rootPath: roots.join("; "), scannedFiles: 0, skippedLinks: 0, skippedDirectories: 0, limitReached: false, candidates: [], items: [] }),
      scanLaunchCandidates: async (rootPath) => ({
        rootPath,
        scannedFiles: 0,
        skippedLinks: 0,
        skippedDirectories: 0,
        limitReached: false,
        candidates: [],
        items: []
      }),
      cancelLaunchScan: async () => true,
      pickLaunchFile: async () => null,
      pickIsoFile: async () => null,
      pickFolder: async () => null,
      pickImage: async () => null,
      getLaunchIconMetadata: async (filePath) => ({
        fileName: filePath,
        exists: false,
        fileSize: null,
        modifiedAt: null,
        shortcutError: null,
        iconDataUrl: "",
        iconSource: "",
        iconFallback: true,
        fileType: "UNKNOWN",
        targetPath: null,
        targetArguments: null,
        targetWorkingDirectory: null
      }),
      importGames: async (items) => {
        const now = new Date().toISOString();
        const created: Game[] = [];
        for (const item of items) {
          const id = crypto.randomUUID();
          const game: Game = {
            id,
            title: item.title.trim() || "未命名作品",
            originalTitle: item.originalTitle,
            developer: item.developer,
            releaseDate: item.releaseDate,
            executablePath: item.executablePath,
            installPath: item.installPath,
            workingDirectory: item.workingDirectory,
            isoPath: item.isoPath,
            isoInternalPath: item.isoInternalPath,
            isoVolumeIndex: item.isoVolumeIndex,
            isoVolumeLabel: item.isoVolumeLabel,
            isoVolumeFileSystem: item.isoVolumeFileSystem,
            isoPurpose: item.isoPurpose,
            coverPath: item.coverPath,
            backgroundPath: item.backgroundPath,
            tags: item.tags ?? [],
            status: "未开始",
            createdAt: now,
            updatedAt: now
          };
          games.set(id, game);
          created.push(game);
        }
        return created;
      },
      importDroppedPaths: async () => ({ games: [] }),
      scanLocalSteamGames: async () => ({ source: "local", games: [], warnings: [] }),
      fetchSteamOwnedGames: async () => ({ source: "webapi", games: [], warnings: [] }),
      importSteamGames: async () => ({ created: [], updated: [], skipped: 0 })
    },
    metadata: {
      enqueueMetadata: async () => emptyQueueSummary,
      getMetadataQueue: async () => ({ summary: emptyQueueSummary, tasks: [] }),
      cancelMetadataQueue: async () => emptyQueueSummary,
      resumeMetadataQueue: async () => emptyQueueSummary,
      retryMetadataFailures: async () => [],
      dismissMetadataTask: async () => emptyQueueSummary,
      resolveMetadataReview: async (gameId, result) => ({ id: gameId, status: result.kind === "dismiss" ? "dismissed" : "unmatched", game: games.get(gameId) }),
      searchMetadataCandidates: async () => [],
      applyMetadataPatch: async ({ gameId }) => {
        const game = games.get(gameId);
        if (!game) throw new ApiError("游戏不存在", { code: "NOT_FOUND" });
        return game;
      },
      retranslateDescription: async (gameId) => {
        const game = games.get(gameId);
        if (!game) throw new ApiError("游戏不存在", { code: "NOT_FOUND" });
        return game;
      },
      lookupBangumiRating: async (gameId) => {
        const game = games.get(gameId);
        if (!game) throw new ApiError("游戏不存在", { code: "NOT_FOUND" });
        return game;
      },
      openBangumi: async (gameId) => {
        const game = games.get(gameId);
        if (!game) throw new ApiError("游戏不存在", { code: "NOT_FOUND" });
        return { game, url: "", matched: false, error: "当前预览环境未连接 Bangumi 在线服务" };
      },
      rescanLocalMetadata: async (gameId) => {
        const game = games.get(gameId);
        if (!game) throw new ApiError("游戏不存在", { code: "NOT_FOUND" });
        return game;
      },
      fetchDiscoverFeed: async (req) => ({
        source: req.source,
        mode: req.mode,
        query: req.query,
        page: req.page || 1,
        hasMore: false,
        cached: false,
        fetchedAt: new Date().toISOString(),
        items: []
      }),
      addDiscoverItemToWishlist: async (item) => {
        const id = crypto.randomUUID();
        const now = new Date().toISOString();
        const created: Game = {
          id,
          title: item.title,
          originalTitle: item.originalTitle,
          developer: item.developer,
          releaseDate: item.releaseDate,
          description: item.description,
          coverPath: item.coverUrl,
          metadataSource: item.source,
          metadataSourceId: item.sourceId,
          tags: item.tags || [],
          status: "想玩",
          createdAt: now,
          updatedAt: now
        };
        games.set(id, created);
        return created;
      },
      getBookmarksAndExtensions: async () => ({ bookmarks: customBookmarks, extensions }),
      saveCustomBookmarks: async (next) => {
        customBookmarks = next.slice();
        return customBookmarks;
      },
      resolveBookmarkURL: async (rawUrl) => resolveBookmarkUrlOffline(rawUrl),
      importDeclarativeExtension: async (jsonContent) => {
        const parsed = JSON.parse(jsonContent) as ExtensionSummary;
        extensions = [...extensions.filter((e) => e.id !== parsed.id), parsed];
        return parsed;
      },
      toggleExtension: async (id, enabled) => {
        extensions = extensions.map((e) => (e.id === id ? { ...e, enabled } : e));
        return extensions;
      },
      deleteExtension: async (id) => {
        extensions = extensions.filter((e) => e.id !== id);
        return extensions;
      },
      searchExtensions: async () => [],
      getLLMTranslatorSettings: async () => ({ ...llmSettings }),
      saveLLMTranslatorSettings: async (req) => {
        llmSettings = {
          enabled: req.enabled,
          endpoint: req.endpoint,
          model: req.model,
          hasApiKey: req.clearApiKey ? false : Boolean(req.apiKey || llmSettings.hasApiKey),
          targetLanguage: req.targetLanguage
        };
        return { ...llmSettings };
      }
    },
    cover: {
      findCoverCandidates: async () => [],
      cancelCoverSearch: async () => undefined,
      testCoverGateway: async (rawUrl) => ({
        ok: Boolean(rawUrl.trim()),
        url: rawUrl.trim(),
        version: "preview",
        latencyMs: 12,
        capabilities: { steamGridDB: true, igdb: true, cngal: true, vndb: true, steam: true },
        cachedEntries: 0,
        cachedAssets: 0,
        message: rawUrl.trim() ? "连接正常" : "请先输入搜图网关地址"
      }),
      applyCover: async (gameId, path) => {
        const game = games.get(gameId);
        if (!game) throw new ApiError("游戏不存在", { code: "NOT_FOUND" });
        const next = { ...game, coverPath: path };
        games.set(gameId, next);
        return next;
      },
      archiveRemoteCovers: async () => ({ archived: 0, failed: 0, updatedGames: 0 }),
      getCacheStats: async () => ({ root: "", directories: [], totalFiles: 0, totalBytes: 0 }),
      setCacheLimit: async (limitBytes) => ({
        root: "",
        directories: [],
        totalFiles: 0,
        totalBytes: 0,
        limitBytes
      }),
      cleanCache: async (limitBytes) => ({
        limitBytes,
        beforeBytes: 0,
        afterBytes: 0,
        deleted: [],
        skipped: []
      }),
      pickCacheFolder: async () => null,
      migrateCache: async () => ({ root: "", directories: [], totalFiles: 0, totalBytes: 0 })
    },
    backup: {
      softDeleteGames: async () => ({ removed: [], skipped: [], missing: [], recentlyRemoved: [] }),
      restoreGames: async () => ({
        restored: [],
        expired: [],
        conflicts: [],
        unavailable: [],
        recentlyRemoved: []
      }),
      listRecentlyRemoved: async () => [],
      purgeExpiredTrash: async () => 0,
      exportPortableLibrary: async () => null,
      importPortableLibrary: async () => null,
      detectLegacyV3Library: async () => ({ found: false }),
      importLegacyV3Library: async () => null,
      listSaveBackups: async (gameId) => saveBackups.get(gameId) || [],
      createSaveBackup: async () => {
        throw new ApiError("预览模式不支持创建存档备份", { code: "PREVIEW_UNSUPPORTED" });
      },
      pickSavePath: async () => null,
      findSavePathCandidates: async () => [],
      discoverSavePathCandidates: async () => [],
      restoreSaveBackup: async () => {
        throw new ApiError("预览模式不支持恢复存档备份", { code: "PREVIEW_UNSUPPORTED" });
      },
      archiveGame: async (req) => {
        const game = games.get(req.gameId);
        if (!game) throw new ApiError("游戏不存在", { code: "NOT_FOUND" });
        const next: Game = { ...game, archived: true, archivedInstallPath: game.installPath, archivedAt: new Date().toISOString(), executablePath: "", installPath: "" };
        games.set(req.gameId, next);
        return { game: next, backup: null, movedToRecycleBin: false, recycleWarning: req.moveFilesToRecycleBin ? "预览模式不会移动本地文件。" : undefined };
      },
      unarchiveAndRebindGame: async (gameId, executablePath, installPath) => {
        const game = games.get(gameId);
        if (!game) throw new ApiError("游戏不存在", { code: "NOT_FOUND" });
        const next: Game = { ...game, archived: false, archivedInstallPath: undefined, archivedAt: "", executablePath, installPath };
        games.set(gameId, next);
        return { game: next };
      },
      pinSaveBackup: async (gameId, backupId, pinned, note) => {
        const list = saveBackups.get(gameId) || [];
        let updated: SaveBackup | undefined;
        saveBackups.set(gameId, list.map((b) => (b.id === backupId ? (updated = { ...b, pinned, note }) : b)));
        if (!updated) throw new ApiError("备份不存在", { code: "NOT_FOUND" });
        return updated;
      },
      deleteSaveBackup: async (gameId, backupId) => {
        saveBackups.set(gameId, (saveBackups.get(gameId) || []).filter((b) => b.id !== backupId));
      },
      getCloudSyncSettings: async () => ({ ...cloudSync }),
      saveCloudSyncSettings: async (req) => {
        cloudSync = {
          enabled: req.enabled,
          provider: req.provider,
          localFolderPath: req.localFolderPath,
          webdavUrl: req.webdavUrl,
          webdavUsername: req.webdavUsername,
          hasPassword: req.clearPassword ? false : Boolean(req.webdavPassword || cloudSync.hasPassword),
          autoBackupOnExit: req.autoBackupOnExit,
          maxBackupsPerGame: req.maxBackupsPerGame,
          autoSyncAfterBackup: req.autoSyncAfterBackup
        };
        return { ...cloudSync };
      },
      testCloudSyncConnection: async () => ({ ok: true, provider: cloudSync.provider || "local", message: "预览模式连接测试成功" }),
      syncGameSaves: async (_gameId, direction) => ({ ok: true, direction, uploaded: 0, downloaded: 0, skipped: 0 }),
      purgeOrphanAssets: async () => 0
    },
    integration: {
      getEnhancementTools: async (): Promise<EnhancementToolStatus[]> => [
        {
          id: "localeEmulator",
          name: "Locale Emulator",
          version: "2.5.0.1",
          sourceUrl: "https://github.com/xupefei/Locale-Emulator/releases",
          license: "LGPL-3.0",
          executable: "LEProc.exe",
          status: "available",
          executablePath: "preview/LEProc.exe",
          reused: false
        },
        {
          id: "magpie",
          name: "Magpie",
          version: "0.11.1",
          sourceUrl: "https://github.com/Blinue/Magpie/releases",
          license: "GPL-3.0",
          executable: "Magpie.exe",
          status: "available",
          executablePath: "preview/Magpie.exe",
          reused: false
        },
        {
          id: "lunaTranslator",
          name: "LunaTranslator",
          version: "latest",
          sourceUrl: "https://github.com/HIllya51/LunaTranslator/releases",
          license: "GPL-3.0",
          executable: "LunaTranslator.exe",
          status: "available",
          executablePath: translatorTools.lunaPath || "preview/LunaTranslator.exe",
          reused: false
        }
      ],
      installEnhancementTool: async () => {
        throw new ApiError("预览模式不支持安装工具", { code: "PREVIEW_UNSUPPORTED" });
      },
      selectExistingEnhancementTool: async () => {
        throw new ApiError("预览模式不支持工具配置", { code: "PREVIEW_UNSUPPORTED" });
      },
      validateEnhancementTool: async () => null,
      pickEnhancementToolArchive: async () => null,
      getMagpiePresets: async () => [],
      mountIso: async () => {
        throw new ApiError("预览模式不支持挂载 ISO", { code: "PREVIEW_UNSUPPORTED" });
      },
      releaseIso: async () => ({ released: true }),
      getTranslatorToolSettings: async () => ({ ...translatorTools }),
      saveTranslatorToolSettings: async (next) => {
        translatorTools = { ...next };
        return { ...translatorTools };
      },
      launchLunaForGame: async () => ({ launched: true, message: "预览模式模拟启动 LunaTranslator" }),
      exportLunaDictionary: async () => ({ ok: true, filePath: "noundictconfig_ex.json", entryCount: 0 })
    },
    window: {
      toggleFullscreen: async () => {
        fullscreen = !fullscreen;
        return fullscreen;
      },
      isFullscreen: async () => fullscreen,
      getMachinePreferences: async () => ({ ...machinePrefs }),
      setMachinePreferences: async (patch) => {
        machinePrefs = { ...machinePrefs, ...patch };
        return { ...machinePrefs };
      },
      getProviderSettings: async () => ({
        ok: true,
        configured: false,
        settings: previewProviders
      }),
      setProviderSettings: async (patch) => {
        previewProviders = normalizeProviderSettings({ ...previewProviders, ...patch });
        return { ok: true, settings: previewProviders };
      },
      openPath: async () => undefined,
      openExternalUrl: async (url) => {
        const trimmed = String(url ?? "").trim();
        if (!/^https?:\/\//i.test(trimmed)) {
          throw new ApiError("仅支持打开 http/https 外部链接", { code: "INVALID_URL" });
        }
        if (typeof window !== "undefined" && typeof window.open === "function") {
          window.open(trimmed, "_blank", "noopener,noreferrer");
        }
      },
      reportFirstPaint: async () => undefined,
      getAppVersion: async () => "2.0.0",
      checkForUpdates: async () => ({
        currentVersion: "2.0.0",
        latestVersion: "2.0.0",
        tagName: "v2.0.0",
        name: "Gal Launcher v2.0.0",
        releaseUrl: "https://github.com/KamiNeko-pre/gal-launcher/releases/latest",
        assetName: "Gal-Launcher-2.0.0-win-x64.zip",
        downloadUrl: "https://github.com/KamiNeko-pre/gal-launcher/releases/download/v2.0.0/Gal-Launcher-2.0.0-win-x64.zip",
        updateAvailable: false,
        checkedSource: "预览模式",
        checkedAt: new Date().toISOString(),
        canAutoReplace: false
      }),
      downloadUpdate: async () => {
        throw new ApiError("预览模式不支持下载更新", { code: "PREVIEW_UNSUPPORTED" });
      },
      cancelUpdateDownload: async () => false,
      getPendingUpdate: async () => null,
      applyUpdateAndRestart: async () => {
        throw new ApiError("预览模式不支持重启更新", { code: "PREVIEW_UNSUPPORTED" });
      }
    }
  };
}
