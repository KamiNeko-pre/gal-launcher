import type {
  DisplayTitlePreference,
  EnhancementToolId,
  Game,
  ISOPurpose,
  LaunchFileType,
  LibrarySnapshot,
  LocalizedTitles,
  MagpiePresetId,
  MetadataCandidate,
  MonitoringState,
  PlaySession,
  RecentlyRemovedEntry,
  ThemeId,
  TitleAlias,
  TranslationStatus
} from "./gameTypes";
import type { CollectionScope } from "./gameTypes";

export interface InstallStatusUpdate {
  gameId: string;
  executableExists: boolean;
  status?: string;
  checkedAt: string;
}

export interface SessionObservation {
  gameId: string;
  sessionId: string;
  seconds: number;
  observedAt: string;
  state: MonitoringState;
  reason?: string;
}

export interface PlaySessionEndedEvent {
  gameId: string;
  sessionId: string;
  startedAt: string;
  endedAt: string;
  durationSeconds: number;
  totalPlaySeconds?: number;
  sessions?: PlaySession[];
  game?: Game;
}

export interface PlayTimeAdjustmentResult {
  ok: boolean;
  reason?: string;
  message?: string;
  game?: Game;
  adjustmentSeconds?: number;
  cleared?: boolean;
}

export interface PickedLaunchFile {
  title: string;
  originalTitle?: string;
  titleAliases?: Array<string | TitleAlias>;
  localizedTitles?: LocalizedTitles;
  description?: string;
  descriptionOriginal?: string;
  descriptionZh?: string;
  translationStatus?: TranslationStatus;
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
  alternateLaunchPaths?: string[];
  installPath: string;
  workingDirectory: string;
  isoPath?: string;
  isoInternalPath?: string;
  isoVolumeIndex?: number;
  isoVolumeLabel?: string;
  isoVolumeFileSystem?: string;
  isoPurpose?: ISOPurpose;
  launchIconDataUrl?: string;
  launchFileType?: LaunchFileType;
  launchTargetPath?: string;
  launchTargetArguments?: string;
  launchTargetWorkingDirectory?: string;
  dedupeByFolder?: boolean;
}

export interface LaunchCandidate extends PickedLaunchFile {
  relativePath: string;
  recommended: boolean;
  needsReview: boolean;
  selectionReason?: string;
}

export interface LaunchScanOptions {
  maxDepth?: number;
  maxFiles?: number;
  maxGameFolders?: number;
  maxDurationMs?: number;
}

export interface LaunchScanIssue {
  path: string;
  code: string;
  reason: string;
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

export interface LaunchScanResult {
  lastScanOnly?: boolean; // Retry counters describe the last pass; rows include retained results.
  rootPaths?: string[];
  rootPath: string;
  gameFolderCount?: number;
  scannedFiles: number;
  skippedLinks: number;
  skippedDirectories: number;
  limitReached: boolean;
  timeLimitReached?: boolean;
  cancelled?: boolean;
  needsReviewCount?: number;
  candidates: LaunchCandidate[];
  items: LaunchScanItem[];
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

export interface LaunchIconMetadata {
  fileName: string;
  exists: boolean;
  fileSize: number | null;
  modifiedAt: number | null;
  shortcutError: string | null;
  iconDataUrl: string;
  iconSource: string;
  iconFallback: boolean;
  fileType: LaunchFileType;
  targetPath: string | null;
  targetArguments: string | null;
  targetWorkingDirectory: string | null;
}

export interface LaunchResult {
  launched: boolean;
  reason?: string;
  isoDrivePath?: string;
  recovery?: "select-locale-tool" | "launch-without-locale" | "select-launch-file" | string;
  suggestedWorkingDirectory?: string;
  details?: string;
  sessionId?: string;
  startedAt?: string;
  tracked?: boolean;
  integrationWarning?: string;
}

export type BulkMetadataEnrichmentResult =
  | { kind: "apply"; metadata: Partial<PickedLaunchFile> }
  | { kind: "review"; candidates: MetadataCandidate[]; confidence: number }
  | { kind: "unmatched"; confidence: number };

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
  game?: Game;
}

export interface ApplyMetadataPatchRequest {
  gameId: string;
  source: string;
  sourceId?: string;
  mode: "rebind" | "translate";
  hydrate?: boolean;
  patch: Partial<PickedLaunchFile>;
}

export interface ArchiveRemoteCoverFailure {
  gameId?: string;
  gameTitle?: string;
  field?: "cover" | "background";
  url: string;
  reason: string;
}

export interface ArchiveRemoteCoversResult {
  archived: number;
  failed: number;
  updatedGames: number;
  failures?: ArchiveRemoteCoverFailure[];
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

export interface SaveBackup {
  id: string;
  createdAt: string;
  reason: "manual" | "before-restore" | "auto-exit" | "archive" | "cloud-pull";
  pinned?: boolean;
  note?: string;
  sources: Array<{ path: string; portablePath?: string; snapshot: string; isFile?: boolean }>;
  directory: string;
}

export interface ArchiveGameRequest {
  gameId: string;
  pinSave?: boolean;
  saveNote?: string;
  moveFilesToRecycleBin?: boolean;
}

export interface ArchiveGameResult {
  game: Game;
  backup?: SaveBackup | null;
  movedToRecycleBin: boolean;
  recycleWarning?: string;
}

export interface UnarchiveGameResult {
  game: Game;
  restoredBackup?: SaveBackup | null;
  preRestoreBackup?: SaveBackup | null;
}

export interface CloudSyncSettings {
  enabled: boolean;
  provider: "" | "local" | "webdav";
  localFolderPath?: string;
  webdavUrl?: string;
  webdavUsername?: string;
  hasPassword: boolean;
  autoBackupOnExit: boolean;
  maxBackupsPerGame: number;
  autoSyncAfterBackup?: boolean;
  updatedAt?: string;
}

export interface SaveCloudSyncSettingsRequest {
  enabled: boolean;
  provider: "" | "local" | "webdav";
  localFolderPath?: string;
  webdavUrl?: string;
  webdavUsername?: string;
  webdavPassword?: string;
  clearPassword?: boolean;
  autoBackupOnExit: boolean;
  maxBackupsPerGame: number;
  autoSyncAfterBackup?: boolean;
}

export interface CloudSyncTestResult {
  ok: boolean;
  provider: string;
  message: string;
  remoteFileCount?: number;
}

export interface CloudSyncResult {
  ok: boolean;
  direction: "push" | "pull" | "both";
  uploaded: number;
  downloaded: number;
  skipped: number;
  message?: string;
  backups?: SaveBackup[];
}

export interface SteamGameCandidate {
  appId: number;
  name: string;
  installDir?: string;
  executablePath?: string;
  executableOptions?: string[];
  launchUrl?: string;
  hasPlaytime?: boolean;
  playtimeMinutes: number;
  playtimeSeconds: number;
  lastPlayedAt?: string;
  iconUrl?: string;
  headerImageUrl?: string;
  tags?: string[];
  isVisualNovel?: boolean;
  source: "local" | "webapi";
  matchedGameId?: string;
  matchedGameTitle?: string;
  alreadyImported?: boolean;
}

export interface SteamScanResult {
  accounts?: { id: string; label: string }[];
  selectedAccount?: string;
  steamPath?: string;
  source: "local" | "webapi";
  games: SteamGameCandidate[];
  warnings?: string[];
}

export interface SteamImportSelection {
  appId: number;
  name: string;
  installDir?: string;
  executablePath?: string;
  launchMode?: "steam" | "exe";
  configureLaunchMode?: boolean;
  playtimeSeconds?: number;
  lastPlayedAt?: string;
  headerImageUrl?: string;
  targetGameId?: string;
}

export interface SteamImportApplyResult {
  created: Game[];
  updated: Game[];
  skipped: number;
}

export interface AddManualSessionRequest {
  gameId: string;
  date: string;
  durationMinutes: number;
  note?: string;
}

export interface PlayStatsHeatmapDayGame {
  gameId: string;
  title: string;
  seconds: number;
}

export interface PlayStatsHeatmapDay {
  date: string;
  count: number;
  level: number;
  seconds: number;
  sessions: number;
  games?: PlayStatsHeatmapDayGame[];
}

export interface PlayStatsTopItem {
  id?: string;
  name: string;
  seconds: number;
  sessionCount?: number;
  gameCount?: number;
  coverPath?: string;
}

export interface PlayStatsSummary {
  year: number;
  availableYears: number[];
  totalSeconds: number;
  totalRecordedSeconds?: number;
  totalSessions: number;
  activeDays: number;
  longestStreakDays: number;
  averageSessionSeconds?: number;
  peakHour?: number;
  heatmap: PlayStatsHeatmapDay[];
  monthlySeconds: number[];
  monthlySessions?: number[];
  hourlySeconds: number[];
  hourlySessions?: number[];
  statusCounts: Record<string, number>;
  topGames: PlayStatsTopItem[];
  topDevelopers: PlayStatsTopItem[];
  topTags: PlayStatsTopItem[];
}

export interface DiscoverFeedRequest {
  source: "vndb" | "ymgal" | "bangumi";
  mode: "recent" | "top" | "chinese";
  query?: string;
  page?: number;
}

export interface OfficialLink {
  label: string;
  url: string;
  kind?: string;
}

export interface DiscoverItem {
  source: string;
  sourceId: string;
  title: string;
  originalTitle?: string;
  developer?: string;
  releaseDate?: string;
  coverUrl?: string;
  description?: string;
  rating?: number;
  ratingCount?: number;
  tags?: string[];
  hasChinese?: boolean;
  officialUrl: string;
  officialLinks?: OfficialLink[];
  inLibraryGameId?: string;
}

export interface DiscoverFeedResult {
  source: string;
  mode: string;
  query?: string;
  page: number;
  hasMore: boolean;
  cached: boolean;
  fetchedAt: string;
  items: DiscoverItem[];
}

export interface CustomBookmark {
  id: string;
  name: string;
  urlTemplate: string;
  builtIn?: boolean;
  icon?: string;
}

export interface ResolvedBookmarkURL {
  name: string;
  urlTemplate: string;
  sourceKind: string;
  note?: string;
}

export interface ExtensionSummary {
  id: string;
  name: string;
  version: string;
  kind: string;
  domains: string[];
  enabled: boolean;
  searchUrl: string;
  parser: string;
}

export interface ExtensionsOverview {
  bookmarks: CustomBookmark[];
  extensions: ExtensionSummary[];
}

export interface LLMTranslatorSettings {
  enabled: boolean;
  endpoint: string;
  model: string;
  hasApiKey: boolean;
  targetLanguage?: string;
}

export interface SaveLLMTranslatorSettingsRequest {
  enabled: boolean;
  endpoint: string;
  model: string;
  apiKey?: string;
  clearApiKey?: boolean;
  targetLanguage?: string;
}

export interface TranslatorToolSettings {
  lunaPath?: string;
  textractorPath?: string;
  autoLaunchLuna?: boolean;
  autoAttachTextractor?: boolean;
}

export interface TranslatorLaunchResult {
  launched: boolean;
  executablePath?: string;
  userConfigDir?: string;
  message?: string;
}

export interface ExportDictResult {
  ok?: boolean;
  filePath: string;
  entryCount: number;
  message?: string;
}

export interface IntegrationSettings {
  magpieEnabled?: boolean;
  magpiePath?: string;
  localeEmulatorPath?: string;
}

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

export interface MagpieSessionStatus {
  gameId: string;
  sessionId: string;
  code: string;
  message: string;
}

export interface EnhancementToolProgress {
  phase: string;
  toolId: EnhancementToolId;
  version: string;
  percent: number | null;
  receivedBytes?: number;
  totalBytes?: number;
  reused?: boolean;
  sourceLabel?: string;
  error?: string;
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
  skipReasons?: Array<{ path: string; reason: string; details?: string }>;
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
  purpose: ISOPurpose;
  shouldRecordPlayTime: boolean;
}

export interface IsoReleaseResult {
  released: boolean;
  retryScheduled?: boolean;
  blocked?: boolean;
  reason?: string;
  error?: string;
}

export type MetadataCapability = "basic" | "rating" | "image" | "translation";

export interface ProviderDefinition {
  id: string;
  label: string;
  capabilities: MetadataCapability[];
  builtIn: boolean;
}

export interface ProviderSettings {
  disabled: string[];
  priority: Record<string, number>;
  capabilityOff: Record<string, MetadataCapability[]>;
  steamGridDBApiKey?: string;
  igdbClientId?: string;
  igdbClientSecret?: string;
  braveSearchApiKey?: string;
  googleCseApiKey?: string;
  googleCseCx?: string;
  coverGatewayUrl?: string;
  coverGatewayToken?: string;
}

export interface GatewayHealthStatus {
  ok: boolean;
  url: string;
  version?: string;
  latencyMs: number;
  capabilities?: Record<string, boolean>;
  cachedEntries?: number;
  cachedAssets?: number;
  message?: string;
}

export type NsfwMode = "off" | "blur-r18" | "blur-all" | "hide-r18";

export interface PrivacySettings {
  nsfwMode: NsfwMode;
  hoverReveal: boolean;
}

export interface SavePathCandidate {
  path: string;
  portablePath?: string;
  reason: string;
  engine?: string;
  fileCount: number;
  latestModifiedAt?: string;
  confidence: "high" | "medium" | "low";
}

export interface UpdateSettings {
  autoCheck?: boolean;
  ignoredVersion?: string;
  customMirrorBase?: string;
}

export interface AppReleaseInfo {
  currentVersion: string;
  latestVersion: string;
  tagName: string;
  name: string;
  publishedAt?: string;
  notes?: string;
  releaseUrl: string;
  assetName: string;
  downloadUrl: string;
  sha256?: string;
  size?: number;
  updateAvailable: boolean;
  checkedSource?: string;
  checkedAt: string;
  canAutoReplace: boolean;
  executableDir?: string;
}

export type UpdateProgressStage =
  | "checking"
  | "downloading"
  | "verifying"
  | "extracting"
  | "ready"
  | "error"
  | "cancelled";

export interface UpdateProgressEvent {
  stage: UpdateProgressStage;
  sourceLabel?: string;
  attempt?: number;
  totalSources?: number;
  downloadedBytes?: number;
  totalBytes?: number;
  percent?: number;
  message?: string;
}

export interface UpdateDownloadResult {
  version: string;
  tagName: string;
  archivePath: string;
  stagedExePath: string;
  downloadDir: string;
  sha256: string;
  stagedExeSha256?: string;
  sourceLabel: string;
  canAutoReplace: boolean;
  manualOnlyReason?: string;
}

export interface UpdateApplyResult {
  applied: boolean;
  restarting: boolean;
  manualRequired?: boolean;
  downloadDir?: string;
  message: string;
}

export interface MachinePreferences {
  themeId?: ThemeId;
  displayLanguage?: DisplayTitlePreference;
  startFullscreen?: boolean;
  collectionScope?: CollectionScope;
  collectionBookshelfId?: string;
  privacy?: PrivacySettings;
  integrationSettings?: IntegrationSettings;
  update?: UpdateSettings;
}

export interface SoftDeleteResult {
  removed: RecentlyRemovedEntry[];
  skipped: Array<{ id: string; reason: string }>;
  missing: Array<{ id: string; reason: string }>;
  recentlyRemoved: RecentlyRemovedEntry[];
}

export interface RestoreGamesResult {
  restored: Game[];
  expired: Array<{ id: string; reason: string }>;
  conflicts: Array<{ id: string; reason: string }>;
  unavailable: Array<{ id: string; reason: string }>;
  recentlyRemoved: RecentlyRemovedEntry[];
}

export interface PortableBackupExportResult {
  filePath: string;
  copied: number;
  missing: string[];
}

export interface PortableBackupImportResult {
  snapshot: LibrarySnapshot;
  restored: number;
  missing: string[];
  missingGameIds?: string[];
  preRestoreBackupPath?: string;
}

export interface LegacyLibraryDetection {
  found: boolean;
  userDataDir?: string;
  gamesFilePath?: string;
  gameCount?: number;
  bookshelfCount?: number;
  sessionCount?: number;
}

export interface DomainErrorPayload {
  code?: string;
  kind?: string;
  message: string;
  path?: string;
}
