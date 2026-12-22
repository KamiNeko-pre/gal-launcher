import type {
  AddManualSessionRequest,
  ApplyMetadataPatchRequest,
  AppReleaseInfo,
  ArchiveGameRequest,
  ArchiveGameResult,
  ArchiveRemoteCoversResult,
  Bookshelf,
  CacheCleanupResult,
  CacheStats,
  CloudSyncResult,
  CloudSyncSettings,
  CloudSyncTestResult,
  CollectionPreference,
  CoverCandidate,
  CustomBookmark,
  DiscoverFeedRequest,
  DiscoverFeedResult,
  DiscoverItem,
  EnhancementToolId,
  EnhancementToolStatus,
  ExportDictResult,
  ExtensionSummary,
  ExtensionsOverview,
  Game,
  GamePatch,
  GatewayHealthStatus,
  IntegrationSettings,
  IsoMountResult,
  IsoReleaseResult,
  LLMTranslatorSettings,
  LaunchIconMetadata,
  LaunchResult,
  LaunchScanOptions,
  LaunchScanResult,
  LegacyLibraryDetection,
  LibraryLoadResult,
  LibraryStatus,
  MachinePreferences,
  MagpiePresetOption,
  MagpieSessionStatus,
  MetadataCandidate,
  MetadataQueueSummary,
  MetadataQueueTask,
  PickedLaunchFile,
  PlayStatsSummary,
  PlayTimeAdjustmentResult,
  PortableBackupExportResult,
  PortableBackupImportResult,
  ProviderSettings,
  RecentlyRemovedEntry,
  ResolvedBookmarkURL,
  RestoreGamesResult,
  SaveBackup,
  SaveCloudSyncSettingsRequest,
  SaveLLMTranslatorSettingsRequest,
  SavePathCandidate,
  SessionObservation,
  SoftDeleteResult,
  SteamImportApplyResult,
  SteamImportSelection,
  SteamScanResult,
  TranslatorLaunchResult,
  TranslatorToolSettings,
  UnarchiveGameResult,
  UpdateApplyResult,
  UpdateDownloadResult
} from "../domain/types";

export interface LibraryServiceAPI {
  loadLibraryDocument(): Promise<LibraryLoadResult>;
  getLibraryStatus(): Promise<LibraryStatus>;
  patchGame(id: string, patch: GamePatch): Promise<Game>;
  setCollectionPreference(key: string, preference: CollectionPreference): Promise<void>;
  createBookshelf(name: string): Promise<Bookshelf>;
  renameBookshelf(id: string, name: string): Promise<Bookshelf>;
  reorderBookshelves(orderedIds: string[]): Promise<Bookshelf[]>;
  deleteBookshelf(id: string): Promise<void>;
  assignBookshelves(gameIds: string[], bookshelfIds: string[]): Promise<Game[]>;
  removeGamesFromBookshelf(gameIds: string[], bookshelfId: string): Promise<Game[]>;
}

export interface SessionServiceAPI {
  launchGame(gameId: string, integrationSettings?: IntegrationSettings): Promise<LaunchResult>;
  getActiveSessions(): Promise<SessionObservation[]>;
  retryMagpieScaling(gameId: string, sessionId: string): Promise<MagpieSessionStatus>;
  retrySessionSave(sessionId: string): Promise<{ ok: boolean }>;
  forceEndSession?(sessionId: string): Promise<void>;
  applyPlayTimeAdjustment(payload: {
    gameId: string;
    targetSeconds?: number;
    clear?: boolean;
  }): Promise<PlayTimeAdjustmentResult>;
  getPlayStats(year: number): Promise<PlayStatsSummary>;
  addManualPlaySession(req: AddManualSessionRequest): Promise<Game>;
}

export interface ImportItemFailure { index: number; path: string; reason: string }
export interface RebindPreviewRow {
  id: string; title: string; oldPath: string; newPath: string; reason: string; updatedAt: string; iso: boolean;
}
export interface RebindSelection { id: string; oldPath: string; updatedAt: string; newPath: string }
export interface ImportServiceAPI {
  previewRootRebind?(oldRoot: string, newRoot: string): Promise<RebindPreviewRow[]>;
  applyRootRebind?(oldRoot: string, newRoot: string, choices: RebindSelection[]): Promise<{games: Game[]; failures: ImportItemFailure[]}>;
  importGamesDetailed?(items: PickedLaunchFile[]): Promise<{games: Game[]; failures: ImportItemFailure[]}>;
  scanLaunchRoots(roots: string[], options?: LaunchScanOptions): Promise<LaunchScanResult>;
  scanLaunchCandidates(rootPath: string, options?: LaunchScanOptions): Promise<LaunchScanResult>;
  cancelLaunchScan(): Promise<boolean>;
  pickLaunchFile(defaultPath?: string): Promise<PickedLaunchFile | null>;
  pickIsoFile(): Promise<string | null>;
  pickFolder(): Promise<string | null>;
  pickImage(): Promise<string | null>;
  getLaunchIconMetadata(filePath: string): Promise<LaunchIconMetadata>;
  importGames(items: PickedLaunchFile[]): Promise<Game[]>;
  importDroppedPaths(paths: string[]): Promise<{ games: Game[]; scanResult?: LaunchScanResult; failures?: ImportItemFailure[] }>;
  scanLocalSteamGames(accountId?: string): Promise<SteamScanResult>;
  fetchSteamOwnedGames(steamId: string, apiKey: string): Promise<SteamScanResult>;
  importSteamGames(items: SteamImportSelection[]): Promise<SteamImportApplyResult>;
}

export interface MetadataServiceAPI {
  enqueueMetadata(gameIds: string[]): Promise<MetadataQueueSummary>;
  getMetadataQueue(): Promise<{ summary: MetadataQueueSummary; tasks: MetadataQueueTask[] }>;
  cancelMetadataQueue(): Promise<MetadataQueueSummary>;
  resumeMetadataQueue(): Promise<MetadataQueueSummary>;
  retryMetadataFailures(): Promise<string[]>;
  dismissMetadataTask?(gameId?: string): Promise<MetadataQueueSummary>;
  resolveMetadataReview(
    gameId: string,
    result:
      | { kind: "apply"; metadata: Partial<PickedLaunchFile> }
      | { kind: "unmatched"; confidence?: number }
      | { kind: "dismiss" }
  ): Promise<{ id: string; status: string; game?: Game }>;
  searchMetadataCandidates(gameId: string, keyword?: string): Promise<MetadataCandidate[]>;
  applyMetadataPatch(request: ApplyMetadataPatchRequest): Promise<Game>;
  retranslateDescription(gameId: string): Promise<Game>;
  lookupBangumiRating(gameId: string): Promise<Game>;
  openBangumi(gameId: string): Promise<{ game: Game; url: string; matched?: boolean; error?: string }>;
  rescanLocalMetadata(gameId: string): Promise<Game>;
  fetchDiscoverFeed(req: DiscoverFeedRequest): Promise<DiscoverFeedResult>;
  addDiscoverItemToWishlist(item: DiscoverItem): Promise<Game>;
  getBookmarksAndExtensions(): Promise<ExtensionsOverview>;
  saveCustomBookmarks(bookmarks: CustomBookmark[]): Promise<CustomBookmark[]>;
  resolveBookmarkURL(rawUrl: string): Promise<ResolvedBookmarkURL>;
  importDeclarativeExtension(jsonContent: string): Promise<ExtensionSummary>;
  toggleExtension(id: string, enabled: boolean): Promise<ExtensionSummary[]>;
  deleteExtension(id: string): Promise<ExtensionSummary[]>;
  searchExtensions(keyword: string): Promise<MetadataCandidate[]>;
  getLLMTranslatorSettings(): Promise<LLMTranslatorSettings>;
  saveLLMTranslatorSettings(req: SaveLLMTranslatorSettingsRequest): Promise<LLMTranslatorSettings>;
}

export interface CoverServiceAPI {
  findCoverCandidates(gameId: string, forceRefresh?: boolean): Promise<CoverCandidate[]>;
  cancelCoverSearch(): Promise<void>;
  testCoverGateway(rawUrl: string, token?: string): Promise<GatewayHealthStatus>;
  applyCover(gameId: string, path: string): Promise<Game>;
  archiveRemoteCovers(): Promise<ArchiveRemoteCoversResult>;
  getCacheStats(): Promise<CacheStats>;
  setCacheLimit(limitBytes: number): Promise<CacheStats>;
  cleanCache(limitBytes: number): Promise<CacheCleanupResult>;
  pickCacheFolder(): Promise<string | null>;
  migrateCache(targetRoot: string): Promise<CacheStats>;
}

export interface BackupServiceAPI {
  pickSavePath(gameId: string, folder: boolean): Promise<string | null>;
  findSavePathCandidates(gameId: string): Promise<string[]>;
  discoverSavePathCandidates(gameId: string): Promise<SavePathCandidate[]>;
  softDeleteGames(ids: string[], reason?: string): Promise<SoftDeleteResult>;
  restoreGames(ids?: string[]): Promise<RestoreGamesResult>;
  listRecentlyRemoved(): Promise<RecentlyRemovedEntry[]>;
  purgeExpiredTrash(): Promise<number>;
  exportPortableLibrary(): Promise<PortableBackupExportResult | null>;
  importPortableLibrary(): Promise<PortableBackupImportResult | null>;
  detectLegacyV3Library(): Promise<LegacyLibraryDetection>;
  importLegacyV3Library(filePath?: string): Promise<LibraryLoadResult | null>;
  listSaveBackups(gameId: string): Promise<SaveBackup[]>;
  createSaveBackup(gameId: string): Promise<SaveBackup>;
  restoreSaveBackup(
    gameId: string,
    backupId: string
  ): Promise<{ backup: SaveBackup; preRestoreBackup: SaveBackup }>;
  archiveGame(req: ArchiveGameRequest): Promise<ArchiveGameResult>;
  unarchiveAndRebindGame(
    gameId: string,
    executablePath: string,
    installPath: string,
    restoreBackupId: string
  ): Promise<UnarchiveGameResult>;
  pinSaveBackup(gameId: string, backupId: string, pinned: boolean, note: string): Promise<SaveBackup>;
  deleteSaveBackup(gameId: string, backupId: string): Promise<void>;
  getCloudSyncSettings(): Promise<CloudSyncSettings>;
  saveCloudSyncSettings(req: SaveCloudSyncSettingsRequest): Promise<CloudSyncSettings>;
  testCloudSyncConnection(req: SaveCloudSyncSettingsRequest): Promise<CloudSyncTestResult>;
  syncGameSaves(gameId: string, direction: "push" | "pull"): Promise<CloudSyncResult>;
  purgeOrphanAssets(): Promise<number>;
}

export interface IntegrationServiceAPI {
  getEnhancementTools(): Promise<EnhancementToolStatus[]>;
  installEnhancementTool(
    toolId: EnhancementToolId,
    localArchivePath?: string
  ): Promise<EnhancementToolStatus>;
  selectExistingEnhancementTool(
    toolId: EnhancementToolId,
    executablePath: string
  ): Promise<EnhancementToolStatus>;
  validateEnhancementTool(
    toolId: EnhancementToolId,
    executablePath: string
  ): Promise<EnhancementToolStatus | null>;
  pickEnhancementToolArchive(toolId: EnhancementToolId): Promise<string | null>;
  getMagpiePresets(): Promise<MagpiePresetOption[]>;
  mountIso(imagePath: string, purpose?: IsoMountResult["purpose"]): Promise<IsoMountResult>;
  releaseIso(leaseId: string): Promise<IsoReleaseResult>;
  getTranslatorToolSettings(): Promise<TranslatorToolSettings>;
  saveTranslatorToolSettings(settings: TranslatorToolSettings): Promise<TranslatorToolSettings>;
  launchLunaForGame(gameId: string): Promise<TranslatorLaunchResult>;
  exportLunaDictionary(gameId: string): Promise<ExportDictResult>;
}

export interface WindowServiceAPI {
  toggleFullscreen(): Promise<boolean>;
  isFullscreen(): Promise<boolean>;
  getMachinePreferences(): Promise<MachinePreferences>;
  setMachinePreferences(patch: Partial<MachinePreferences>): Promise<MachinePreferences>;
  getProviderSettings(): Promise<{ ok: boolean; configured: boolean; settings: ProviderSettings }>;
  setProviderSettings(
    settings: Partial<ProviderSettings>
  ): Promise<{ ok: boolean; settings: ProviderSettings }>;
  openPath(path: string): Promise<void>;
  openExternalUrl(url: string): Promise<void>;
  resetUnreadableProviderCredentials?(confirmed: boolean): Promise<void>;
  exportSupportSummary?(): Promise<boolean>;
  reportFirstPaint(): Promise<void>;
  getAppVersion?(): Promise<string>;
  checkForUpdates?(manual: boolean): Promise<AppReleaseInfo>;
  downloadUpdate?(info: AppReleaseInfo): Promise<UpdateDownloadResult>;
  cancelUpdateDownload?(): Promise<boolean>;
  getPendingUpdate?(): Promise<UpdateDownloadResult | null>;
  applyUpdateAndRestart?(stagedExePath: string): Promise<UpdateApplyResult>;
}

export interface LauncherAPI {
  library: LibraryServiceAPI;
  session: SessionServiceAPI;
  import: ImportServiceAPI;
  metadata: MetadataServiceAPI;
  cover: CoverServiceAPI;
  backup: BackupServiceAPI;
  integration: IntegrationServiceAPI;
  window: WindowServiceAPI;
}
