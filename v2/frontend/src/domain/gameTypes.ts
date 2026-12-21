export type GameStatus = "想玩" | "未开始" | "进行中" | "已通关" | "搁置";

export const GAME_STATUSES: readonly GameStatus[] = ["想玩", "未开始", "进行中", "已通关", "搁置"];

export type MonitoringState = "running" | "frozen" | "untracked";
export type DisplayTitlePreference = "chinese" | "original" | "english";
export type ThemeId = "cinema" | "editorial" | "arcade" | "atelier" | "monolux" | "aurora";
export type CollectionScope = "all" | "unfiled" | "wishlist" | "shelf";
export type CollectionKey = "all" | "unfiled" | "wishlist" | `shelf:${string}`;
export type CollectionSortDirection = "asc" | "desc";
export type CollectionSort =
  | "manual"
  | "lastPlayed"
  | "title"
  | "added"
  | "playTime"
  | "releaseDate"
  | "rating";

export interface TitleAlias {
  title: string;
  language?: string;
}

export interface LocalizedTitles {
  zh?: string;
  ja?: string;
  en?: string;
}

export interface PlaySession {
  sessionId: string;
  startedAt: string;
  endedAt: string;
  durationSeconds: number;
}

export type LaunchFileType = "EXE" | "BAT" | "CMD" | "LNK" | "UNKNOWN";
export type ISOPurpose = "game" | "installer" | "data-disc" | "unknown" | "emulator";
export type MagpiePresetId = "light" | "balanced" | "quality" | "fourK";
export type HeroFitMode = "contain" | "cover";
export type EnhancementToolId = "localeEmulator" | "magpie" | "lunaTranslator";
export type TranslationStatus = "success" | "already_zh" | "failed" | "partial" | "empty";
export type BgmRatingStatus =
  | "success"
  | "no_match"
  | "network_error"
  | "rate_limited"
  | "parse_error"
  | "stale";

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

export interface GameLocaleEmulatorConfig {
  enabled: boolean;
  executablePath: string;
}

export interface Game {
  id: string;
  title: string;
  originalTitle?: string;
  titleAliases?: Array<string | TitleAlias>;
  localizedTitles?: LocalizedTitles;
  preferProviderName?: boolean;
  description?: string;
  descriptionOriginal?: string;
  descriptionZh?: string;
  translationStatus?: TranslationStatus;
  translationUpdatedAt?: string;
  descriptionSourceHash?: string;
  metadataSource?: string;
  metadataSourceId?: string;
  metadataConfidence?: number;
  metadataReviewCandidates?: MetadataCandidate[];
  metadataReviewQueuedAt?: string;
  metadataManualFields?: string[];
  developer?: string;
  releaseDate?: string;
  installPath?: string;
  executablePath?: string;
  launchArguments?: string;
  alternateLaunchPaths?: string[];
  launchIconDataUrl?: string;
  launchFileType?: LaunchFileType;
  launchTargetPath?: string;
  launchTargetArguments?: string;
  launchTargetWorkingDirectory?: string;
  isoPath?: string;
  isoInternalPath?: string;
  isoVolumeIndex?: number;
  isoVolumeLabel?: string;
  isoVolumeFileSystem?: string;
  isoPurpose?: ISOPurpose;
  runAsAdministrator?: boolean;
  savePaths?: string[];
  localeEmulator?: GameLocaleEmulatorConfig;
  magpieEnabled?: boolean;
  magpiePresetId?: MagpiePresetId;
  workingDirectory?: string;
  coverPath?: string;
  backgroundPath?: string;
  heroFit?: HeroFitMode;
  heroFocalX?: number;
  heroFocalY?: number;
  status?: GameStatus | string;
  archived?: boolean;
  archivedAt?: string;
  archivedInstallPath?: string;
  nsfw?: boolean;
  tags?: string[];
  rating?: number;
  ratingNote?: string;
  bgmScore?: number;
  bgmScoreCount?: number;
  bgmRank?: number;
  bgmId?: number;
  bgmRatingStatus?: BgmRatingStatus;
  bgmRatingCheckedAt?: string;
  bgmRatingLastAttemptAt?: string;
  bgmRatingNextRetryAt?: string;
  playCount?: number;
  totalPlaySeconds?: number;
  steamAppId?: number;
  steamPlaySeconds?: number;
  steamSyncedAt?: string;
  playTimeAdjustmentSeconds?: number;
  playTimeAdjustmentUpdatedAt?: string | null;
  currentSessionId?: string | null;
  currentSessionStartedAt?: string | null;
  currentSessionObservedSeconds?: number;
  currentSessionObservedAt?: string;
  currentSessionMonitoringState?: MonitoringState;
  lastPlayedAt?: string | null;
  createdAt?: string;
  updatedAt?: string;
  sessions?: PlaySession[];
  bookshelfIds?: string[];
}

export type PatchMode = "manual" | "metadata_rebind" | "metadata_retranslate" | "system";

/**
 * Atomic field-level patch sent to Go `PatchGame(id, patch)`.
 * Matches Go `domain.GamePatch` and replaces whole-library save blobs.
 */
export type GamePatch = Partial<
  Pick<
    Game,
    | "title"
    | "originalTitle"
    | "titleAliases"
    | "localizedTitles"
    | "preferProviderName"
    | "description"
    | "descriptionOriginal"
    | "descriptionZh"
    | "translationStatus"
    | "translationUpdatedAt"
    | "descriptionSourceHash"
    | "metadataSource"
    | "metadataSourceId"
    | "metadataConfidence"
    | "metadataReviewCandidates"
    | "metadataReviewQueuedAt"
    | "metadataManualFields"
    | "developer"
    | "releaseDate"
    | "installPath"
    | "executablePath"
    | "launchArguments"
    | "alternateLaunchPaths"
    | "launchIconDataUrl"
    | "launchFileType"
    | "launchTargetPath"
    | "launchTargetArguments"
    | "launchTargetWorkingDirectory"
    | "isoPath"
    | "isoInternalPath"
    | "isoVolumeIndex"
    | "isoVolumeLabel"
    | "isoVolumeFileSystem"
    | "isoPurpose"
    | "runAsAdministrator"
    | "savePaths"
    | "localeEmulator"
    | "magpieEnabled"
    | "magpiePresetId"
    | "workingDirectory"
    | "coverPath"
    | "backgroundPath"
    | "heroFit"
    | "heroFocalX"
    | "heroFocalY"
    | "status"
    | "nsfw"
    | "tags"
    | "rating"
    | "ratingNote"
    | "bgmScore"
    | "bgmScoreCount"
    | "bgmRank"
    | "bgmId"
    | "bgmRatingStatus"
    | "bgmRatingCheckedAt"
    | "bgmRatingLastAttemptAt"
    | "bgmRatingNextRetryAt"
    | "bookshelfIds"
    | "updatedAt"
  >
> & {
  mode?: PatchMode;
  clearNsfw?: boolean;
};

export interface Bookshelf {
  id: string;
  name: string;
  createdAt: string;
}

export interface CollectionPreference {
  sort: CollectionSort;
  direction: CollectionSortDirection;
  gameOrderIds: string[];
}

export interface RecoveredSession {
  gameId: string;
  title?: string;
  durationSeconds: number;
}

export interface RecentlyRemovedEntry {
  id: string;
  game: Game;
  removedAt: string;
  expiresAt: string;
  reason?: string;
}

export interface LibraryBlockedState {
  code?: string;
  kind: string;
  message: string;
  path?: string;
}

export interface LibrarySnapshot {
  version: number;
  revision?: number;
  games: Game[];
  bookshelves: Bookshelf[];
  recentlyRemoved?: RecentlyRemovedEntry[];
  collectionPreferences?: Record<string, CollectionPreference>;
  recoveredSessions?: RecoveredSession[];
  needsLegacyPreferenceMigration?: boolean;
}

export interface LibraryLoadResult extends LibrarySnapshot {
  state?: "ok" | "empty" | "blocked";
  code?: string;
  kind?: string;
  message?: string;
  path?: string;
}

export interface LibraryStatus {
  state: "ok" | "empty" | "blocked";
  code?: string;
  kind?: string;
  message?: string;
  path?: string;
}
