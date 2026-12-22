import type { LauncherAPI } from "./contract";
import { ApiError, normalizeApiError } from "./errors";
import { createPreviewLauncherApi } from "./previewClient";

export type {
  BackupServiceAPI,
  CoverServiceAPI,
  ImportServiceAPI,
  IntegrationServiceAPI,
  LauncherAPI,
  LibraryServiceAPI,
  MetadataServiceAPI,
  SessionServiceAPI,
  WindowServiceAPI
} from "./contract";
export { ApiError, normalizeApiError, sanitizeErrorMessage } from "./errors";
export { createPreviewLauncherApi } from "./previewClient";

type RawGoMethod = (...args: unknown[]) => Promise<unknown>;
type RawGoService = Record<string, RawGoMethod>;
export type RawGoRoot = Record<string, Record<string, RawGoService> | undefined>;

function findService(goRoot: RawGoRoot, serviceName: string): RawGoService | null {
  if (goRoot.app?.[serviceName]) return goRoot.app[serviceName];
  if (goRoot.main?.[serviceName]) return goRoot.main[serviceName];
  for (const pkg of Object.values(goRoot)) {
    if (pkg && typeof pkg === "object" && serviceName in pkg && pkg[serviceName]) {
      return pkg[serviceName];
    }
  }
  return null;
}

function invokeWails<T>(
  goRoot: RawGoRoot,
  serviceName: string,
  methodName: string,
  ...args: unknown[]
): Promise<T> {
  const service = findService(goRoot, serviceName);
  const candidateNames = [
    methodName,
    methodName.charAt(0).toUpperCase() + methodName.slice(1)
  ];
  const fn = candidateNames
    .map((name) => service?.[name])
    .find((item) => typeof item === "function");
  if (!fn) {
    return Promise.reject(
      new ApiError(`后端服务方法未绑定: ${serviceName}.${candidateNames[1]}`, {
        code: "BINDING_MISSING"
      })
    );
  }
  return fn(...args).then(
    (result) => result as T,
    (error) => {
      throw normalizeApiError(error, `${serviceName}.${candidateNames[1]} 调用失败`);
    }
  );
}

/** Builds a typed `LauncherAPI` backed by Wails `window.go` service bindings. */
export function createWailsLauncherApi(goRoot: RawGoRoot): LauncherAPI {
  const call = <T>(service: string, method: string, ...args: unknown[]) =>
    invokeWails<T>(goRoot, service, method, ...args);

  return {
    library: {
      loadLibraryDocument: () => call("LibraryService", "LoadLibraryDocument"),
      getLibraryStatus: () => call("LibraryService", "GetLibraryStatus"),
      patchGame: (id, patch) => call("LibraryService", "PatchGame", id, patch),
      setCollectionPreference: (key, pref) => call("LibraryService", "SetCollectionPreference", key, pref),
      createBookshelf: (name) => call("LibraryService", "CreateBookshelf", name),
      renameBookshelf: (id, name) => call("LibraryService", "RenameBookshelf", id, name),
      reorderBookshelves: (orderedIds) => call("LibraryService", "ReorderBookshelves", orderedIds),
      deleteBookshelf: (id) => call("LibraryService", "DeleteBookshelf", id),
      assignBookshelves: (gameIds, bookshelfIds) => call("LibraryService", "AssignBookshelves", gameIds, bookshelfIds),
      removeGamesFromBookshelf: (gameIds, bookshelfId) => call("LibraryService", "RemoveGamesFromBookshelf", gameIds, bookshelfId)
    },
    session: {
      launchGame: (gameId, integrationSettings) => call("SessionService", "LaunchGame", gameId, integrationSettings),
      getActiveSessions: () => call("SessionService", "GetActiveSessions"),
      retryMagpieScaling: (gameId, sessionId) => call("SessionService", "RetryMagpieScaling", gameId, sessionId),
      retrySessionSave: (sessionId) => call("SessionService", "RetrySessionSave", sessionId),
      forceEndSession: (sessionId) => call("SessionService", "ForceEndSession", sessionId),
      applyPlayTimeAdjustment: (payload) => call("SessionService", "ApplyPlayTimeAdjustment", payload),
      getPlayStats: (year) => call("SessionService", "GetPlayStats", year),
      addManualPlaySession: (req) => call("SessionService", "AddManualPlaySession", req)
    },
    import: {
      scanLaunchRoots: (roots, options) => call("ImportService", "ScanLaunchRoots", roots, options),
      scanLaunchCandidates: (rootPath, options) => call("ImportService", "ScanLaunchCandidates", rootPath, options),
      cancelLaunchScan: () => call("ImportService", "CancelLaunchScan"),
      pickLaunchFile: (defaultPath) => call("ImportService", "PickLaunchFile", defaultPath ?? ""),
      pickIsoFile: () => call("ImportService", "PickIsoFile"),
      pickFolder: () => call("ImportService", "PickFolder"),
      pickImage: () => call("ImportService", "PickImage"),
      getLaunchIconMetadata: (filePath) => call("ImportService", "GetLaunchIconMetadata", filePath),
      previewRootRebind: (oldRoot, newRoot) => call("ImportService", "PreviewRootRebind", oldRoot, newRoot),
      applyRootRebind: (oldRoot, newRoot, choices) => call("ImportService", "ApplyRootRebind", oldRoot, newRoot, choices),
      importGamesDetailed: (items) => call("ImportService", "ImportGamesDetailed", items),
      importGames: (items) => call("ImportService", "ImportGames", items),
      importDroppedPaths: (paths) => call("ImportService", "ImportDroppedPaths", paths),
      scanLocalSteamGames: (accountId) => accountId ? call("ImportService", "ScanLocalSteamAccount", accountId) : call("ImportService", "ScanLocalSteamGames"),
      fetchSteamOwnedGames: (steamId, apiKey) => call("ImportService", "FetchSteamOwnedGames", steamId, apiKey),
      importSteamGames: (items) => call("ImportService", "ImportSteamGames", items)
    },
    metadata: {
      enqueueMetadata: (gameIds) => call("MetadataService", "EnqueueMetadata", gameIds),
      getMetadataQueue: () => call("MetadataService", "GetMetadataQueue"),
      cancelMetadataQueue: () => call("MetadataService", "CancelMetadataQueue"),
      resumeMetadataQueue: () => call("MetadataService", "ResumeMetadataQueue"),
      retryMetadataFailures: () => call("MetadataService", "RetryMetadataFailures"),
      dismissMetadataTask: (gameId) => call("MetadataService", "DismissMetadataTask", gameId ?? ""),
      resolveMetadataReview: (gameId, result) => call("MetadataService", "ResolveMetadataReview", gameId, result),
      searchMetadataCandidates: (gameId, keyword) => call("MetadataService", "SearchMetadataCandidates", gameId, keyword ?? ""),
      applyMetadataPatch: (request) => call("MetadataService", "ApplyMetadataPatch", request),
      retranslateDescription: (gameId) => call("MetadataService", "RetranslateDescription", gameId),
      lookupBangumiRating: (gameId) => call("MetadataService", "LookupBangumiRating", gameId),
      openBangumi: (gameId) => call("MetadataService", "OpenBangumi", gameId),
      rescanLocalMetadata: (gameId) => call("MetadataService", "RescanLocalMetadata", gameId),
      fetchDiscoverFeed: (req) => call("MetadataService", "FetchDiscoverFeed", req),
      addDiscoverItemToWishlist: (item) => call("MetadataService", "AddDiscoverItemToWishlist", item),
      getBookmarksAndExtensions: () => call("MetadataService", "GetBookmarksAndExtensions"),
      saveCustomBookmarks: (bookmarks) => call("MetadataService", "SaveCustomBookmarks", bookmarks),
      resolveBookmarkURL: (rawUrl) => call("MetadataService", "ResolveBookmarkURL", rawUrl),
      importDeclarativeExtension: (jsonContent) => call("MetadataService", "ImportDeclarativeExtension", jsonContent),
      toggleExtension: (id, enabled) => call("MetadataService", "ToggleExtension", id, enabled),
      deleteExtension: (id) => call("MetadataService", "DeleteExtension", id),
      searchExtensions: (keyword) => call("MetadataService", "SearchExtensions", keyword),
      getLLMTranslatorSettings: () => call("MetadataService", "GetLLMTranslatorSettings"),
      saveLLMTranslatorSettings: (req) => call("MetadataService", "SaveLLMTranslatorSettings", req)
    },
    cover: {
      findCoverCandidates: (gameId, forceRefresh = false) => call("CoverService", "FindCoverCandidates", gameId, forceRefresh),
      cancelCoverSearch: () => call("CoverService", "CancelCoverSearch"),
      testCoverGateway: (rawUrl, token = "") => call("CoverService", "TestCoverGateway", rawUrl, token),
      applyCover: (gameId, path) => call("CoverService", "ApplyCover", gameId, path),
      archiveRemoteCovers: () => call("CoverService", "ArchiveRemoteCovers"),
      getCacheStats: () => call("CoverService", "GetCacheStats"),
      setCacheLimit: (limitBytes) => call("CoverService", "SetCacheLimit", limitBytes),
      cleanCache: (limitBytes) => call("CoverService", "CleanCache", limitBytes),
      pickCacheFolder: () => call("CoverService", "PickCacheFolder"),
      migrateCache: (targetRoot) => call("CoverService", "MigrateCache", targetRoot)
    },
    backup: {
      softDeleteGames: (ids, reason) => call("BackupService", "SoftDeleteGames", ids, reason ?? ""),
      restoreGames: (ids) => call("BackupService", "RestoreGames", ids ?? []),
      listRecentlyRemoved: () => call("BackupService", "ListRecentlyRemoved"),
      purgeExpiredTrash: () => call("BackupService", "PurgeExpiredTrash"),
      exportPortableLibrary: () => call("BackupService", "ExportPortableLibrary"),
      importPortableLibrary: () => call("BackupService", "ImportPortableLibrary"),
      detectLegacyV3Library: () => call("BackupService", "DetectLegacyV3Library"),
      importLegacyV3Library: (filePath) => call("BackupService", "ImportLegacyV3Library", filePath ?? ""),
      listSaveBackups: (gameId) => call("BackupService", "ListSaveBackups", gameId),
      createSaveBackup: (gameId) => call("BackupService", "CreateSaveBackup", gameId),
      pickSavePath: (gameId, folder) => call("BackupService", "PickSavePath", gameId, folder),
      findSavePathCandidates: (gameId) => call("BackupService", "FindSavePathCandidates", gameId),
      discoverSavePathCandidates: (gameId) => call("BackupService", "DiscoverSavePathCandidates", gameId),
      restoreSaveBackup: (gameId, backupId) => call("BackupService", "RestoreSaveBackup", gameId, backupId),
      archiveGame: (req) => call("BackupService", "ArchiveGame", req),
      unarchiveAndRebindGame: (gameId, executablePath, installPath, restoreBackupId) =>
        call("BackupService", "UnarchiveAndRebindGame", gameId, executablePath, installPath, restoreBackupId),
      pinSaveBackup: (gameId, backupId, pinned, note) =>
        call("BackupService", "PinSaveBackup", gameId, backupId, pinned, note),
      deleteSaveBackup: (gameId, backupId) => call("BackupService", "DeleteSaveBackup", gameId, backupId),
      getCloudSyncSettings: () => call("BackupService", "GetCloudSyncSettings"),
      saveCloudSyncSettings: (req) => call("BackupService", "SaveCloudSyncSettings", req),
      testCloudSyncConnection: (req) => call("BackupService", "TestCloudSyncConnection", req),
      syncGameSaves: (gameId, direction) => call("BackupService", "SyncGameSaves", gameId, direction),
      purgeOrphanAssets: () => call("BackupService", "PurgeOrphanAssets")
    },
    integration: {
      getEnhancementTools: () => call("IntegrationService", "GetEnhancementTools"),
      installEnhancementTool: (toolId, localArchivePath) => call("IntegrationService", "InstallEnhancementTool", toolId, localArchivePath ?? ""),
      selectExistingEnhancementTool: (toolId, executablePath) => call("IntegrationService", "SelectExistingEnhancementTool", toolId, executablePath),
      validateEnhancementTool: (toolId, executablePath) => call("IntegrationService", "ValidateEnhancementTool", toolId, executablePath),
      pickEnhancementToolArchive: (toolId) => call("IntegrationService", "PickEnhancementToolArchive", toolId),
      getMagpiePresets: () => call("IntegrationService", "GetMagpiePresets"),
      mountIso: (imagePath, purpose) => call("IntegrationService", "MountIso", imagePath, purpose ?? "unknown"),
      releaseIso: (leaseId) => call("IntegrationService", "ReleaseIso", leaseId),
      getTranslatorToolSettings: () => call("IntegrationService", "GetTranslatorToolSettings"),
      saveTranslatorToolSettings: (settings) => call("IntegrationService", "SaveTranslatorToolSettings", settings),
      launchLunaForGame: (gameId) => call("IntegrationService", "LaunchLunaForGame", gameId),
      exportLunaDictionary: (gameId) => call("IntegrationService", "ExportLunaDictionary", gameId)
    },
    window: {
      toggleFullscreen: () => call("WindowService", "ToggleFullscreen"),
      isFullscreen: () => call("WindowService", "IsFullscreen"),
      getMachinePreferences: () => call("WindowService", "GetMachinePreferences"),
      setMachinePreferences: (patch) => call("WindowService", "SetMachinePreferences", patch),
      getProviderSettings: () => call("WindowService", "GetProviderSettings"),
      setProviderSettings: (settings) => call("WindowService", "PatchProviderSettings", settings),
      openPath: (path) => call("WindowService", "OpenPath", path),
      openExternalUrl: async (url) => {
        const trimmed = String(url ?? "").trim();
        if (!/^https?:\/\//i.test(trimmed)) {
          throw new ApiError("仅支持打开 http/https 外部链接", { code: "INVALID_URL" });
        }
        const win = typeof window !== "undefined"
          ? (window as unknown as { runtime?: { BrowserOpenURL?: (target: string) => void }; open?: typeof window.open })
          : undefined;
        if (typeof win?.runtime?.BrowserOpenURL === "function") {
          win.runtime.BrowserOpenURL(trimmed);
          return;
        }
        if (typeof win?.open === "function") {
          win.open(trimmed, "_blank", "noopener,noreferrer");
        }
      },
      resetUnreadableProviderCredentials: (confirmed) => call("WindowService", "ResetUnreadableProviderCredentials", confirmed),
      exportSupportSummary: () => call("WindowService", "ExportSupportSummary"),
      reportFirstPaint: () => call("WindowService", "ReportFirstPaint"),
      getAppVersion: () => call("WindowService", "GetAppVersion"),
      checkForUpdates: (manual) => call("WindowService", "CheckForUpdates", manual),
      downloadUpdate: (info) => call("WindowService", "DownloadUpdate", info),
      cancelUpdateDownload: () => call("WindowService", "CancelUpdateDownload"),
      getPendingUpdate: () => call("WindowService", "GetPendingUpdate"),
      applyUpdateAndRestart: (stagedExePath) => call("WindowService", "ApplyUpdateAndRestart", stagedExePath)
    }
  };
}

let injectedApi: LauncherAPI | null = null;

export function setLauncherApi(api: LauncherAPI): void {
  injectedApi = api;
}

export function resetLauncherApi(): void {
  injectedApi = null;
}

export function isWailsRuntimeAvailable(
  win: unknown = typeof window !== "undefined" ? window : undefined
): boolean {
  const candidate = win as { go?: RawGoRoot } | undefined;
  return Boolean(candidate?.go && typeof candidate.go === "object");
}

/**
 * Returns the active `LauncherAPI`: explicit injected client, auto-detected Wails
 * `window.go` bindings, or standalone browser preview fallback.
 */
export function getLauncherApi(): LauncherAPI {
  if (injectedApi) return injectedApi;
  if (typeof window !== "undefined") {
    const win = window as unknown as { go?: RawGoRoot };
    if (win.go && typeof win.go === "object") {
      injectedApi = createWailsLauncherApi(win.go);
      return injectedApi;
    }
  }
  injectedApi = createPreviewLauncherApi();
  return injectedApi;
}
