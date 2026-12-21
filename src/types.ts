import type { ProviderSettings } from "./library/provider-settings";

export type GameStatus = "想玩" | "未开始" | "进行中" | "已通关" | "搁置";

export interface PlaySession {
  sessionId: string;
  startedAt: string;
  endedAt: string;
  durationSeconds: number;
}

export interface Game {
  id: string;
  title: string;
  originalTitle: string;
  // Plan T14 / LANG-03: every name a provider knows, so search and the display
  // preference can cover languages the main title does not have.
  titleAliases?: Array<string | { title: string; language?: string }>;
  localizedTitles?: { zh?: string; ja?: string; en?: string };
  // Plan T14 / LANG-01: show the provider's name even when the user renamed the
  // game. Display-only; the stored title is never overwritten by this.
  preferProviderName?: boolean;
  description: string;
  descriptionOriginal?: string;
  descriptionZh?: string;
  translationStatus?: "success" | "already_zh" | "failed" | "partial" | "empty";
  translationUpdatedAt?: string;
  descriptionSourceHash?: string;
  metadataSource?: string;
  metadataSourceId?: string;
  metadataConfidence?: number;
  metadataReviewCandidates?: MetadataCandidate[];
  metadataReviewQueuedAt?: string;
  metadataManualFields?: string[];
  developer: string;
  releaseDate: string;
  installPath: string;
  executablePath: string;
  launchArguments?: string;
  alternateLaunchPaths?: string[];
  /** Data URL returned by the non-executing Windows icon reader. */
  launchIconDataUrl?: string;
  launchFileType?: "EXE" | "BAT" | "CMD" | "LNK";
  launchTargetPath?: string;
  launchTargetArguments?: string;
  launchTargetWorkingDirectory?: string;
  isoPath?: string;
  isoInternalPath?: string;
  isoVolumeIndex?: number;
  isoVolumeLabel?: string;
  isoVolumeFileSystem?: string;
  isoPurpose?: "game" | "installer" | "data-disc" | "unknown" | "emulator";
  runAsAdministrator?: boolean;
  savePaths?: string[];
  localeEmulator?: {
    enabled: boolean;
    executablePath: string;
  };
  magpieEnabled?: boolean;
  magpiePresetId?: MagpiePresetId;
  workingDirectory: string;
  coverPath: string;
  backgroundPath: string;
  status: GameStatus;
  tags: string[];
  rating: number;
  bgmScore?: number;
  bgmScoreCount?: number;
  bgmRank?: number;
  bgmId?: number;
  bgmRatingStatus?: "success" | "no_match" | "network_error" | "rate_limited" | "parse_error" | "stale";
  bgmRatingCheckedAt?: string;
  bgmRatingLastAttemptAt?: string;
  bgmRatingNextRetryAt?: string;
  playCount: number;
  totalPlaySeconds?: number;
  // Plan T13: a manual correction kept separate from the automatic total, so
  // clearing it restores the original number and sessions stay untouched.
  playTimeAdjustmentSeconds?: number;
  playTimeAdjustmentUpdatedAt?: string | null;
  currentSessionId?: string | null;
  currentSessionStartedAt?: string | null;
  currentSessionObservedSeconds?: number;
  currentSessionObservedAt?: string;
  currentSessionMonitoringState?: 'running' | 'frozen' | 'untracked';
  lastPlayedAt: string | null;
  createdAt: string;
  updatedAt: string;
  sessions?: PlaySession[];
  bookshelfIds?: string[];
}

export interface Bookshelf {
  id: string;
  name: string;
  createdAt: string;
}

export interface LibraryDocument {
  needsLegacyPreferenceMigration?: boolean;
  version: 2 | 3;
  revision?: number;
  games: Game[];
  bookshelves: Bookshelf[];
  recentlyRemoved?: RecentlyRemovedEntry[];
  collectionPreferences?: Record<string, { sort: string; direction: "asc" | "desc"; gameOrderIds: string[] }>;
  // Plan A4: sessions whose time was reconstructed from a timestamp after an
  // abnormal exit, rather than observed. Surfaced so the number is explainable.
  recoveredSessions?: RecoveredSession[];
}

export interface RecoveredSession {
  gameId: string;
  title?: string;
  durationSeconds: number;
}

export interface MetadataQueueTask {
  id: string;
  gameId: string;
  status: "pending" | "processing" | "auto-completed" | "review" | "unmatched" | "failed";
  result?: BulkMetadataEnrichmentResult;
  error?: { message: string; code?: string };
}

export interface MetadataQueueSummary {
  total: number;
  processed: number;
  autoCompleted: number;
  review: number;
  unmatched: number;
  failed: number;
  remaining: number;
  pending: number;
  processing: number;
  cancelled?: boolean;
}

export interface MetadataQueueProgress extends MetadataQueueSummary {
  task?: MetadataQueueTask;
}

export interface RecentlyRemovedEntry {
  id: string;
  game: Game;
  removedAt: string;
  expiresAt: string;
  reason?: string;
}

export interface LaunchCandidate extends PickedLaunchFile {
  relativePath: string;
  recommended: boolean;
  needsReview: boolean;
  selectionReason?: string;
}

export interface LaunchScanResult {
  rootPath: string;
  gameFolderCount?: number;
  scannedFiles: number;
  skippedLinks: number;
  skippedDirectories: number;
  limitReached: boolean;
  timeLimitReached?: boolean;
  needsReviewCount?: number;
  candidates: LaunchCandidate[];
  items: LaunchScanItem[];
}

export interface LaunchScanIssue {
  path: string;
  code: "symbolic-link" | "unreadable-directory" | "depth-limit" | "file-limit" | "folder-limit" | "time-limit";
  reason: string;
}

export interface LaunchScanOptions {
  maxDepth?: number;
  maxFiles?: number;
  maxGameFolders?: number;
  maxDurationMs?: number;
}

export interface LaunchIconMetadata {
  fileName: string;
  exists: boolean;
  fileSize: number | null;
  modifiedAt: number | null;
  shortcutError: string | null;
  iconDataUrl: string;
  iconSource: string;
  iconFallback: boolean;
  fileType: "EXE" | "BAT" | "CMD" | "LNK" | "UNKNOWN";
  targetPath: string | null;
  targetArguments: string | null;
  targetWorkingDirectory: string | null;
}

export interface LaunchScanItem {
  path: string;
  relativePath: string;
  scanRootPath?: string;
  scanOptions?: LaunchScanOptions;
  isInput?: boolean;
  status: "ready" | "needs-review" | "no-launch-file" | "incomplete" | "skipped" | "iso";
  candidatePaths: string[];
  selectedLaunchPaths?: string[];
  isoPaths: string[];
  issues: LaunchScanIssue[];
}

export interface LaunchScanProgress {
  gameFolderCount?: number;
  scannedFiles: number;
  candidateCount: number;
  needsReviewCount?: number;
  skippedDirectories: number;
  skippedLinks: number;
  limitReached: boolean;
  timeLimitReached?: boolean;
}

export interface LaunchResult {
  launched: boolean;
  reason?: "missing-executable" | "location-unavailable" | "missing-iso" | "missing-iso-entry" | "iso-mount-failed" | "iso-launch-unconfirmed" | "missing-working-directory" | "locale-launch-unavailable" | "cancelled" | "uac-cancelled";
  isoDrivePath?: string;
  recovery?: "select-locale-tool" | "launch-without-locale" | "select-launch-file";
  suggestedWorkingDirectory?: string;
  details?: string;
  sessionId?: string;
  startedAt?: string;
  tracked?: boolean;
  integrationWarning?: string;
}

export interface SaveBackup {
  id: string;
  createdAt: string;
  reason: "manual" | "before-restore";
  sources: Array<{ path: string; snapshot: string }>;
  directory: string;
}

export interface IntegrationSettings {
  magpieEnabled?: boolean;
  magpiePath?: string;
  localeEmulatorPath?: string;
}

export type EnhancementToolId = "localeEmulator" | "magpie";

export type MagpiePresetId = "light" | "balanced" | "quality" | "fourK";

export interface MagpiePresetOption {
  id: MagpiePresetId;
  label: string;
  target: string;
  description: string;
  recommendation: string;
}

export interface EnhancementToolStatus {
  id: EnhancementToolId;
  name: string;
  version: string;
  sourceUrl: string;
  license: string;
  executable: string;
  status: "not-installed" | "available";
  executablePath: string | null;
  reused: boolean;
}

export interface EnhancementToolProgress {
  phase: "checking" | "downloading" | "using-local-archive" | "verifying" | "deploying" | "available" | "failed" | "cancelled";
  toolId: EnhancementToolId;
  version: string;
  percent: number | null;
  receivedBytes?: number;
  totalBytes?: number;
  reused?: boolean;
  error?: string;
}

export interface PlaySessionEndedEvent {
  gameId: string;
  sessionId: string;
  startedAt: string;
  endedAt: string;
  durationSeconds: number;
  totalPlaySeconds?: number;
  sessions?: PlaySession[];
}

export interface PickedLaunchFile {
  titleAliases?: Array<string | { title: string; language?: string }>;
  localizedTitles?: { zh?: string; ja?: string; en?: string };
  title: string;
  originalTitle?: string;
  description?: string;
  descriptionOriginal?: string;
  descriptionZh?: string;
  translationStatus?: "success" | "already_zh" | "failed" | "partial" | "empty";
  translationUpdatedAt?: string;
  descriptionSourceHash?: string;
  metadataSource?: string;
  metadataSourceId?: string;
  metadataConfidence?: number;
  developer?: string;
  releaseDate?: string;
  coverPath?: string;
  backgroundPath?: string;
  tags?: string[];
  executablePath: string;
  installPath: string;
  workingDirectory: string;
  launchIconDataUrl?: string;
  launchFileType?: "EXE" | "BAT" | "CMD" | "LNK";
  launchTargetPath?: string;
  launchTargetArguments?: string;
  launchTargetWorkingDirectory?: string;
}

export interface CacheDirectoryStats {
  name: string;
  path: string;
  fileCount: number;
  bytes: number;
}

export interface CacheStats {
  root: string;
  directories: CacheDirectoryStats[];
  totalFiles: number;
  totalBytes: number;
  limitBytes?: number;
  protectedStorage?: { fileCount: number; bytes: number };
}

export interface CacheCleanupResult {
  limitBytes: number;
  beforeBytes: number;
  afterBytes: number;
  deleted: string[];
  skipped: string[];
  skipReasons?: Array<{ path: string; reason: "in-use" | "not-regular-file" | "delete-failed"; details?: string }>;
}

export interface IsoVolume {
  index: number;
  driveLetter: string | null;
  label: string;
  fileSystem: string;
  rootPath: string | null;
}

export interface IsoEntry {
  volumeIndex: number;
  name: string;
  relativePath: string;
  isDirectory: boolean;
  extension: string;
}

export interface IsoMountResult {
  leaseId: string;
  imagePath: string;
  mountedByUs: boolean;
  volumes: IsoVolume[];
  entries: IsoEntry[];
  listingTruncated: boolean;
  warnings: string[];
  purpose: "game" | "installer" | "data-disc" | "unknown" | "emulator";
  shouldRecordPlayTime: boolean;
}

export interface IsoReleaseResult {
  released: boolean;
  retryScheduled?: boolean;
  blocked?: boolean;
  reason?: "game-running" | "launch-unconfirmed";
  error?: string;
}

export interface CoverCandidate {
  id: string;
  providerId?: string;
  title: string;
  source: string;
  path: string;
  width: number;
  height: number;
  score: number;
  reason: string;
}

export interface MetadataCandidate {
  source: string;
  providerId?: string;
  sourceId: string;
  confidence: number;
  matchedQuery?: string;
  title: string;
  originalTitle: string;
  developer: string;
  releaseDate: string;
  descriptionPreview: string;
  coverUrl: string;
}

export type BulkMetadataEnrichmentResult =
  | { kind: "apply"; metadata: Partial<PickedLaunchFile> }
  | { kind: "review"; candidates: MetadataCandidate[]; confidence: number }
  | { kind: "unmatched"; confidence: number };

export interface LauncherApi {
  retrySessionSave: (sessionId: string) => Promise<{ ok: boolean }>;
  onSessionSaveFailed: (callback: (event: { gameId: string; sessionId: string; durationSeconds: number; error: string }) => void) => () => void;
  loadLibrary: () => Promise<Game[]>;
  saveLibrary: (games: Game[]) => Promise<Game[]>;
  loadLibraryDocument: () => Promise<LibraryDocument & { state?: "blocked"; kind?: string; message?: string; path?: string }>;
  saveCollectionPreferences: (preferences: Record<string, { sort: string; direction: "asc" | "desc"; gameOrderIds: string[] }>) => Promise<void>;
  getLibraryStatus: () => Promise<{ state: "ok" | "empty" | "blocked"; kind?: string; message?: string; path?: string }>;
  saveLibraryDocument: (document: LibraryDocument) => Promise<LibraryDocument>;
  recentlyRemoved: () => Promise<RecentlyRemovedEntry[]>;
  removeGames: (ids: string[], document?: LibraryDocument) => Promise<{
    games: Game[];
    removed: RecentlyRemovedEntry[];
    skipped: Array<{ id: string; reason: string }>;
    missing: Array<{ id: string; reason: string }>;
    recentlyRemoved: RecentlyRemovedEntry[];
  }>;
  // Plan T13 / ADJ-01..05: send a target, receive the corrected game. The
  // difference is computed in the main process from the value the user sees.
  applyPlayTimeAdjustment: (payload: { gameId: string; targetSeconds?: number; clear?: boolean }) => Promise<{
    ok: boolean;
    reason?: string;
    message?: string;
    game?: Game;
    adjustmentSeconds?: number;
    cleared?: boolean;
  }>;
  restoreGames: (ids?: string[]) => Promise<{
    games: Game[];
    restored: Game[];
    expired: Array<{ id: string; reason: string }>;
    conflicts: Array<{ id: string; reason: string }>;
    unavailable: Array<{ id: string; reason: string }>;
    recentlyRemoved: RecentlyRemovedEntry[];
  }>;
  enqueueMetadata: (games: Game[]) => Promise<MetadataQueueSummary>;
  getMetadataQueue: () => Promise<{ summary: MetadataQueueSummary; tasks: MetadataQueueTask[] }>;
  cancelMetadataQueue: () => Promise<MetadataQueueSummary>;
  retryMetadataFailures: () => Promise<string[]>;
  resolveMetadataReview: (gameId: string, result: { kind: "apply"; metadata: Partial<PickedLaunchFile> } | { kind: "unmatched"; confidence?: number }) => Promise<{ id: string; status: string }>;
  onMetadataProgress?: (callback: (progress: MetadataQueueProgress) => void) => () => void;
  scanLaunchCandidates: (rootPath: string, options?: LaunchScanOptions) => Promise<LaunchScanResult>;
  cancelLaunchScan: () => Promise<boolean>;
  onLaunchScanProgress?: (callback: (progress: LaunchScanProgress) => void) => () => void;
  exportLibrary: (document: LibraryDocument | Game[]) => Promise<{ filePath: string; copied: number; missing: string[] } | null>;
  importLibrary: () => Promise<{ document: LibraryDocument; restored: number; missing: string[]; missingGameIds?: string[] } | null>;
  pickLaunchFile: (defaultPath?: string) => Promise<PickedLaunchFile | null>;
  pickIsoFile: () => Promise<string | null>;
  getLaunchIconMetadata: (filePath: string) => Promise<LaunchIconMetadata>;
  getEnhancementTools: () => Promise<EnhancementToolStatus[]>;
  installEnhancementTool: (toolId: EnhancementToolId, options?: { localArchivePath?: string }) => Promise<EnhancementToolStatus>;
  selectExistingEnhancementTool: (toolId: EnhancementToolId, executablePath: string) => Promise<EnhancementToolStatus>;
  validateEnhancementTool: (toolId: EnhancementToolId, executablePath: string) => Promise<EnhancementToolStatus | null>;
  pickEnhancementToolArchive: (toolId: EnhancementToolId) => Promise<string | null>;
  getMagpiePresets: () => Promise<MagpiePresetOption[]>;
  onEnhancementToolProgress?: (callback: (progress: EnhancementToolProgress) => void) => () => void;
  pickImage: () => Promise<string | null>;
  pickFolder: () => Promise<string | null>;
  toggleFullscreen: () => Promise<boolean>;
  isFullscreen: () => Promise<boolean>;
  // Plan T12 / FS-01: a launcher-machine preference, not a per-game setting.
  startupFullscreen: () => Promise<{ fullscreen: boolean; reason: string }>;
  setStartupFullscreen: (enabled: boolean) => Promise<{ ok: boolean; startFullscreen: boolean }>;
  getProviderSettings: () => Promise<{ ok: boolean; configured: boolean; settings: ProviderSettings }>;
  setProviderSettings: (settings: ProviderSettings) => Promise<{ ok: boolean; settings: ProviderSettings }>;
  onFullscreenChanged?: (callback: (isFullscreen: boolean) => void) => () => void;
  saveBackups: (game: Game) => Promise<SaveBackup[]>;
  createSaveBackup: (game: Game) => Promise<SaveBackup>;
  restoreSaveBackup: (game: Game, backupId: string) => Promise<{ backup: SaveBackup; preRestoreBackup: SaveBackup }>;
  openPath: (path: string) => Promise<void>;
  rescanMetadata: (game: Game) => Promise<Partial<PickedLaunchFile>>;
  enrichOnlineMetadata: (game: Game, options?: { forceTranslation?: boolean }) => Promise<Partial<PickedLaunchFile> & { confidence?: number; source?: string; sourceId?: string }>;
  enrichBulkMetadata: (game: Game) => Promise<BulkMetadataEnrichmentResult>;
  searchMetadataCandidates: (game: Game, keyword?: string) => Promise<MetadataCandidate[]>;
  applyMetadataCandidate: (game: Game, candidate: MetadataCandidate) => Promise<Partial<PickedLaunchFile> & { confidence?: number; source?: string; sourceId?: string }>;
  findCoverCandidates: (game: Game, options?: { forceRefresh?: boolean }) => Promise<CoverCandidate[]>;
  lookupBangumiRating: (game: Game) => Promise<Partial<Game>>;
  openBangumi: (game: Game) => Promise<{ rating: Partial<Game>; url: string }>;
  readImageDataUrl: (path: string) => Promise<string>;
  launchGame: (game: Game, integrationSettings?: IntegrationSettings) => Promise<LaunchResult>;
  mountIso: (imagePath: string, purpose?: IsoMountResult["purpose"]) => Promise<IsoMountResult>;
  releaseIso: (leaseId: string) => Promise<IsoReleaseResult>;
  onIsoReleasePending: (callback: (event: { leaseId: string; error: string }) => void) => () => void;
  getCacheStats: () => Promise<CacheStats>;
  setCacheInUsePaths: (paths: string[]) => Promise<{ count: number }>;
  setCacheLimit: (limitBytes: number) => Promise<CacheStats>;
  cleanCache: (limitBytes: number) => Promise<CacheCleanupResult>;
  pickCacheFolder: () => Promise<string | null>;
  migrateCache: (targetRoot: string) => Promise<CacheStats>;
  onPlaySessionEnded: (callback: (event: PlaySessionEndedEvent) => void) => () => void;
  onPlaySessionObserved?: (callback: (event: {gameId: string; sessionId: string; seconds: number; observedAt: string; state: 'running' | 'frozen' | 'untracked'}) => void) => () => void;
  reportFirstPaint?: () => void;
}

declare global {
  interface Window {
    galLauncher: LauncherApi;
  }
}
