import type React from "react";
import { useEffect, useMemo, useRef, useState } from "react";
import {
  applyManualOrder,
  collectionKey,
  directionAfterSortChange,
  mergeLegacyPreferences,
  mergeVisibleOrder,
  readLegacyPreferences,
  LEGACY_PREFERENCE_KEYS,
  type CollectionPreference,
  type CollectionSort
} from "./library/collection-order";
import {
  DEFAULT_PROVIDERS,
  activeProvidersFor,
  canProviderServe,
  defaultProviderSettings,
  normalizeProviderSettings,
  providerSearchPlan,
  type MetadataCapability,
  type ProviderSettings
} from "./library/provider-settings";

const PROVIDER_SETTINGS_KEY = "gal-launcher-metadata-providers";
import type {
  CoverCandidate,
  Game,
  GameStatus,
  MetadataCandidate,
  PickedLaunchFile,
  PlaySessionEndedEvent,
  Bookshelf,
  LaunchCandidate,
  LaunchScanItem,
  LaunchScanOptions,
  IntegrationSettings,
  EnhancementToolId,
  EnhancementToolProgress,
  EnhancementToolStatus,
  LaunchScanProgress,
  MagpiePresetId,
  RecentlyRemovedEntry,
  RecoveredSession,
  IsoMountResult,
  MetadataQueueProgress
} from "./types";
import type { ThemeDefinition } from "./theme";
import { loadThemeSettings } from "./theme";
import { statuses, nowIso, makeGame, formatPlayTime, getTotalPlaySeconds } from "./utils";
import {
  displaySortKey,
  resolveDisplayTitle,
  searchTitleHaystack,
  type DisplayTitlePreference
} from "./library/display-language";
import { selectDisplayImage } from "./images/imageSelection";
import { resolveImageSource } from "./images/imageSource";
import type { RecoveryIssue } from "./components/RecoveryNotice";
import { validateLocalImage } from "./library/validate-local-image";

export type CollectionSortDirection = "asc" | "desc";
export type { CollectionSort, CollectionPreference, CollectionKey } from "./library/collection-order";
export type BulkEnrichmentStatus = {
  active: boolean;
  total: number;
  completed: number;
  autoCompleted: number;
  failed: number;
  review: number;
  unmatched: number;
  pending: number;
  cancelled: boolean;
};

function shouldLookupBangumiRating(game: Game, now = Date.now()) {
  const nextRetryAt = Date.parse(game.bgmRatingNextRetryAt || "");
  if (Number.isFinite(nextRetryAt) && nextRetryAt > now) return false;
  if (game.bgmRatingStatus === "success") return false;
  if (game.bgmRatingStatus === "no_match" && game.bgmRatingCheckedAt && (!Number.isFinite(nextRetryAt) || nextRetryAt > now)) return false;
  // Keep successful records created before the status field was introduced.
  if (!game.bgmRatingStatus && (game.bgmId ?? 0) > 0 && (game.bgmScoreCount ?? 0) > 0 && game.bgmRatingCheckedAt) return false;
  return true;
}

export function isCurrentSearchRequest(
  requestId: number,
  latestRequestId: number,
  requestGameId: string,
  selectedGameId: string
) {
  return requestId === latestRequestId && requestGameId === selectedGameId;
}

export function isCurrentCoverSearchRequest(requestId: number, latestRequestId: number) {
  return requestId === latestRequestId;
}

export function isPathWithinLaunchRoot(value: string, rootPath: string) {
  const normalizedPath = String(value || "").replaceAll("/", "\\").replace(/[\\]+$/, "").toLocaleLowerCase();
  const normalizedRoot = String(rootPath || "").replaceAll("/", "\\").replace(/[\\]+$/, "").toLocaleLowerCase();
  return Boolean(normalizedRoot) && (normalizedPath === normalizedRoot || normalizedPath.startsWith(`${normalizedRoot}\\`));
}

export function increasedLaunchScanOptions(options: LaunchScanOptions = {}): LaunchScanOptions {
  const increase = (value: number | undefined, fallback: number, ceiling: number) => Math.min(ceiling, Math.max(fallback, typeof value === "number" && Number.isFinite(value) ? value * 2 : fallback * 2));
  return {
    maxDepth: increase(options.maxDepth, 8, 64),
    maxFiles: increase(options.maxFiles, 6000, 50000),
    maxGameFolders: increase(options.maxGameFolders, 2000, 20000),
    maxDurationMs: increase(options.maxDurationMs, 120000, 1800000)
  };
}

export function groupLaunchCandidates(candidates: LaunchCandidate[], mergedGroups: string[][] = []) {
  const pathKey = (value: string) => String(value || "").replaceAll("/", "\\").replace(/[\\]+$/, "").toLocaleLowerCase();
  const mergedGroupByPath = new Map<string, string>();
  const validPaths = new Set(candidates.map(candidate => pathKey(candidate.executablePath)));
  for (const group of mergedGroups) {
    const paths = Array.from(new Set(group.map(pathKey).filter(key => validPaths.has(key)))).sort();
    if (paths.length < 2) continue;
    const id = `merged:${JSON.stringify(paths)}`;
    for (const key of paths) mergedGroupByPath.set(key, id);
  }
  const grouped = new Map<string, { id: string; candidates: LaunchCandidate[]; merged: boolean }>();
  for (const candidate of candidates) {
    const executableKey = pathKey(candidate.executablePath);
    const mergedId = mergedGroupByPath.get(executableKey);
    const id = mergedId || `folder:${pathKey(candidate.installPath)}`;
    const current = grouped.get(id) || { id, candidates: [], merged: Boolean(mergedId) };
    current.candidates.push(candidate);
    grouped.set(id, current);
  }
  return [...grouped.values()];
}

export function planBulkLaunchImports(
  candidates: LaunchCandidate[],
  selectedPaths: string[],
  splitGroupIds: string[] = [],
  mergedGroups: string[][] = []
) {
  const key = (value: string) => String(value || "").replaceAll("/", "\\").replace(/[\\]+$/, "").toLocaleLowerCase();
  const selected = new Set(selectedPaths.map(key));
  const split = new Set(splitGroupIds);
  return groupLaunchCandidates(candidates, mergedGroups).flatMap(group => {
    const selectedCandidates = group.candidates.filter(candidate => selected.has(key(candidate.executablePath)));
    if (!selectedCandidates.length) return [];
    if (split.has(group.id)) return selectedCandidates.map(candidate => ({
      candidate: {
        ...candidate,
        title: candidate.executablePath.replace(/\\/g, "/").split("/").pop()?.replace(/\.[^.]+$/, "") || candidate.title
      },
      alternateLaunchPaths: [] as string[]
    }));
    const defaultCandidate = selectedCandidates.find(candidate => candidate.recommended && !candidate.needsReview) || selectedCandidates[0];
    return [{
      candidate: defaultCandidate,
      alternateLaunchPaths: group.candidates
        .filter(candidate => key(candidate.executablePath) !== key(defaultCandidate.executablePath))
        .map(candidate => candidate.executablePath)
    }];
  });
}

export function buildIsoGameRecord(
  imagePath: string,
  purpose: IsoMountResult["purpose"],
  entries: IsoMountResult["entries"],
  selectedEntryKey: string,
  createBaseGame: (values: { title: string; executablePath: string; installPath: string; workingDirectory: string }) => Game,
  volumes: IsoMountResult["volumes"] = []
) {
  const executable = entries.find(item => !item.isDirectory
    && /\.(exe|bat|cmd|lnk)$/i.test(item.name)
    && `${item.volumeIndex}:${item.relativePath}` === selectedEntryKey);
  const title = imagePath.replace(/[\\/]+$/, "").split(/[\\/]/).pop()?.replace(/\.iso$/i, "") || "ISO 镜像";
  const selectedVolume = executable ? volumes.find(volume => volume.index === executable.volumeIndex) : undefined;
  const base = createBaseGame({ title, executablePath: "", installPath: imagePath, workingDirectory: "" });
  return {
    ...base,
    isoPath: imagePath,
    isoInternalPath: executable?.relativePath || "",
    isoVolumeIndex: executable?.volumeIndex,
    ...(selectedVolume?.label ? { isoVolumeLabel: selectedVolume.label } : {}),
    ...(selectedVolume?.fileSystem ? { isoVolumeFileSystem: selectedVolume.fileSystem } : {}),
    isoPurpose: purpose
  };
}

export async function scanLaunchRootsSequentially<T>(roots: string[], scanRoot: (root: string) => Promise<T>, onComplete?: (root: string, result: T) => void) {
  const results: T[] = [];
  for (const root of roots) {
    const result = await scanRoot(root);
    results.push(result);
    onComplete?.(root, result);
  }
  return results;
}

export function formatIpcError(error: unknown, fallback: string) {
  const raw = error instanceof Error ? error.message : String(error || fallback);
  const withoutIpcPrefix = raw
    .replace(/^Error invoking remote method '[^']+':\s*/i, "")
    .replace(/^Error:\s*/i, "");
  return withoutIpcPrefix
    .replace(/([a-z][\w+.-]*:\/\/)(?:[^/\s@]+@)?([^/\s?#]+)([^\s?#]*)(?:\?[^\s#]*)?(?:#[^\s]*)?/gi, "$1$2$3")
    .replace(/\b((?:api[_-]?key|token|password|passwd|authorization|cookie)=)[^&\s,;]+/gi, "$1[已隐藏]")
    .replace(/\b(Bearer\s+)[^\s,;]+/gi, "$1[已隐藏]")
    || fallback;
}

function dateValue(value: string | null | undefined) {
  const parsed = Date.parse(value || "");
  return Number.isFinite(parsed) ? parsed : null;
}

const bookshelfTitleCollator = new Intl.Collator("zh-Hans-CN-u-co-pinyin", { numeric: true, sensitivity: "base" });
const pinyinInitialAnchors = [
  ["A", "阿"], ["B", "八"], ["C", "擦"], ["D", "大"], ["E", "额"], ["F", "发"],
  ["G", "嘎"], ["H", "哈"], ["J", "家"], ["K", "卡"], ["L", "拉"], ["M", "妈"],
  ["N", "那"], ["O", "欧"], ["P", "怕"], ["Q", "七"], ["R", "然"], ["S", "撒"],
  ["T", "他"], ["W", "哇"], ["X", "西"], ["Y", "亚"], ["Z", "杂"]
] as const;

function firstTitleCharacter(value: string) {
  return [...String(value || "").trim()].find((character) => /[\p{L}\p{N}]/u.test(character)) || "";
}

function launchPathKey(value: string) {
  return String(value || "")
    .replaceAll("/", "\\")
    .replace(/[\\]+$/, "")
    .toLocaleLowerCase();
}

export function gameHasLaunchPath(game: Game, filePath: string) {
  const key = launchPathKey(filePath);
  return Boolean(key) && [game.executablePath, ...(game.alternateLaunchPaths || [])]
    .some(candidatePath => launchPathKey(candidatePath) === key);
}

export function indexGamesByLaunchPath(games: Game[]) {
  const index = new Map<string, Game>();
  for (const game of games) {
    for (const filePath of [game.executablePath, ...(game.alternateLaunchPaths || [])]) {
      const key = launchPathKey(filePath);
      if (key && !index.has(key)) index.set(key, game);
    }
  }
  return index;
}

export function findExistingGameForLaunchPlan(
  existingByPath: Map<string, Game>,
  plan: { candidate: { executablePath: string }; alternateLaunchPaths: string[] }
) {
  return [plan.candidate.executablePath, ...plan.alternateLaunchPaths]
    .map(filePath => existingByPath.get(launchPathKey(filePath)))
    .find((game): game is Game => Boolean(game));
}

export function mergeBulkLaunchPlansIntoExistingGames(
  games: Game[],
  plans: Array<{ candidate: LaunchCandidate; alternateLaunchPaths: string[] }>,
  targetShelves: string[] = []
) {
  const existingByPath = indexGamesByLaunchPath(games);
  const updates = new Map<string, Game>();
  const updatedAt = new Date().toISOString();
  const existingIds = new Set<string>();
  let existingCount = 0;
  for (const plan of plans) {
    const original = findExistingGameForLaunchPlan(existingByPath, plan);
    if (!original) continue;
    if (!existingIds.has(original.id)) {
      existingIds.add(original.id);
      existingCount += 1;
    }
    const current = updates.get(original.id) || original;
    const bookshelfIds = targetShelves.length
      ? Array.from(new Set([...(current.bookshelfIds || []), ...targetShelves]))
      : current.bookshelfIds || [];
    let executablePath = current.executablePath;
    let installPath = current.installPath;
    let workingDirectory = current.workingDirectory;
    let alternateLaunchPaths = Array.from(new Set(current.alternateLaunchPaths || []));
    const preferredPath = plan.candidate.executablePath;
    const preferredKey = launchPathKey(preferredPath);
    const preferredOwner = existingByPath.get(preferredKey);
    if (preferredPath && (!preferredOwner || preferredOwner.id === current.id) && preferredKey !== launchPathKey(executablePath)) {
      if (executablePath && !alternateLaunchPaths.some(value => launchPathKey(value) === launchPathKey(executablePath))) alternateLaunchPaths.push(executablePath);
      alternateLaunchPaths = alternateLaunchPaths.filter(value => launchPathKey(value) !== preferredKey);
      executablePath = preferredPath;
      installPath = plan.candidate.installPath || installPath;
      workingDirectory = plan.candidate.workingDirectory || workingDirectory;
    }
    for (const filePath of plan.alternateLaunchPaths || []) {
      const owner = existingByPath.get(launchPathKey(filePath));
      if (owner && owner.id !== current.id) continue;
      if (launchPathKey(filePath) !== launchPathKey(executablePath) && !alternateLaunchPaths.some(existing => launchPathKey(existing) === launchPathKey(filePath))) {
        alternateLaunchPaths.push(filePath);
      }
    }
    const changed = executablePath !== current.executablePath
      || installPath !== current.installPath
      || workingDirectory !== current.workingDirectory
      || bookshelfIds.length !== (current.bookshelfIds || []).length
      || alternateLaunchPaths.length !== (current.alternateLaunchPaths || []).length;
    updates.set(original.id, changed
      ? { ...current, executablePath, installPath, workingDirectory, bookshelfIds, alternateLaunchPaths, updatedAt }
      : current);
  }
  const mergedGames = games.map(game => updates.get(game.id) || game);
  return {
    games: mergedGames,
    existingCount,
    changed: mergedGames.some((game, index) => game !== games[index])
  };
}

export function titleInitial(value: string) {
  const first = firstTitleCharacter(value);
  if (!first) return "#";
  if (/\d/u.test(first)) return "0-9";
  if (/^[A-Za-z]$/u.test(first)) return first.toUpperCase();
  if (/^[\u3400-\u9fff]$/u.test(first)) {
    let current = "#";
    for (const [initial, anchor] of pinyinInitialAnchors) {
      if (bookshelfTitleCollator.compare(first, anchor) >= 0) current = initial;
      else break;
    }
    return current;
  }
  // Do not turn Japanese kana or other scripts into invented Latin initials.
  return "#";
}

// Plan T14 / LANG-03: sorting uses the name the list actually shows, otherwise
// the order looks unrelated to the labels next to it.
function compareTitles(left: Game, right: Game, preference: DisplayTitlePreference = "chinese") {
  return bookshelfTitleCollator.compare(
    displaySortKey(left, preference),
    displaySortKey(right, preference)
  ) || left.id.localeCompare(right.id);
}

export function compareCollectionGames(
  sort: CollectionSort,
  direction: CollectionSortDirection = sort === "title" ? "asc" : "desc",
  preference: DisplayTitlePreference = "chinese"
) {
  return (left: Game, right: Game) => {
    if (sort === "title") return (direction === "asc" ? 1 : -1) * compareTitles(left, right, preference);
    const leftValue = sort === "lastPlayed" ? dateValue(left.lastPlayedAt)
      : sort === "added" ? dateValue(left.createdAt)
        : sort === "releaseDate" ? dateValue(left.releaseDate)
          // ADJ-05: sorting by play time has to use what the user sees,
          // otherwise a corrected game sorts as if the correction did not exist.
          : sort === "playTime" ? getTotalPlaySeconds(left)
            : Number(left.rating || 0);
    const rightValue = sort === "lastPlayed" ? dateValue(right.lastPlayedAt)
      : sort === "added" ? dateValue(right.createdAt)
        : sort === "releaseDate" ? dateValue(right.releaseDate)
          : sort === "playTime" ? getTotalPlaySeconds(right)
            : Number(right.rating || 0);
    const leftMissing = leftValue === null || !Number.isFinite(leftValue);
    const rightMissing = rightValue === null || !Number.isFinite(rightValue);
    if (leftMissing !== rightMissing) return leftMissing ? 1 : -1;
    if (!leftMissing && !rightMissing && leftValue !== rightValue) {
      return (direction === "asc" ? 1 : -1) * (leftValue - rightValue);
    }
    return compareTitles(left, right);
  };
}

export function bindEnhancementPath(settings: IntegrationSettings, toolId: EnhancementToolId, executablePath: string): IntegrationSettings {
  return toolId === "magpie"
    ? { ...settings, magpiePath: executablePath }
    : { ...settings, localeEmulatorPath: executablePath };
}

export function enableMagpieForGame(game: Game, presetId: MagpiePresetId, updatedAt = nowIso()): Game {
  return { ...game, magpieEnabled: true, magpiePresetId: presetId, updatedAt };
}

export function useLibrary() {
  const [games, setGames] = useState<Game[]>([]);
  const [recentlyRemoved, setRecentlyRemoved] = useState<RecentlyRemovedEntry[]>([]);
  const [selectedId, setSelectedId] = useState("");
  const [query, setQuery] = useState("");
  // Plan T14 / LANG-01: a global display-language preference. Persisted in
  // localStorage rather than the library, because it is a machine preference
  // and must not travel with a backup.
  const [displayTitlePreference, setDisplayTitlePreferenceState] = useState<DisplayTitlePreference>(() => {
    try {
      const stored = localStorage.getItem("gal-launcher-display-language");
      return stored === "original" || stored === "english" || stored === "chinese" ? stored : "chinese";
    } catch {
      return "chinese";
    }
  });
  const setDisplayTitlePreference = (value: DisplayTitlePreference) => {
    setDisplayTitlePreferenceState(value);
    try { localStorage.setItem("gal-launcher-display-language", value); } catch { /* a locked profile keeps the session value */ }
  };
  const [statusFilter, setStatusFilter] = useState<GameStatus | "全部">("全部");

  // Provider policy lives in the main-process machine preferences beside
  // startup fullscreen, never in the exportable library document.
  const [providerSettings, setProviderSettingsState] = useState<ProviderSettings>(() => {
    try {
      return normalizeProviderSettings(JSON.parse(localStorage.getItem(PROVIDER_SETTINGS_KEY) || "null"));
    } catch {
      return normalizeProviderSettings(null);
    }
  });
  const [providerSettingsReady, setProviderSettingsReady] = useState(false);
  const [providerSettingsError, setProviderSettingsError] = useState("");
  const providerSettingsSaveRef = useRef(0);
  useEffect(() => {
    let active = true;
    void (async () => {
      try {
        const saved = await window.galLauncher.getProviderSettings();
        if (!saved.ok) throw new Error("无法读取资料源偏好");
        let next = normalizeProviderSettings(saved.settings);
        if (!saved.configured) {
          let legacy: unknown = null;
          try {
            const raw = localStorage.getItem(PROVIDER_SETTINGS_KEY);
            if (raw) legacy = JSON.parse(raw);
          } catch { /* corrupt legacy data is ignored; main-process defaults remain authoritative */ }
          if (legacy !== null) {
            next = normalizeProviderSettings(legacy);
            const migrated = await window.galLauncher.setProviderSettings(next);
            if (!migrated.ok) throw new Error("旧资料源偏好迁移未保存");
            try { localStorage.removeItem(PROVIDER_SETTINGS_KEY); } catch { /* main now owns the migrated value */ }
          }
        }
        if (active) {
          setProviderSettingsState(next);
          setProviderSettingsError("");
        }
      } catch (error) {
        if (active) {
          setProviderSettingsError("资料源设置未能读取。原设置不会被覆盖。");
          reportFailure("资料源设置未能读取", "先不要修改资料源开关。关闭并重新打开启动器后再试；已有游戏资料不受影响。", error);
        }
      } finally {
        if (active) setProviderSettingsReady(true);
      }
    })();
    return () => { active = false; };
  }, []);
  const setProviderSettings = (next: ProviderSettings) => {
    const normalized = normalizeProviderSettings(next);
    const previous = providerSettings;
    const version = ++providerSettingsSaveRef.current;
    setProviderSettingsState(normalized);
    setProviderSettingsError("");
    void window.galLauncher.setProviderSettings(normalized).then(result => {
      if (!result.ok) throw new Error("资料源偏好未保存");
    }).catch(error => {
      if (version !== providerSettingsSaveRef.current) return;
      setProviderSettingsState(previous);
      setProviderSettingsError("资料源设置未能保存，已恢复原设置。");
      reportFailure("资料源设置未能保存", "点击“重新保存设置”再试一次。", error, async () => { setProviderSettings(normalized); }, "重新保存设置");
    });
  };
  const toggleProvider = (providerId: string) => setProviderSettings({
    ...providerSettings,
    disabled: providerSettings.disabled.includes(providerId)
      ? providerSettings.disabled.filter(id => id !== providerId)
      : [...providerSettings.disabled, providerId]
  });
  const toggleProviderCapability = (providerId: string, capability: MetadataCapability) => {
    const off = providerSettings.capabilityOff[providerId] || [];
    setProviderSettings({
      ...providerSettings,
      capabilityOff: {
        ...providerSettings.capabilityOff,
        [providerId]: off.includes(capability)
          ? off.filter(item => item !== capability)
          : [...off, capability]
      }
    });
  };
  const setProviderPriority = (providerId: string, priority: number) => setProviderSettings({
    ...providerSettings,
    priority: { ...providerSettings.priority, [providerId]: priority }
  });
  const [viewMode, setViewModeState] = useState<"library" | "collection">("library");
  const [isCategoriesOpen, setIsCategoriesOpen] = useState(false);
  const [collectionBrowseIds, setCollectionBrowseIds] = useState<string[] | null>(null);
  const [bookshelves, setBookshelves] = useState<Bookshelf[]>([]);
  const [collectionScope, setCollectionScope] = useState<"all" | "unfiled" | "shelf">("all");
  const [collectionBookshelfId, setCollectionBookshelfId] = useState("");
  // Plan T02/T06: browsing preferences now live in the main-process library
  // document so they survive a backup and a re-open. The legacy localStorage
  // keys are read once for migration and then left alone.
  const [collectionPreferences, setCollectionPreferences] = useState<Record<string, CollectionPreference>>({});
  const [bulkCandidates, setBulkCandidates] = useState<LaunchCandidate[]>([]);
  const [bulkScanItems, setBulkScanItems] = useState<LaunchScanItem[]>([]);
  const [isScanningBulk, setIsScanningBulk] = useState(false);
  const [bulkScanProgress, setBulkScanProgress] = useState<LaunchScanProgress | null>(null);
  const [bulkEnrichment, setBulkEnrichment] = useState<BulkEnrichmentStatus | null>(null);
  const [isBulkMetadataReviewOpen, setIsBulkMetadataReviewOpen] = useState(false);
  const [isEditing, setIsEditing] = useState(false);
  const [isInfoOpen, setIsInfoOpen] = useState(false);
  const [isThemeOpen, setIsThemeOpen] = useState(false);
  const [theme, setTheme] = useState<ThemeDefinition>(() => loadThemeSettings());
  const [draft, setDraft] = useState<Game | null>(null);
  const editBaselineRef = useRef<Game | null>(null);
  const [notice, setNotice] = useState("");
  const [saveFailure, setSaveFailure] = useState<RecoveryIssue | null>(null);
  const [operationFailure, setOperationFailure] = useState<RecoveryIssue | null>(null);
  const [recoveryBusy, setRecoveryBusy] = useState(false);
  const saveAttemptRef = useRef(0);

  function reportFailure(title: string, guidance: string, error: unknown, retry?: () => Promise<void>, actionLabel?: string) {
    setOperationFailure({ title, guidance, details: error instanceof Error ? error.message : String(error), retry, actionLabel });
  }

  async function runRecovery(issue: RecoveryIssue) {
    if (recoveryBusy || !issue.retry) return;
    setRecoveryBusy(true);
    try {
      await issue.retry();
      setOperationFailure(current => current === issue ? null : current);
    } catch (error) {
      setOperationFailure(current => !current || current === issue
        ? { ...issue, details: error instanceof Error ? error.message : String(error) }
        : current);
    } finally { setRecoveryBusy(false); }
  }

  async function saveCurrentLibrary(gamesToSave: Game[] = games) {
    const attempt = ++saveAttemptRef.current;
    try {
      await window.galLauncher.saveLibraryDocument({ version: 3, games: gamesToSave, bookshelves });
      if (attempt === saveAttemptRef.current) setSaveFailure(null);
    } catch (error) {
      if (attempt === saveAttemptRef.current) setSaveFailure({
        title: "修改尚未保存到磁盘",
        guidance: "先点击“重试保存”。仍然失败时，点击“导出当前修改备份”，选择桌面保存副本。备份完成前不要关闭或重启启动器。",
        details: error instanceof Error ? error.message : String(error),
        actionLabel: "重试保存"
      });
      throw error;
    }
  }
  const [libraryBlocked, setLibraryBlocked] = useState<{ kind: string; message: string; path: string } | null>(null);
  const exportCurrentBackupRef = useRef(exportBackup);
  exportCurrentBackupRef.current = exportBackup;
  useEffect(() => {
    const showUnexpectedFailure = (error: unknown) => {
      const canBackUpCurrentEdits = hydratedRef.current && !libraryBlocked;
      reportFailure("当前操作遇到了意外问题",
        canBackUpCurrentEdits
          ? "当前操作可能没有完成。先点击“导出当前修改备份”，保存到桌面，再重新打开启动器。不要删除游戏文件。"
          : "当前界面未能正常读取资料。点击“重新载入界面”再试一次，不要删除游戏库文件。",
        error, canBackUpCurrentEdits ? async () => { await exportCurrentBackupRef.current(); } : async () => { window.location.reload(); },
        canBackUpCurrentEdits ? "导出当前修改备份" : "重新载入界面");
    };
    const onError = (event: ErrorEvent) => showUnexpectedFailure(event.error || event.message);
    const onRejection = (event: PromiseRejectionEvent) => showUnexpectedFailure(event.reason);
    window.addEventListener("error", onError);
    window.addEventListener("unhandledrejection", onRejection);
    return () => {
      window.removeEventListener("error", onError);
      window.removeEventListener("unhandledrejection", onRejection);
    };
  }, [games, bookshelves, libraryBlocked]);
  const [missingLaunchGame, setMissingLaunchGame] = useState<Game | null>(null);
  const [missingLaunchReason, setMissingLaunchReason] = useState<"missing-executable" | "location-unavailable" | "missing-iso" | "missing-iso-entry" | null>(null);
  const [coverCandidates, setCoverCandidates] = useState<CoverCandidate[]>([]);
  const [isCoverPickerOpen, setIsCoverPickerOpen] = useState(false);
  const [coverPickerGameId, setCoverPickerGameId] = useState("");
  const [isFindingCovers, setIsFindingCovers] = useState(false);
  const [coverSearchStartedAt, setCoverSearchStartedAt] = useState<number | null>(null);
  const [coverSearchError, setCoverSearchError] = useState("");
  const [metadataCandidates, setMetadataCandidates] = useState<MetadataCandidate[]>([]);
  const [candidateGameId, setCandidateGameId] = useState("");
  const [isCandidatePickerOpen, setIsCandidatePickerOpen] = useState(false);
  const [isSearchingMetadata, setIsSearchingMetadata] = useState(false);
  const [metadataSearchStartedAt, setMetadataSearchStartedAt] = useState<number | null>(null);
  const [metadataSearchError, setMetadataSearchError] = useState("");
  const [isApplyingMetadata, setIsApplyingMetadata] = useState(false);
  const [metadataKeyword, setMetadataKeyword] = useState("");
  const [clockTick, setClockTick] = useState(Date.now());
  const [searchTick, setSearchTick] = useState(Date.now());
  const [prevImage, setPrevImage] = useState<string | null>(null);
  const [fadingImage, setFadingImage] = useState<string | null>(null);
  const [tagFilters, setTagFilters] = useState<string[]>([]);
  const [ctxMenu, setCtxMenu] = useState<{ game: Game; x: number; y: number } | null>(null);
  const hydratedRef = useRef(false);
  const selectedIdRef = useRef(selectedId);
  const metadataRequestRef = useRef(0);
  const coverRequestRef = useRef(0);
  selectedIdRef.current = selectedId;
  const [integrationSettings, setIntegrationSettings] = useState<IntegrationSettings>(() => {
    try {
      const saved = JSON.parse(localStorage.getItem("gal-launcher-integrations") || "{}");
      return saved;
    } catch { return {}; }
  });
  const [enhancementTools, setEnhancementTools] = useState<EnhancementToolStatus[]>([]);
  const [enhancementToolProgress, setEnhancementToolProgress] = useState<EnhancementToolProgress | null>(null);
  const [isInstallingEnhancementTool, setIsInstallingEnhancementTool] = useState(false);
  const shelfRef = useRef<HTMLDivElement | null>(null);
  const collectionSortKey = collectionKey(collectionScope, collectionBookshelfId);
  const collectionPreference: CollectionPreference = collectionPreferences[collectionSortKey]
    || { sort: "lastPlayed", direction: "desc", gameOrderIds: [] };
  const collectionSort: CollectionSort = collectionPreference.sort;
  const collectionSortDirection: CollectionSortDirection = collectionPreference.direction;
  const setCollectionSort = (value: CollectionSort) => setCollectionPreference({
    ...collectionPreference,
    sort: value,
    // Adopt the new sort's natural direction. Keeping the previous one made
    // "标题 A–Z" render Z–A whenever the user arrived from a descending sort,
    // and there is a direction button right next to the dropdown for anyone who
    // wants the other way round.
    direction: directionAfterSortChange(collectionPreference, value),
    // Switching to manual reuses the current display order as the starting
    // point, so the first drag does not reshuffle everything.
    gameOrderIds: value === "manual"
      ? collectionGames.map(game => game.id)
      : collectionPreference.gameOrderIds
  });
  const toggleCollectionSortDirection = () => setCollectionPreference({
    ...collectionPreference,
    direction: collectionSortDirection === "asc" ? "desc" : "asc"
  });

  // Plan T07: manual reorder. Drag-and-drop and the keyboard buttons both land
  // here so the two can never disagree. Reordering only rewrites the slots the
  // visible ids occupy, so a filtered view never disturbs hidden games.
  const reorderVisibleGames = (visibleIdsAfter: string[]) => {
    if (!visibleIdsAfter.length) return;
    const visibleIdsBefore = collectionGames.map(game => game.id);
    // Start from the whole collection, not just its filtered subset. Otherwise
    // the first automatic-to-manual drag moves hidden games to the end.
    const order = collectionSort === 'manual'
      ? applyManualOrder(collectionBaseGames, collectionPreference.gameOrderIds).map(game => game.id)
      : collectionBaseGames.slice().sort(compareCollectionGames(collectionSort, collectionSortDirection, displayTitlePreference)).map(game => game.id);
    setCollectionPreference({
      ...collectionPreference,
      sort: "manual",
      gameOrderIds: mergeVisibleOrder(order, visibleIdsBefore, visibleIdsAfter)
    });
  };
  function setCollectionPreference(next: CollectionPreference) {
    setCollectionPreferences(current => ({ ...current, [collectionSortKey]: next }));
  }
  const tagFilter = tagFilters[0] || null;
  const setTagFilter = (value: string | null) => setTagFilters(value ? [value] : []);
  const toggleTagFilter = (value: string) => setTagFilters(current => current.includes(value)
    ? current.filter(tag => tag !== value)
    : [...current, value]);
  const setViewMode = (next: "library" | "collection") => {
    setIsCategoriesOpen(false);
    setCollectionBrowseIds(null);
    setViewModeState(next);
  };

  function selectCollectionScope(scope: "all" | "unfiled" | "shelf", bookshelfId = "") {
    setCollectionScope(scope);
    setCollectionBookshelfId(scope === "shelf" ? bookshelfId : "");
    setCollectionBrowseIds(null);
    setStatusFilter("全部");
    setTagFilters([]);
  }

  useEffect(() => {
    window.galLauncher.loadLibraryDocument().then(async (loaded) => {
      if (loaded.state === "blocked") {
        // Never hydrate as empty: that is how a real library looks lost.
        setLibraryBlocked({
          kind: loaded.kind || "unreadable",
          message: loaded.message || "无法读取游戏库",
          path: loaded.path || ""
        });
        setGames([]);
        setBookshelves([]);
        setRecentlyRemoved([]);
        hydratedRef.current = true;
        return;
      }
      setLibraryBlocked(null);
      setGames(loaded.games);
      setBookshelves(loaded.bookshelves);
      setRecentlyRemoved(loaded.recentlyRemoved || []);
      // Plan A4: time that had to be reconstructed rather than observed. Say so
      // instead of letting a number appear with no explanation, otherwise a
      // crash-recovered session is indistinguishable from a short one.
      const recovered: RecoveredSession[] = Array.isArray(loaded.recoveredSessions) ? loaded.recoveredSessions : [];
      if (recovered.length) {
        const totalSeconds = recovered.reduce((sum: number, item: RecoveredSession) => sum + (Number(item?.durationSeconds) || 0), 0);
        const minutes = Math.max(1, Math.round(totalSeconds / 60));
        setNotice(
          `检测到上次会话中断，保留已确认的游玩时长，未确认的时间未自动补记` +
          (recovered.length > 1 ? `（${recovered.length} 个会话）` : "") +
          `：${recovered.map((item: RecoveredSession) => item?.title || "未命名").join("、")}`
        );
      }
      if (loaded.collectionPreferences) {
        // Plan T02: the pre-v3 build kept these in localStorage. Migrate once so
        // an upgrade does not silently reset the user's per-collection sort.
        let migrated: Record<string, CollectionPreference> = loaded.collectionPreferences as Record<string, CollectionPreference>;
        try {
          const legacy = readLegacyPreferences(localStorage, loaded.bookshelves.map(shelf => shelf.id));
          if (Object.keys(legacy).length) {
            migrated = mergeLegacyPreferences(migrated, legacy, loaded.needsLegacyPreferenceMigration === true);
            await window.galLauncher.saveCollectionPreferences?.(migrated);
            setCollectionPreferences(migrated);
            for (const key of LEGACY_PREFERENCE_KEYS) localStorage.removeItem(key);
          }
        } catch { /* a locked profile cannot be migrated; the persisted order still wins */ }
        setCollectionPreferences(migrated);
      }
      try {
        const savedScope = JSON.parse(localStorage.getItem("gal-launcher-collection-scope") || "null");
        if (savedScope?.scope === "unfiled" && loaded.games.some(game => !game.bookshelfIds?.length)) setCollectionScope("unfiled");
        else if (savedScope?.scope === "shelf" && loaded.bookshelves.some(shelf => shelf.id === savedScope.bookshelfId)) {
          setCollectionScope("shelf");
          setCollectionBookshelfId(savedScope.bookshelfId);
        }
      } catch { /* invalid browsing state falls back to all games */ }
      setSelectedId(loaded.games[0]?.id ?? "");
      hydratedRef.current = true;
      void window.galLauncher.getMetadataQueue?.().then(({ summary }) => {
        if (summary.total) setBulkEnrichment({
          active: summary.processing > 0 || summary.pending > 0,
          total: summary.total,
          completed: summary.processed,
          autoCompleted: summary.autoCompleted,
          failed: summary.failed,
          review: summary.review,
          unmatched: summary.unmatched,
          pending: summary.remaining,
          cancelled: Boolean(summary.cancelled)
        });
      }).catch(error => reportFailure("资料补全进度暂时无法读取", "已导入的游戏仍在书库中。可以继续浏览，稍后重新打开启动器查看进度。", error));
    }).catch(error => {
      setLibraryBlocked({ kind: "connection-failed", message: "启动器未能读取游戏库。请重新载入；如果仍然失败，请关闭启动器后重新打开。不要删除游戏库文件。", path: "" });
      reportFailure("游戏库读取失败", "原有文件没有被本次读取操作修改。", error);
    });
  }, []);

  useEffect(() => {
    const unsubscribe = window.galLauncher.onMetadataProgress?.((progress: MetadataQueueProgress) => {
      setBulkEnrichment({
        active: progress.processing > 0 || progress.pending > 0,
        total: progress.total,
        completed: progress.processed,
        autoCompleted: progress.autoCompleted,
        failed: progress.failed,
        review: progress.review,
        unmatched: progress.unmatched,
        pending: progress.remaining,
        cancelled: Boolean(progress.cancelled)
      });
      const task = progress.task;
      if (task?.status === "failed") {
        setNotice("资料补全失败。游戏已入库，可以打开游戏详情手动编辑资料。");
      } else if (progress.remaining === 0 && task?.status === "review") {
        setNotice("有资料需要确认。可以在“添加游戏”中查看候选。");
      } else if (progress.remaining === 0 && task?.status === "unmatched") {
        setNotice("暂未找到匹配的资料。可以打开游戏详情手动编辑。");
      }
      if (!task || !task.result) return;
      const result = task.result;
      if (result.kind === "apply") {
        setGames(current => current.map(game => game.id === task.gameId ? mergeMetadata(game, result.metadata) : game));
      } else if (result.kind === "review") {
        setGames(current => current.map(game => game.id === task.gameId ? { ...game, metadataReviewCandidates: result.candidates, metadataReviewQueuedAt: nowIso() } : game));
      }
    });
    return () => unsubscribe?.();
  }, []);

  useEffect(() => {
    if (hydratedRef.current && collectionScope === "unfiled" && !games.some(game => !game.bookshelfIds?.length)) {
      setCollectionScope("all");
    }
  }, [games, collectionScope]);

  useEffect(() => {
    if (!hydratedRef.current) return;
    try { localStorage.setItem("gal-launcher-collection-scope", JSON.stringify({ scope: collectionScope, bookshelfId: collectionBookshelfId })); } catch { /* storage may be unavailable */ }
  }, [collectionScope, collectionBookshelfId]);

  useEffect(() => {
    if (candidateGameId && candidateGameId !== selectedId) {
      metadataRequestRef.current += 1;
      setIsSearchingMetadata(false);
      setMetadataSearchStartedAt(null);
      setIsCandidatePickerOpen(false);
    }
  }, [selectedId, candidateGameId, coverPickerGameId]);

  useEffect(() => {
    if (!hydratedRef.current || libraryBlocked) return;
    const timer = window.setTimeout(() => {
      void saveCurrentLibrary().catch(() => {});
    }, 300);
    return () => window.clearTimeout(timer);
  }, [games, bookshelves, libraryBlocked]);

  // Plan T02: persist the collection preferences through the main process so they
  // are part of the library document and therefore part of any backup.
  useEffect(() => {
    if (!hydratedRef.current) return;
    if (!Object.keys(collectionPreferences).length) return;
    const handle = setTimeout(() => {
      void window.galLauncher.saveCollectionPreferences?.(collectionPreferences)
        .catch(error => reportFailure("新排序尚未保存", "点击“重试保存排序”。成功前不要关闭启动器，否则下次打开可能恢复原顺序。", error, async () => { await window.galLauncher.saveCollectionPreferences(collectionPreferences); }, "重试保存排序"));
    }, 250);
    return () => clearTimeout(handle);
  }, [collectionPreferences]);

  useEffect(() => {
    const timer = window.setInterval(() => setClockTick(Date.now()), 30000);
    return () => window.clearInterval(timer);
  }, []);

  useEffect(() => {
    if (!isSearchingMetadata && !isFindingCovers) return;
    setSearchTick(Date.now());
    const timer = window.setInterval(() => setSearchTick(Date.now()), 1000);
    return () => window.clearInterval(timer);
  }, [isSearchingMetadata, isFindingCovers]);

  useEffect(() => {
    if (!notice) return;
    const timer = setTimeout(() => setNotice(""), 3500);
    return () => clearTimeout(timer);
  }, [notice]);


  useEffect(() => {
    try { localStorage.setItem("gal-launcher-theme", JSON.stringify({ id: theme.id })); }
    catch (error) { reportFailure("主题选择尚未保存", "本次仍可使用当前主题。点击“重试保存主题”，下次打开才会保留这个主题。", error,
      async () => { localStorage.setItem("gal-launcher-theme", JSON.stringify({ id: theme.id })); }, "重试保存主题"); }
  }, [theme]);

  useEffect(() => {
    try { localStorage.setItem("gal-launcher-integrations", JSON.stringify(integrationSettings)); }
    catch (error) { reportFailure("工具路径设置尚未保存", "点击“重试保存工具设置”。成功前不要关闭启动器，否则下次可能需要重新选择工具。", error,
      async () => { localStorage.setItem("gal-launcher-integrations", JSON.stringify(integrationSettings)); }, "重试保存工具设置"); }
  }, [integrationSettings]);

  useEffect(() => {
    void window.galLauncher.getEnhancementTools().then(setEnhancementTools).catch(error => {
      setEnhancementTools([]);
      reportFailure("增强工具列表未能读取", "点击“重新读取工具”。不影响普通游戏启动。", error,
        async () => { setEnhancementTools(await window.galLauncher.getEnhancementTools()); }, "重新读取工具");
    });
    const removeListener = window.galLauncher.onEnhancementToolProgress?.((progress) => {
      setEnhancementToolProgress(progress);
    });
    return () => removeListener?.();
  }, []);

  useEffect(() => {
    const removeListener = window.galLauncher.onLaunchScanProgress?.((progress) => setBulkScanProgress(progress));
    return () => removeListener?.();
  }, []);

  useEffect(() => window.galLauncher.onSessionSaveFailed?.(event => {
    setGames(current => current.map(game => game.id === event.gameId && game.currentSessionId === event.sessionId
      ? { ...game, currentSessionMonitoringState: "frozen", currentSessionObservedSeconds: event.durationSeconds }
      : game));
    setOperationFailure({
      title: "本次游玩记录尚未保存", sessionId: event.sessionId,
      guidance: "游戏已关闭，但本次时长还没写入游戏库。先不要关闭启动器，点击“重试保存本次记录”。启动器也会自动重试，不会把等待时间算进游玩时长。",
      details: event.error, actionLabel: "重试保存本次记录",
      retry: async () => { const result = await window.galLauncher.retrySessionSave(event.sessionId); if (!result.ok) throw new Error("记录仍未能保存，请保留启动器窗口后重试"); }
    });
  }), []);

  useEffect(() => {
    return window.galLauncher.onPlaySessionEnded((event: PlaySessionEndedEvent) => {
      setOperationFailure(current => current?.sessionId === event.sessionId ? null : current);
      setGames((current) =>
        current.map((game) => {
          if (game.id !== event.gameId) return game;
          if (game.currentSessionId && game.currentSessionId !== event.sessionId) return game;
          return {
            ...game,
            totalPlaySeconds: event.totalPlaySeconds ?? game.totalPlaySeconds ?? 0,
            sessions: event.sessions ?? game.sessions,
            currentSessionId: null,
            currentSessionStartedAt: null,
            currentSessionObservedSeconds: undefined,
            currentSessionObservedAt: undefined,
            currentSessionMonitoringState: undefined,
            lastPlayedAt: event.endedAt,
            updatedAt: nowIso()
          };
        })
      );
      setNotice(`本次游玩 ${formatPlayTime(event.durationSeconds)}，已计入总时长`);
    });
  }, []);

  useEffect(() => window.galLauncher.onPlaySessionObserved?.(event => {
    setGames(current => current.map(game => game.id === event.gameId && game.currentSessionId === event.sessionId
      ? { ...game, currentSessionObservedSeconds: event.seconds, currentSessionObservedAt: event.observedAt, currentSessionMonitoringState: event.state }
      : game));
    if (event.state === 'frozen') setNotice('暂时无法确认游戏进程，已暂停计时；恢复监测后会继续记录。');
  }), []);

  const imageCache = useMemo<Record<string, string>>(() => {
    const paths = Array.from(
      new Set([...games.flatMap((game) => [game.coverPath, game.backgroundPath]), ...coverCandidates.map((candidate) => candidate.path)].filter(Boolean))
    );
    // Chromium streams and caches local files without a whole-library base64 IPC barrier.
    return Object.fromEntries(paths.map(imagePath => [imagePath, resolveImageSource(imagePath)]));
  }, [games, coverCandidates]);

  const selected = selectedId ? games.find((game) => game.id === selectedId) ?? null : null;
  const selectedImage = selected
    ? selectDisplayImage(imageCache, selected.backgroundPath, selected.coverPath)
    : "";

  function retryBangumiRating(game: Game) {
    const attemptedAt = nowIso();
    setGames((current) => current.map((item) => item.id === game.id
      ? { ...item, bgmRatingStatus: "stale", bgmRatingNextRetryAt: undefined, bgmRatingLastAttemptAt: attemptedAt, updatedAt: attemptedAt }
      : item));
  }

  async function openBangumi(game: Game) {
    try {
      await window.galLauncher.openBangumi(game);
    } catch (error) {
      reportFailure("Bangumi 页面未能打开", "点击“重新打开 Bangumi”再试一次。", error, () => openBangumi(game), "重新打开 Bangumi");
    }
  }

  useEffect(() => {
    if (selectedImage && selectedImage !== prevImage && prevImage !== null) {
      setFadingImage(prevImage);
      const timer = setTimeout(() => setFadingImage(null), 500);
      return () => clearTimeout(timer);
    }
    setPrevImage(selectedImage);
  }, [selectedImage]);
  const usesCoverFallback = selected ? !selected.backgroundPath || selected.backgroundPath === selected.coverPath : false;

  useEffect(() => {
    const activeCard = document.querySelector<HTMLElement>(".shelf-card.active");
    activeCard?.scrollIntoView({ block: "nearest", inline: "center", behavior: "smooth" });
  }, [selectedId]);

  useEffect(() => {
    if (!selected || !shouldLookupBangumiRating(selected)) return;
    let cancelled = false;
    window.galLauncher.lookupBangumiRating(selected).then((rating) => {
      if (cancelled) return;
      setGames((current) =>
        current.map((game) =>
          game.id === selected.id
            ? { ...game, ...rating, updatedAt: nowIso() }
            : game
        )
      );
    }).catch(() => {
      if (cancelled) return;
      const attemptedAt = nowIso();
      const retryAt = new Date(Date.now() + 30_000).toISOString();
      setGames((current) =>
        current.map((game) =>
          game.id === selected.id
            ? {
                ...game,
                bgmRatingStatus: "network_error",
                bgmRatingLastAttemptAt: attemptedAt,
                bgmRatingNextRetryAt: retryAt,
                updatedAt: attemptedAt
              }
            : game
        )
      );
    });
    return () => {
      cancelled = true;
    };
  }, [selected]);

  const collectionBaseGames = useMemo(() => games
    .filter((game) => collectionScope !== "shelf" || game.bookshelfIds?.includes(collectionBookshelfId))
    .filter((game) => collectionScope !== "unfiled" || !(game.bookshelfIds || []).length),
  [games, collectionScope, collectionBookshelfId]);

  const collectionGames = useMemo(() => {
    const needle = query.trim().toLowerCase();
    const scoped = collectionBaseGames
      .filter((game) => statusFilter === "全部" || game.status === statusFilter)
      .filter((game) => !tagFilters.length || tagFilters.some(tag => (game.tags || []).includes(tag)))
      .filter((game) => {
        if (!needle) return true;
        // LANG-03: every alias counts, not just the two stored title fields.
        return [...searchTitleHaystack(game), game.developer || "", ...(game.tags || [])]
          .some((value) => (value || "").toLowerCase().includes(needle));
      });
    if (collectionSort === "manual") return applyManualOrder(scoped, collectionPreference.gameOrderIds);
    return scoped.slice().sort(compareCollectionGames(collectionSort, collectionSortDirection, displayTitlePreference));
  }, [collectionBaseGames, query, statusFilter, tagFilters, collectionSort, collectionSortDirection, collectionPreference.gameOrderIds, displayTitlePreference]);

  const filteredGames = useMemo(() => collectionGames
    .filter(game => !collectionBrowseIds || collectionBrowseIds.includes(game.id)),
  [collectionGames, collectionBrowseIds]);

  useEffect(() => {
    const visible = viewMode === "collection" ? collectionGames : filteredGames;
    if (!visible.length) {
      if (selectedId) setSelectedId("");
      return;
    }
    if (!visible.some((game) => game.id === selectedId)) setSelectedId(visible[0].id);
  }, [viewMode, collectionGames, filteredGames, selectedId]);

  function openCollectionGame(gameId: string) {
    if (!collectionGames.some((game) => game.id === gameId)) return;
    setCollectionBrowseIds(collectionGames.map((game) => game.id));
    setSelectedId(gameId);
    setIsCategoriesOpen(false);
    setViewModeState("library");
  }

  function clearCollectionFilters() {
    setQuery("");
    setStatusFilter("全部");
    setTagFilters([]);
  }

  function createBookshelf(name: string) {
    const trimmed = name.trim();
    if (!trimmed) throw new Error("书架名称不能为空");
    if (bookshelves.some(shelf => shelf.name.toLocaleLowerCase() === trimmed.toLocaleLowerCase())) throw new Error("已有同名书架");
    const shelf = { id: crypto.randomUUID(), name: trimmed, createdAt: nowIso() };
    setBookshelves(current => [...current, shelf]);
    return shelf;
  }

  function renameBookshelf(bookshelfId: string, name: string) {
    const trimmed = name.trim();
    if (!trimmed) throw new Error("书架名称不能为空");
    if (bookshelves.some(shelf => shelf.id !== bookshelfId && shelf.name.toLocaleLowerCase() === trimmed.toLocaleLowerCase())) {
      throw new Error("已有同名书架");
    }
    if (!bookshelves.some(shelf => shelf.id === bookshelfId)) throw new Error("找不到书架");
    setBookshelves(current => current.map(shelf => shelf.id === bookshelfId ? { ...shelf, name: trimmed } : shelf));
  }

  function moveBookshelf(bookshelfId: string, direction: -1 | 1) {
    setBookshelves(current => {
      const index = current.findIndex(shelf => shelf.id === bookshelfId);
      const nextIndex = index + direction;
      if (index < 0 || nextIndex < 0 || nextIndex >= current.length) return current;
      const next = [...current];
      [next[index], next[nextIndex]] = [next[nextIndex], next[index]];
      return next;
    });
  }

  function setGameBookshelves(gameIds: string[], bookshelfIds: string[]) {
    const allowed = new Set(bookshelves.map(shelf => shelf.id));
    const uniqueIds = Array.from(new Set(bookshelfIds.filter(id => allowed.has(id))));
    const targets = new Set(gameIds);
    setGames(current => current.map(game => targets.has(game.id) ? { ...game, bookshelfIds: uniqueIds, updatedAt: nowIso() } : game));
  }

  function reorderBookshelves(ids: string[]) {
    setBookshelves(current => {
      if (ids.length !== current.length || new Set(ids).size !== current.length) return current;
      const byId = new Map(current.map(shelf => [shelf.id, shelf]));
      if (ids.some(id => !byId.has(id))) return current;
      return ids.map(id => byId.get(id)!);
    });
  }

  function addGamesToBookshelves(gameIds: string[], bookshelfIds: string[]) {
    const allowed = new Set(bookshelves.map(shelf => shelf.id));
    const additions = Array.from(new Set(bookshelfIds.filter(id => allowed.has(id))));
    if (!additions.length) return;
    const targets = new Set(gameIds);
    setGames(current => current.map(game => targets.has(game.id)
      ? { ...game, bookshelfIds: Array.from(new Set([...(game.bookshelfIds || []), ...additions])), updatedAt: nowIso() }
      : game));
  }

  function removeGamesFromBookshelf(gameIds: string[], bookshelfId: string) {
    if (!bookshelves.some(shelf => shelf.id === bookshelfId)) return;
    const targets = new Set(gameIds);
    setGames(current => current.map(game => targets.has(game.id)
      ? { ...game, bookshelfIds: (game.bookshelfIds || []).filter(id => id !== bookshelfId), updatedAt: nowIso() }
      : game));
  }

  function addTagsToGames(gameIds: string[], tags: string[]) {
    const additions = Array.from(new Set(tags.map(tag => tag.trim()).filter(Boolean)));
    if (!additions.length) return;
    const targets = new Set(gameIds);
    const updatedAt = nowIso();
    setGames(current => current.map(game => targets.has(game.id)
      ? { ...game, tags: Array.from(new Set([...(game.tags || []), ...additions])), updatedAt }
      : game));
  }

  function deleteBookshelf(bookshelfId: string) {
    setBookshelves(current => current.filter(shelf => shelf.id !== bookshelfId));
    setGames(current => current.map(game => ({ ...game, bookshelfIds: (game.bookshelfIds || []).filter(id => id !== bookshelfId) })));
    if (collectionBookshelfId === bookshelfId) { setCollectionBookshelfId(""); setCollectionScope("all"); }
  }

  async function scanBulkImport(rootOverride?: string | string[], preservePriorResults = false, scanOptions: LaunchScanOptions = {}) {
    let selected: string | string[] | null;
    try { selected = rootOverride || await window.galLauncher.pickFolder(); }
    catch (error) {
      reportFailure("文件夹选择窗口未能打开", "点击“重新选择文件夹”再试一次。", error, async () => { await scanBulkImport(rootOverride, preservePriorResults, scanOptions); }, "重新选择文件夹");
      return;
    }
    if (!selected) return;
    const roots = Array.from(new Map((Array.isArray(selected) ? selected : [selected]).filter(Boolean)
      .map(root => [launchPathKey(root), root])).values());
    if (!roots.length) return;
    setIsScanningBulk(true);
    if (!preservePriorResults) setBulkScanItems([]);
    setBulkScanProgress({ gameFolderCount: 0, scannedFiles: 0, candidateCount: 0, needsReviewCount: 0, skippedDirectories: 0, skippedLinks: 0, limitReached: false });
    setNotice("正在检查所选目录及其子目录，请稍候…");
    const completedCandidates: LaunchCandidate[] = [];
    try {
      // The main process keeps one active scan per renderer; concurrent IPC calls abort their siblings.
      const settled = await scanLaunchRootsSequentially(roots, async root => {
        try { return await window.galLauncher.scanLaunchCandidates(root, scanOptions); }
        catch (error) {
          if ((error as Error & { code?: string })?.code === "cancelled") throw error;
          return {
            rootPath: root, scannedFiles: 0, skippedLinks: 0, skippedDirectories: 0, limitReached: true,
            candidates: [],
            items: [{ path: root, relativePath: root, scanRootPath: root, scanOptions, isInput: true, status: "incomplete" as const, candidatePaths: [], isoPaths: [], issues: [{ path: root, code: "unreadable-directory" as const, reason: error instanceof Error ? error.message : "读取失败" }] }]
          };
        }
      }, (root, result) => {
        completedCandidates.push(...result.candidates);
        setBulkScanItems(current => [...current.filter(item => !isPathWithinLaunchRoot(item.path, root)), ...(result.items || [])]);
      });
      const result = {
        rootPath: roots[0],
        gameFolderCount: settled.reduce((sum, item) => sum + (item.gameFolderCount || 0), 0),
        scannedFiles: settled.reduce((sum, item) => sum + item.scannedFiles, 0),
        skippedLinks: settled.reduce((sum, item) => sum + item.skippedLinks, 0),
        skippedDirectories: settled.reduce((sum, item) => sum + item.skippedDirectories, 0),
        limitReached: settled.some(item => item.limitReached),
        timeLimitReached: settled.some(item => item.timeLimitReached),
        candidates: settled.flatMap(item => item.candidates),
        items: settled.flatMap(item => item.items)
      };
      setBulkScanItems(current => preservePriorResults
        ? [...current.filter(item => !roots.some(root => isPathWithinLaunchRoot(item.path, root))), ...(result.items || [])]
        : result.items || []);
      const groups = new Map<string, LaunchCandidate[]>();
      for (const candidate of result.candidates) {
        const key = launchPathKey(candidate.installPath);
        groups.set(key, [...(groups.get(key) || []), candidate]);
      }
      const autoCandidates = [...groups.values()]
        .filter(group => group.length === 1 && !group[0].needsReview)
        .map(group => group[0]);
      const reviewCandidates = [...groups.values()]
        .filter(group => !(group.length === 1 && !group[0].needsReview))
        .flat();
      const targetBookshelves = collectionScope === "shelf" && bookshelves.some(shelf => shelf.id === collectionBookshelfId)
        ? [collectionBookshelfId]
        : [];
      if (autoCandidates.length) await importBulkCandidates(autoCandidates, targetBookshelves);
      setBulkCandidates(current => preservePriorResults
        ? Array.from(new Map([...current, ...reviewCandidates].map(candidate => [launchPathKey(candidate.executablePath), candidate])).values())
        : reviewCandidates);
      const suffix = result.limitReached ? "；部分目录未完成，请查看扫描结果" : "";
      const skipped = result.skippedDirectories ? `；${result.skippedDirectories} 个目录读取失败` : "";
      const reviewCount = new Set(reviewCandidates.map(candidate => launchPathKey(candidate.installPath))).size;
      const autoMessage = autoCandidates.length ? `，已自动加入 ${autoCandidates.length} 部` : "";
      const reviewMessage = reviewCount ? `，${reviewCount} 部需选择启动文件` : "";
      const isoCount = (result.items || []).reduce((sum, item) => sum + item.isoPaths.length, 0);
      setNotice(result.candidates.length
        ? `扫描完成：检查 ${result.items?.length ?? 0} 个输入项，发现 ${result.scannedFiles} 个启动文件和 ${isoCount} 个 ISO 镜像${autoMessage}${reviewMessage}${skipped}${suffix}`
        : `扫描完成：检查 ${result.items?.length ?? 0} 个输入项，发现 ${isoCount} 个 ISO 镜像；其余项目没有可用启动文件或需要查看原因${skipped}${suffix}`);
      return result;
    } catch (error) {
      if (completedCandidates.length) setBulkCandidates(current => Array.from(new Map([...current, ...completedCandidates].map(candidate => [launchPathKey(candidate.executablePath), candidate])).values()));
      if (error instanceof Error && (error as Error & { code?: string }).code === "cancelled") setNotice(`已停止扫描，保留 ${completedCandidates.length} 个已找到的启动项。可在下方选择并导入；未完成的目录可以重新扫描。`);
      else reportFailure("游戏文件夹未能扫描", "如果游戏在移动硬盘上，请先插回硬盘，再点击“重新扫描”。", error, async () => { await scanBulkImport(rootOverride, preservePriorResults, scanOptions); }, "重新扫描");
      return undefined;
    } finally {
      setIsScanningBulk(false);
    }
  }

  function cancelBulkScan() {
    if (isScanningBulk) void window.galLauncher.cancelLaunchScan();
  }

  async function importBulkCandidates(
    candidates: LaunchCandidate[],
    bookshelfIds: string[] = [],
    splitGroupIds: string[] = [],
    selectedPaths: string[] = candidates.map(candidate => candidate.executablePath),
    mergedGroups: string[][] = []
  ) {
    const uniquePaths = Array.from(new Map(candidates.map(candidate => [launchPathKey(candidate.executablePath), candidate])).values());
    const plans = planBulkLaunchImports(uniquePaths, selectedPaths, splitGroupIds, mergedGroups);
    const existingByPath = indexGamesByLaunchPath(games);
    const existingPlans = plans.flatMap(plan => {
      const game = findExistingGameForLaunchPlan(existingByPath, plan);
      return game ? [{ plan, game }] : [];
    });
    const allowedShelves = new Set(bookshelves.map(shelf => shelf.id));
    const targetShelves = Array.from(new Set(bookshelfIds.filter(id => allowedShelves.has(id))));
    const additions = plans
      .filter(plan => !findExistingGameForLaunchPlan(existingByPath, plan))
      .map(plan => {
        return {
          ...makeGame(plan.candidate),
          ...(plan.alternateLaunchPaths.length ? { alternateLaunchPaths: plan.alternateLaunchPaths } : {}),
          bookshelfIds: targetShelves
        };
      });
    const mergedExisting = mergeBulkLaunchPlansIntoExistingGames(games, existingPlans.map(item => item.plan), targetShelves);
    const nextGames = [
      ...additions,
      ...mergedExisting.games
    ];
    const importedPaths = plans.flatMap(plan => [plan.candidate.executablePath, ...plan.alternateLaunchPaths]);
    setBulkScanItems(current => current.map(item => {
      const selectedLaunchPaths = importedPaths
        .filter(filePath => item.candidatePaths.some(candidatePath => launchPathKey(candidatePath) === launchPathKey(filePath)));
      return selectedLaunchPaths.length ? { ...item, status: "ready", selectedLaunchPaths } : item;
    }));
    if (!additions.length && !targetShelves.length && !mergedExisting.changed) {
      setBulkCandidates([]);
      setNotice(`导入完成：新增 0 部，已存在 ${mergedExisting.existingCount} 部`);
      return;
    }
    setGames(nextGames);
    setBulkCandidates([]);
    setNotice(`导入完成：新增 ${additions.length} 部，已存在 ${mergedExisting.existingCount} 部${additions.length ? "；正在补全资料" : "，已加入所选书架"}`);
    try {
      // Commit the local library before starting any network work. A metadata
      // failure must never roll back a successfully imported local entry.
      await saveCurrentLibrary(nextGames);
    } catch {
      return;
    }
    if (additions.length) void enrichImportedGames(additions);
  }

  async function enrichImportedGames(importedGames: Game[]) {
    if (!importedGames.length || !window.galLauncher.enqueueMetadata) return;
    try {
    const summary = await window.galLauncher.enqueueMetadata(importedGames);
    setBulkEnrichment({
      active: summary.remaining > 0,
      total: summary.total,
      completed: summary.processed,
      autoCompleted: summary.autoCompleted,
      failed: summary.failed,
      review: summary.review,
      unmatched: summary.unmatched,
      pending: summary.remaining,
      cancelled: Boolean(summary.cancelled)
    });
    setNotice(`资料补全已加入队列：${summary.remaining} 部待处理；关闭程序后可继续`);
    } catch (error) {
      reportFailure("资料补全未能开始", "游戏已导入，不需要重复添加。点击“重新补全资料”再试一次。", error, () => enrichImportedGames(importedGames), "重新补全资料");
    }
  }

  function cancelBulkEnrichment() {
    void window.galLauncher.cancelMetadataQueue?.().then(summary => setBulkEnrichment(current => current ? {
      ...current,
      active: false,
      completed: summary.processed,
      autoCompleted: summary.autoCompleted,
      failed: summary.failed,
      review: summary.review,
      unmatched: summary.unmatched,
      pending: summary.remaining,
      cancelled: true
    } : current)).catch(error => reportFailure("资料补全未能暂停", "点击“重新暂停”。已完成的资料会保留。", error, async () => { cancelBulkEnrichment(); }, "重新暂停"));
  }

  function retryBulkEnrichmentFailures() {
    void window.galLauncher.retryMetadataFailures?.().then(ids => {
      if (ids.length) setNotice(`已重新加入 ${ids.length} 部失败资料`);
      else setNotice("没有可重试的资料失败项");
    }).catch(error => reportFailure("失败的资料任务未能重试", "点击“重新加入任务”再试一次。", error, async () => { retryBulkEnrichmentFailures(); }, "重新加入任务"));
  }

  function persistGame(next: Game) {
    setGames((current) => current.map((game) => (game.id === next.id ? { ...next, updatedAt: nowIso() } : game)));
  }

  function persistGameUpdate(gameId: string, update: (current: Game) => Game) {
    const updatedAt = nowIso();
    setGames((current) => current.map((game) => game.id === gameId
      ? { ...update(game), updatedAt }
      : game));
  }

  // Plan T13 / ADJ-01..05. The renderer only sends the target; the main process
  // computes the difference from the value the user actually sees, so a stale
  // render snapshot cannot produce a wrong offset. The automatic total,
  // playCount, lastPlayedAt and sessions are never written from here.
  async function setPlayTimeTarget(gameId: string, targetSeconds: number) {
    try {
      const result = await window.galLauncher.applyPlayTimeAdjustment?.({ gameId, targetSeconds });
      if (!result) return false;
      if (!result.ok) {
        reportFailure("游玩时长暂时不能修正", "先关闭正在运行的游戏，再填写有效的小时和分钟，点击保存。", result.message || "时长修正未被接受");
        return false;
      }
      if (result.game) {
        setGames((current) => current.map((game) => (game.id === gameId ? { ...game, ...result.game } : game)));
      }
      const signed = result.adjustmentSeconds ?? 0;
      setNotice(result.cleared
        ? "已清除手动修正，自动累计时长保持不变"
        : `时长已修正${signed >= 0 ? "增加" : "减少"} ${formatPlayTime(Math.abs(signed))}`);
      return true;
    } catch (error) {
      reportFailure("游玩时长未能修正", "先关闭正在运行的游戏，再点击“重新修正”。原有游玩记录会保留。", error, async () => { await setPlayTimeTarget(gameId, targetSeconds); }, "重新修正");
      return false;
    }
  }

  async function clearPlayTimeAdjustment(gameId: string) {
    try {
      const result = await window.galLauncher.applyPlayTimeAdjustment?.({ gameId, clear: true });
      if (!result) return false;
      if (!result.ok) {
        reportFailure("时长修正暂时不能清除", "先关闭正在运行的游戏，再点击“清除修正”。", result.message || "清除操作未被接受");
        return false;
      }
      if (result.game) {
        setGames((current) => current.map((game) => (game.id === gameId ? { ...game, ...result.game } : game)));
      }
      setNotice("已清除手动修正，自动累计时长保持不变");
      return true;
    } catch (error) {
      reportFailure("时长修正未能清除", "先关闭正在运行的游戏，再点击“重新清除”。自动记录的时长不会被删除。", error, async () => { await clearPlayTimeAdjustment(gameId); }, "重新清除");
      return false;
    }
  }

  function mergeMetadata(game: Game, metadata: Partial<PickedLaunchFile>, { resetRating = true }: { resetRating?: boolean } = {}) {
    const manual = new Set(game.metadataManualFields || []);
    const newDescription = metadata.description || "";
    const cjk = /[\u3400-\u9fff]/;
    const oldChineseDescription = game.descriptionZh || (cjk.test(game.description || "") ? game.description : "");
    const translatedDescription = metadata.descriptionZh || (metadata.translationStatus === "success" || metadata.translationStatus === "already_zh" ? newDescription : "");
    const description = translatedDescription || oldChineseDescription || newDescription || game.description;
    return {
      ...game,
      title: manual.has("title") ? game.title : (metadata.title || game.title),
      originalTitle: manual.has("originalTitle") ? game.originalTitle : (metadata.originalTitle || game.originalTitle),
      titleAliases: metadata.titleAliases || game.titleAliases,
      localizedTitles: { ...game.localizedTitles, ...metadata.localizedTitles },
      description: manual.has("description") ? game.description : description,
      descriptionOriginal: manual.has("description") ? game.descriptionOriginal : (metadata.descriptionOriginal || game.descriptionOriginal || (!cjk.test(description) ? description : "")),
      descriptionZh: manual.has("description") ? game.descriptionZh : (translatedDescription || oldChineseDescription || undefined),
      translationStatus: manual.has("description") ? game.translationStatus : (metadata.translationStatus || game.translationStatus),
      translationUpdatedAt: manual.has("description") ? game.translationUpdatedAt : (metadata.translationUpdatedAt || game.translationUpdatedAt),
      descriptionSourceHash: manual.has("description") ? game.descriptionSourceHash : ((metadata as Partial<PickedLaunchFile>).descriptionSourceHash || game.descriptionSourceHash),
      metadataSource: (metadata as Partial<PickedLaunchFile>).metadataSource || game.metadataSource,
      metadataSourceId: (metadata as Partial<PickedLaunchFile>).metadataSourceId || game.metadataSourceId,
      metadataConfidence: (metadata as Partial<PickedLaunchFile>).metadataConfidence ?? game.metadataConfidence,
      metadataReviewCandidates: undefined,
      metadataReviewQueuedAt: undefined,
      developer: manual.has("developer") ? game.developer : (metadata.developer || game.developer),
      releaseDate: manual.has("releaseDate") ? game.releaseDate : (metadata.releaseDate || game.releaseDate),
      coverPath: manual.has("coverPath") ? game.coverPath : (game.coverPath || metadata.coverPath || ""),
      backgroundPath: manual.has("backgroundPath") ? game.backgroundPath : (game.backgroundPath || metadata.backgroundPath || metadata.coverPath || game.coverPath),
      tags: manual.has("tags") ? game.tags : (metadata.tags?.length ? metadata.tags : game.tags),
      ...(resetRating ? {
      bgmScore: 0,
      bgmScoreCount: 0,
      bgmRank: 0,
      bgmId: 0,
      bgmRatingStatus: undefined,
      bgmRatingCheckedAt: undefined,
      bgmRatingLastAttemptAt: undefined,
      bgmRatingNextRetryAt: undefined
      } : {})
    };
  }

  async function openMetadataCandidates(game: Game, keyword = "") {
    const requestId = ++metadataRequestRef.current;
    setIsSearchingMetadata(true);
    setMetadataSearchStartedAt(Date.now());
    setMetadataCandidates([]);
    setCandidateGameId(game.id);
    setMetadataKeyword(keyword);
    setMetadataSearchError("");
    setIsBulkMetadataReviewOpen(false);
    setIsCandidatePickerOpen(true);
    setNotice("正在搜索资料候选");
    try {
      const candidates = await window.galLauncher.searchMetadataCandidates(game, keyword);
      if (!isCurrentSearchRequest(requestId, metadataRequestRef.current, game.id, selectedIdRef.current)) return;
      setMetadataCandidates(candidates);
      setNotice(candidates.length ? "" : "没有找到可靠的资料候选");
    } catch (error) {
      if (!isCurrentSearchRequest(requestId, metadataRequestRef.current, game.id, selectedIdRef.current)) return;
      const message = formatIpcError(error, "搜索资料失败");
      setMetadataSearchError("资料查询没有完成。可以点击重新搜索再试一次。");
      reportFailure("资料查询失败", "点击“重新搜索”再试一次。游戏和已有资料会保留。", message, () => openMetadataCandidates(game, keyword), "重新搜索");
    } finally {
      if (requestId === metadataRequestRef.current) {
        setIsSearchingMetadata(false);
        setMetadataSearchStartedAt(null);
      }
    }
  }

  async function applyMetadataCandidate(candidate: MetadataCandidate) {
    const game = games.find((item) => item.id === candidateGameId);
    if (!game || selectedIdRef.current !== candidateGameId || isApplyingMetadata) return;
    setIsApplyingMetadata(true);
    setNotice("正在应用资料");
    try {
      const metadata = await window.galLauncher.applyMetadataCandidate(game, candidate);
      if (game.metadataReviewCandidates?.length) await window.galLauncher.resolveMetadataReview?.(game.id, { kind: "apply", metadata });
      persistGameUpdate(game.id, current => mergeMetadata(current, metadata));
      const nextReview = games.find(item => item.id !== game.id && item.metadataReviewCandidates?.length);
      if (isBulkMetadataReviewOpen && nextReview) {
        setSelectedId(nextReview.id);
        setCandidateGameId(nextReview.id);
        setMetadataCandidates(nextReview.metadataReviewCandidates || []);
        setMetadataKeyword("");
        setNotice(`已应用资料：${candidate.title}；继续确认《${nextReview.title}》`);
      } else {
        setIsCandidatePickerOpen(false);
        setIsBulkMetadataReviewOpen(false);
        setNotice(`已应用资料：${candidate.title}`);
      }
    } catch (error) {
      reportFailure("资料应用失败", "点击“重新应用”再试一次；暂时不需要这份资料可以关闭候选窗口，继续使用原资料。", error, () => applyMetadataCandidate(candidate), "重新应用");
    } finally {
      setIsApplyingMetadata(false);
    }
  }

  function openBulkMetadataReview() {
    const nextReview = games.find(game => game.metadataReviewCandidates?.length);
    if (!nextReview) {
      setNotice("没有待确认的资料候选");
      return;
    }
    setSelectedId(nextReview.id);
    setCandidateGameId(nextReview.id);
    setMetadataCandidates(nextReview.metadataReviewCandidates || []);
    setMetadataKeyword("");
    setMetadataSearchError("");
    metadataRequestRef.current += 1;
    setIsSearchingMetadata(false);
    setMetadataSearchStartedAt(null);
    setIsBulkMetadataReviewOpen(true);
    setIsCandidatePickerOpen(true);
  }

  function skipBulkMetadataReview() {
    const game = games.find(item => item.id === candidateGameId);
    if (!game || !isBulkMetadataReviewOpen) return;
    const nextReview = games.find(item => item.id !== game.id && item.metadataReviewCandidates?.length);
    if (game.metadataReviewCandidates?.length) void window.galLauncher.resolveMetadataReview?.(game.id, { kind: "unmatched", confidence: 0 });
    persistGame({ ...game, metadataReviewCandidates: undefined, metadataReviewQueuedAt: undefined });
    if (nextReview) {
      setSelectedId(nextReview.id);
      setCandidateGameId(nextReview.id);
      setMetadataCandidates(nextReview.metadataReviewCandidates || []);
      setNotice(`已保留《${game.title}》的本地资料；继续确认《${nextReview.title}》`);
      return;
    }
    setIsCandidatePickerOpen(false);
    setIsBulkMetadataReviewOpen(false);
    setNotice(`已保留《${game.title}》的本地资料`);
  }

  function closeMetadataCandidates() {
    ++metadataRequestRef.current;
    setIsSearchingMetadata(false);
    setMetadataSearchStartedAt(null);
    setIsCandidatePickerOpen(false);
    setIsBulkMetadataReviewOpen(false);
  }

  async function addGameFromPath(defaultPath?: string, installPathOverride?: string) {
    try {
      const picked = await window.galLauncher.pickLaunchFile(defaultPath);
      if (!picked) return null;
      const duplicate = games.find(game => gameHasLaunchPath(game, picked.executablePath));
      if (duplicate) {
        setSelectedId(duplicate.id);
        setViewMode("library");
        setNotice(`《${duplicate.title}》的启动文件已在游戏库中`);
        return duplicate;
      }
      const next = makeGame({ ...picked, installPath: installPathOverride || picked.installPath });
      setGames((current) => [next, ...current]);
      setSelectedId(next.id);
      setViewMode("library");
      setNotice("已添加到游戏库，正在加入资料补全队列");
      const nextGames = [next, ...games];
      try {
        await saveCurrentLibrary(nextGames);
      } catch {
        return next;
      }
      void enrichImportedGames([next]);
      return next;
    } catch (error) {
      reportFailure("游戏未能添加", "点击“重新添加”，选择平时双击能打开游戏的文件。", error, async () => { await addGame(); }, "重新添加");
      return null;
    }
  }

  async function addSelectedLaunchPaths(filePaths: string[]) {
    const normalizedPaths = Array.from(new Set(filePaths.map(filePath => String(filePath || "").trim()).filter(Boolean)));
    if (!normalizedPaths.length) return [];
    try {
      const existingPaths = indexGamesByLaunchPath(games);
      const additions: Game[] = [];
      const alreadyPresent: Game[] = [];
      for (const normalized of normalizedPaths) {
        const key = launchPathKey(normalized);
        if (existingPaths.has(key)) { alreadyPresent.push(existingPaths.get(key)!); continue; }
        let icon: Awaited<ReturnType<typeof window.galLauncher.getLaunchIconMetadata>> | null = null;
        try { icon = await window.galLauncher.getLaunchIconMetadata(normalized); } catch {}
        const parts = normalized.replace(/\\/g, "/").split("/");
        const fileName = parts.at(-1) || normalized;
        const installPath = parts.slice(0, -1).join("\\") || normalized;
        const title = parts.at(-2) || fileName.replace(/\.[^.]+$/, "");
        const addition = makeGame({ title, executablePath: normalized, installPath, workingDirectory: icon?.targetWorkingDirectory || installPath,
          launchIconDataUrl: icon?.iconDataUrl, launchFileType: icon?.fileType === "UNKNOWN" ? undefined : icon?.fileType,
          launchTargetPath: icon?.targetPath || undefined, launchTargetArguments: icon?.targetArguments || undefined,
          launchTargetWorkingDirectory: icon?.targetWorkingDirectory || undefined });
        additions.push(addition);
        existingPaths.set(key, addition);
      }
      if (additions.length) {
        const nextGames = [...additions, ...games];
        setGames(nextGames);
        setSelectedId(additions[0].id);
        setViewMode("library");
        try { await saveCurrentLibrary(nextGames); }
        catch { return additions; }
        void enrichImportedGames(additions);
      }
      setNotice(additions.length
        ? `已导入 ${additions.length} 个启动文件${alreadyPresent.length ? `，${alreadyPresent.length} 个已在库中，保留原记录` : ""}，正在补全资料`
        : "这些启动文件已在游戏库中，没有重复添加");
      if (alreadyPresent.length) reportFailure("部分启动文件已在游戏库中", `新增 ${additions.length} 个，已存在 ${alreadyPresent.length} 个。已有封面和游玩记录保持不变。点击“查看已有游戏”可以打开其中一部。`, alreadyPresent.map(game => `${game.title}：${game.executablePath}`).join("\n"), async () => { setSelectedId(alreadyPresent[0].id); setIsInfoOpen(true); }, "查看已有游戏");
      return additions;
    } catch (error) {
      reportFailure("拖入的项目未能导入", "点击“重新导入”再试一次。已导入的游戏不需要再次拖入。", error, async () => { await addSelectedLaunchPaths(filePaths); }, "重新导入");
      return [];
    }
  }

  async function addSelectedLaunchPath(filePath: string) {
    return (await addSelectedLaunchPaths([filePath]))[0] || null;
  }

  function addGame() {
    return addGameFromPath();
  }

  function addUnlinkedFolder(folderPath: string) {
    const normalizedPath = launchPathKey(folderPath);
    const existing = games.find(game => launchPathKey(game.installPath) === normalizedPath && !game.executablePath);
    if (existing) {
      setNotice("这个目录的收藏记录已存在");
      return existing;
    }
    const title = folderPath.replace(/[\\/]+$/, "").split(/[\\/]/).pop() || folderPath;
    const game = makeGame({ title, executablePath: "", installPath: folderPath, workingDirectory: folderPath });
    setGames(current => [game, ...current]);
    setSelectedId(game.id);
    setViewMode("library");
    setNotice(`已保留《${title}》的收藏记录；之后可以重新关联启动文件`);
    return game;
  }

  function saveIsoRecord(imagePath: string, purpose: IsoMountResult["purpose"], entries: IsoMountResult["entries"], selectedEntryKey = "", updateExisting = false, volumes: IsoMountResult["volumes"] = []) {
    const incoming = buildIsoGameRecord(imagePath, purpose, entries, selectedEntryKey, makeGame, volumes);
    const existing = games.find(game => game.isoPath && launchPathKey(game.isoPath) === launchPathKey(imagePath));
    const game = existing
      ? updateExisting
        ? {
            ...existing,
            isoPath: incoming.isoPath,
            isoInternalPath: incoming.isoInternalPath || existing.isoInternalPath || "",
            isoVolumeIndex: incoming.isoInternalPath ? incoming.isoVolumeIndex : existing.isoVolumeIndex,
            isoVolumeLabel: incoming.isoInternalPath ? incoming.isoVolumeLabel : existing.isoVolumeLabel,
            isoVolumeFileSystem: incoming.isoInternalPath ? incoming.isoVolumeFileSystem : existing.isoVolumeFileSystem,
            isoPurpose: incoming.isoPurpose,
            installPath: imagePath,
            executablePath: "",
            workingDirectory: ""
          }
        : existing
      : incoming;
    if (existing) {
      if (updateExisting) persistGame(game);
    } else setGames(current => [game, ...current]);
    setSelectedId(game.id);
    setViewMode("library");
    return game;
  }

  function addIsoRecord(mount: IsoMountResult, purpose: IsoMountResult["purpose"], selectedEntryKey = "") {
    const game = saveIsoRecord(mount.imagePath, purpose, mount.entries, selectedEntryKey, true, mount.volumes);
    setNotice(game.isoInternalPath
      ? `已关联 ISO 镜像《${game.title}》`
      : `已保留 ISO 镜像《${game.title}》，之后可在编辑资料中指定镜像内启动文件`);
    return game;
  }

  function addUnavailableIsoRecord(imagePath: string, purpose: IsoMountResult["purpose"] = "unknown") {
    const game = saveIsoRecord(imagePath, purpose, [], "");
    setNotice(`已保留 ISO 镜像《${game.title}》的记录；挂载失败，可在编辑资料中重新关联`);
    return game;
  }

  async function launch(game: Game) {
    try {
      setNotice("正在启动游戏…");
      const result = await window.galLauncher.launchGame(game, integrationSettings);
      if (!result.launched && result.reason === "iso-launch-unconfirmed") {
        reportFailure("镜像里的游戏暂时无法确认运行状态", "游戏可能已经打开，请不要重复启动。镜像会保留挂载；先关闭游戏，再在“此电脑”中右键这个虚拟光驱，选择“弹出”。", result.details,
          result.isoDrivePath ? async () => { await window.galLauncher.openPath(result.isoDrivePath!); } : undefined, "打开虚拟光驱");
        return;
      }
      if (!result.launched && result.reason === "locale-launch-unavailable") {
        if (result.recovery === "select-locale-tool") reportFailure("转区工具找不到或不完整", "点击“重新选择 LEProc.exe”，选择完整的 Locale Emulator 文件夹里的 LEProc.exe。不能只复制一个 EXE 文件。", result.details,
          async () => {
            const tool = await selectExistingEnhancementTool("localeEmulator");
            if (!tool?.executablePath) return;
            const localeEmulator = { enabled: true, executablePath: tool.executablePath };
            persistGameUpdate(game.id, current => ({ ...current, localeEmulator }));
            await launch({ ...game, localeEmulator });
          }, "重新选择 LEProc.exe");
        else if (result.recovery === "launch-without-locale") reportFailure("这个启动文件不能用转区工具打开", "转区工具只支持 32 位 EXE。点击“本次不转区启动”可直接尝试打开游戏；以后仍保留你的转区设置。", result.details,
          () => launch({ ...game, localeEmulator: { enabled: false, executablePath: game.localeEmulator?.executablePath || "" } }), "本次不转区启动");
        else reportFailure("启动文件暂时无法转区打开", "点击“重新选择游戏 EXE”，选择游戏文件夹里的实际启动程序。", result.details,
          () => relinkMissingGame(game), "重新选择游戏 EXE");
        return;
      }
      if (!result.launched && result.reason === "missing-working-directory" && result.suggestedWorkingDirectory) {
        const directory = result.suggestedWorkingDirectory;
        reportFailure("游戏工作目录已失效", "点击下面的按钮，将工作目录改为启动文件所在文件夹并重新启动游戏。", game.workingDirectory,
          async () => {
            const current = games.find(item => item.id === game.id);
            if (!current) return;
            const repaired = { ...current, workingDirectory: directory };
            persistGameUpdate(current.id, item => ({ ...item, workingDirectory: directory }));
            await launch(repaired);
          }, "使用启动文件所在文件夹并启动");
        return;
      }
      if (!result.launched && result.reason === "iso-mount-failed") {
        reportFailure("ISO 镜像挂载失败", "镜像文件仍有记录，但 Windows 未能挂载。点击“重新挂载并启动”再试一次；如果镜像在移动硬盘上，请先插回硬盘。", result.details || "系统未能挂载镜像",
          () => launch(game), "重新挂载并启动");
        return;
      }
      if (!result.launched && (result.reason === "missing-executable" || result.reason === "location-unavailable" || result.reason === "missing-iso" || result.reason === "missing-iso-entry")) {
        setMissingLaunchGame(game);
        setMissingLaunchReason(result.reason);
        return;
      }
      if (!result.launched && result.reason === "uac-cancelled") {
        setNotice("已取消管理员授权，游戏未启动");
        return;
      }
      if (!result.launched && result.reason === "cancelled") {
        setNotice("已取消启动");
        return;
      }
      if (!result.launched) {
        setNotice("游戏未能启动");
        return;
      }
      const startedAt = result.startedAt ?? nowIso();
      setGames((current) =>
        current.map((item) =>
          item.id === game.id
            ? {
                ...item,
                executablePath: game.executablePath,
                installPath: game.installPath,
                workingDirectory: game.workingDirectory,
                playCount: item.playCount + (result.tracked === false ? 0 : 1),
                currentSessionId: result.sessionId ?? null,
                currentSessionStartedAt: result.sessionId ? startedAt : null,
                currentSessionObservedSeconds: result.sessionId ? 0 : undefined,
                currentSessionObservedAt: result.sessionId ? startedAt : undefined,
                currentSessionMonitoringState: result.sessionId ? 'running' : undefined,
                lastPlayedAt: startedAt,
                status: item.status === statuses[1] ? statuses[2] : item.status,
                updatedAt: nowIso()
              }
            : item
        )
      );
      if (result.integrationWarning) reportFailure("游戏已启动，超分未完成", "不要重复启动游戏。先在游戏内切换为窗口模式，再点击“打开 Magpie”使用工具进行缩放。", result.integrationWarning,
        async () => {
          if (integrationSettings.magpiePath) await window.galLauncher.openPath(integrationSettings.magpiePath);
          else await selectExistingEnhancementTool("magpie");
        }, integrationSettings.magpiePath ? "打开 Magpie" : "选择 Magpie.exe");
      setNotice(result.sessionId ? "游戏已启动，正在记录游玩时长" : "游戏已启动");
    } catch (error) {
      reportFailure("游戏启动未确认成功", "先查看游戏是否已经打开。如果没有，请点击“重新选择启动文件”，选择平时双击能打开游戏的文件。", error,
        () => relinkMissingGame(game), "重新选择启动文件");
    }
  }

  async function retryTranslation(game: Game) {
    setNotice("正在重新翻译简介");
    try {
      const metadata = await window.galLauncher.enrichOnlineMetadata(game, { forceTranslation: true });
      persistGameUpdate(game.id, current => mergeMetadata(current, metadata, { resetRating: false }));
      setNotice("简介翻译已更新");
    } catch (error) {
      reportFailure("简介翻译失败", "原简介会保留。请检查网络，稍后点击“重新翻译”；也可以继续使用原文。", error, () => retryTranslation(game), "重新翻译");
    }
  }

  async function rescanMetadata(game: Game) {
    try {
      const metadata = await window.galLauncher.rescanMetadata(game);
      const candidateSearchGame = mergeMetadata(game, metadata);
      persistGameUpdate(game.id, current => mergeMetadata(current, metadata));
      await openMetadataCandidates(candidateSearchGame);
    } catch (error) {
      reportFailure("资料识别失败", "游戏启动不受资料查询影响。请检查网络和设置中的资料源，稍后重试；也可以手动编辑资料。", error, () => rescanMetadata(game), "重新识别");
    }
  }

  async function exportBackup() {
    try {
      const result = await window.galLauncher.exportLibrary({ version: 3, games, bookshelves });
      if (!result) return;
      // An export that silently dropped images is the exact failure the
      // portable backup exists to prevent, so the count is surfaced.
      setNotice(result.missing.length
        ? `备份已导出，${result.copied} 张图片随包；${result.missing.length} 张找不到，已在 JSON 中记为缺失`
        : `备份已导出（含 ${result.copied} 张图片）`);
      if (result.missing.length) {
        const affected = games.find(game => result.missing.includes(game.coverPath) || result.missing.includes(game.backgroundPath));
        reportFailure("备份已导出，但部分图片没有备份", "游戏资料和记录已导出。缺失的图片无法随备份带走；点击“补齐图片”，在编辑窗口重新选择封面或背景图，保存后再导出备份。", result.missing.join("\n"), async () => { if (affected) startEdit(affected); else setIsCategoriesOpen(true); }, "补齐图片");
      }
    } catch (error) {
      reportFailure("备份导出失败", "本次未完成备份。请重新选择有足够空间、可以写入的文件夹；不要把失败的备份当作可恢复副本。", error, exportBackup, "重新导出");
    }
  }

  async function importBackup() {
    try {
      const imported = await window.galLauncher.importLibrary();
      if (!imported) return;
      const { document, missing } = imported;
      ++saveAttemptRef.current;
      setSaveFailure(null);
      setLibraryBlocked(null);
      hydratedRef.current = true;
      setCollectionPreferences(document.collectionPreferences as Record<string, CollectionPreference> || {});
      setGames(document.games);
      setBookshelves(document.bookshelves);
      setSelectedId(document.games[0]?.id ?? "");
      setCollectionScope("all");
      setCollectionBookshelfId("");
      setNotice(missing.length
        ? `备份已恢复，但有 ${missing.length} 张图片在备份中找不到`
        : "备份已恢复");
      if (missing.length) {
        const affected = document.games.find(game => imported.missingGameIds?.includes(game.id)) || document.games.find(game => !game.coverPath || !game.backgroundPath);
        reportFailure("游戏资料已恢复，部分图片没有恢复", "如果原备份旁的 .assets 文件夹还在，请把它与备份文件放在一起，再重新恢复。原图已丢失时，点击“补齐图片”重新选择封面或背景，游戏和游玩记录已经保留。", missing.join("\n"), async () => { if (affected) startEdit(affected); else setIsCategoriesOpen(true); }, "补齐图片");
      }
    } catch (error) {
      reportFailure("备份恢复失败", "请确认选择的是启动器导出的备份文件，图片文件夹与备份一起保留。如果文件损坏，请选择其他备份，不要删除当前游戏库。", error, importBackup, "重新选择备份");
    }
  }

  async function findCovers(game: Game, forceRefresh = false) {
    const requestId = ++coverRequestRef.current;
    setIsFindingCovers(true);
    setCoverSearchStartedAt(Date.now());
    setCoverCandidates([]);
    setCoverPickerGameId(game.id);
    setCoverSearchError("");
    setIsCoverPickerOpen(true);
    setNotice("正在查找横版封面候选");
    try {
      if (providerSearchPlan(providerSettings, DEFAULT_PROVIDERS, "image").blocked) {
        setCoverSearchError("图片来源都已关闭。点击“图片来源设置”开启至少一个来源，或直接选择本地图片。");
        setNotice("");
        return;
      }
      const candidates = await window.galLauncher.findCoverCandidates(game, { forceRefresh });
      if (!isCurrentCoverSearchRequest(requestId, coverRequestRef.current)) return;
      setCoverCandidates(candidates);
      setIsCoverPickerOpen(true);
      setNotice(candidates.length ? "" : "没有找到可信横版候选图");
    } catch (error) {
      if (!isCurrentCoverSearchRequest(requestId, coverRequestRef.current)) return;
      const message = formatIpcError(error, "查找横版封面失败");
      setCoverSearchError("封面查询没有完成。可以重试，或选择电脑里的图片。");
      reportFailure("封面查询失败", "点击“重新找封面”再试一次；也可以在编辑资料中选择本地图片。", message, () => findCovers(game), "重新找封面");
    } finally {
      if (requestId === coverRequestRef.current) {
        setIsFindingCovers(false);
        setCoverSearchStartedAt(null);
      }
    }
  }

  function cancelCoverSearch() {
    ++coverRequestRef.current;
    setCoverCandidates([]);
    setIsFindingCovers(false);
    setCoverSearchStartedAt(null);
    setIsCoverPickerOpen(false);
    setNotice("");
  }

  async function retryCoverSearch() {
    const game = games.find(item => item.id === coverPickerGameId);
    if (game) await findCovers(game, true);
  }

  async function chooseLocalCover() {
    const gameId = coverPickerGameId;
    const requestId = coverRequestRef.current;
    try {
      const imagePath = await window.galLauncher.pickImage();
      if (!imagePath) return;
      await validateLocalImage(imagePath);
      setGames(current => current.map(game => game.id === gameId
        ? { ...game, backgroundPath: imagePath, metadataManualFields: Array.from(new Set([...(game.metadataManualFields || []), "backgroundPath"])), updatedAt: nowIso() } : game));
      if (coverRequestRef.current === requestId) cancelCoverSearch();
    } catch (error) {
      reportFailure("本地图片未能选择", "点击“重新选择图片”，选择电脑上的 JPG、PNG 或 WebP 图片。原来的图片会保留。", error, chooseLocalCover, "重新选择图片");
    }
  }

  function chooseCover(candidate: CoverCandidate) {
    setGames((current) =>
      current.map((game) =>
        game.id === coverPickerGameId
          ? { ...game, backgroundPath: candidate.path, updatedAt: nowIso() }
          : game
      )
    );
    setIsCoverPickerOpen(false);
    setNotice("");
  }

  async function removeGames(gameIds: string[]) {
    if (!gameIds.length) return { removed: [], skipped: [], missing: [] };
    try {
      const result = await window.galLauncher.removeGames(gameIds, { version: 2, games, bookshelves });
      setGames(result.games);
      setRecentlyRemoved(result.recentlyRemoved || []);
      if (selectedId && !result.games.some(game => game.id === selectedId)) setSelectedId(result.games[0]?.id || "");
      if (result.skipped.length) setNotice(`已移除 ${result.removed.length} 部；${result.skipped.length} 部正在运行，暂未移除`);
      else setNotice(`已从游戏库移除 ${result.removed.length} 部，可在最近移除中恢复`);
      return result;
    } catch (error) {
      reportFailure("游戏未能移除", "请先关闭仍在运行的游戏，再在批量整理中重试。本操作只移除启动器记录，不删除游戏原文件。", error);
      return { removed: [], skipped: [], missing: gameIds.map(id => ({ id, reason: "error" })) };
    }
  }

  async function restoreRemovedGames(ids?: string[]) {
    try {
      const result = await window.galLauncher.restoreGames(ids);
      setGames(result.games);
      setRecentlyRemoved(result.recentlyRemoved || []);
      if (result.restored.length) setSelectedId(result.restored[0].id);
      setNotice(result.restored.length ? `已恢复 ${result.restored.length} 部游戏` : "没有可恢复的记录");
      return result;
    } catch (error) {
      reportFailure("游戏记录恢复失败", "点击“重新恢复”再试一次。游戏原文件不会被修改。", error, async () => { await restoreRemovedGames(ids); }, "重新恢复");
      return null;
    }
  }

  async function deleteGame(game: Game) {
    if (!confirm(`从游戏库移除「${game.title}」？启动器资料和游玩记录会一并移除，不会删除磁盘文件或存档，可在 30 天内恢复。`)) return;
    await removeGames([game.id]);
  }

  async function relinkMissingGame(game: Game) {
    try {
      const picked = await window.galLauncher.pickLaunchFile();
      if (!picked) return;
      const relinked = {
        ...game,
        executablePath: picked.executablePath,
        installPath: picked.installPath,
        workingDirectory: picked.workingDirectory
      };
      persistGame(relinked);
      setMissingLaunchGame(null);
      await launch(relinked);
    } catch (error) {
      reportFailure("启动文件关联失败", "原游戏记录会保留。请重新连接磁盘，选择游戏实际使用的 EXE、BAT、CMD 或快捷方式。", error, () => relinkMissingGame(game), "重新选择启动文件");
    }
  }

  function startEdit(game: Game) {
    // A game recovered from an old or hand-edited library may be missing tags or
    // bookshelfIds. Spreading them threw and left the whole app on a blank
    // screen, so both are defaulted here.
    const snapshot = structuredClone({ ...game, tags: game.tags || [], bookshelfIds: game.bookshelfIds || [] });
    editBaselineRef.current = snapshot;
    setDraft(structuredClone(snapshot));
    setIsEditing(true);
  }

  function closeEdit() {
    editBaselineRef.current = null;
    setDraft(null);
    setIsEditing(false);
  }

  function openContextMenu(e: React.MouseEvent, game: Game) {
    e.preventDefault();
    setCtxMenu({ game, x: e.clientX, y: e.clientY });
  }

  function closeContextMenu() {
    setCtxMenu(null);
  }

  function mergeEditedGame(current: Game, baseline: Game, edited: Game): Game {
    const editableFields = ["title", "originalTitle", "developer", "releaseDate", "description", "coverPath", "backgroundPath", "tags", "status", "bookshelfIds", "executablePath", "launchArguments", "workingDirectory", "runAsAdministrator", "isoPath", "isoInternalPath", "isoVolumeIndex", "isoVolumeLabel", "isoVolumeFileSystem", "isoPurpose", "installPath"] as const;
    const trackedFields = ["title", "originalTitle", "developer", "releaseDate", "description", "coverPath", "backgroundPath", "tags"] as const;
    const changes: Partial<Game> = {};
    const manual = new Set(current.metadataManualFields || []);
    for (const key of editableFields) {
      if (JSON.stringify(baseline[key]) === JSON.stringify(edited[key])) continue;
      Object.assign(changes, { [key]: edited[key] });
      if ((trackedFields as readonly string[]).includes(key)) manual.add(key);
    }
    // LE's enabled state and executable path can be edited independently.
    if (JSON.stringify(baseline.localeEmulator) !== JSON.stringify(edited.localeEmulator)) {
      const locale = { enabled: false, executablePath: "", ...current.localeEmulator };
      for (const key of ["enabled", "executablePath"] as const) {
        if (baseline.localeEmulator?.[key] !== edited.localeEmulator?.[key]) {
          Object.assign(locale, { [key]: edited.localeEmulator?.[key] ?? (key === "enabled" ? false : "") });
        }
      }
      changes.localeEmulator = locale;
    }
    return { ...current, ...changes, metadataManualFields: [...manual] };
  }

  function saveDraft() {
    const baseline = editBaselineRef.current;
    if (!draft || !baseline || baseline.id !== draft.id) return;
    const edited = draft;
    persistGameUpdate(edited.id, current => mergeEditedGame(current, baseline, edited));
    closeEdit();
    setNotice("修改已应用，正在保存…");
  }

  async function applyDraftImage(imagePath: string, field: "coverPath" | "backgroundPath", gameId: string) {
    try {
      await validateLocalImage(imagePath);
      setDraft(current => current?.id === gameId ? { ...current, [field]: imagePath } : current);
      setNotice("图片已选择，点击保存后生效");
    } catch (error) {
      reportFailure("这张图片无法使用", "原图片会保留。点击“重新选择图片”，换一张能在电脑上正常打开的 JPG、PNG 或 WebP 图片。", error, () => chooseImage(field), "重新选择图片");
    }
  }

  async function chooseImage(field: "coverPath" | "backgroundPath") {
    try {
    const imagePath = await window.galLauncher.pickImage();
    if (!imagePath || !draft) return;
    const gameId = draft.id;
    await applyDraftImage(imagePath, field, gameId);
    } catch (error) {
      reportFailure("图片未能选择", "点击“重新选择图片”，选择电脑上的 JPG、PNG 或 WebP 图片。", error, () => chooseImage(field), "重新选择图片");
    }
  }

  async function chooseLocaleEmulatorPath() {
    try {
      const picked = await window.galLauncher.pickLaunchFile();
      if (!picked) return;
      setDraft((current) => current
        ? { ...current, localeEmulator: { enabled: true, executablePath: picked.executablePath } }
        : current);
    } catch (error) {
      reportFailure("转区程序未能选择", "点击“重新选择 LEProc.exe”，选择 Locale Emulator 文件夹中的 LEProc.exe。", error, chooseLocaleEmulatorPath, "重新选择 LEProc.exe");
    }
  }

  function applyEnhancementPath(toolId: EnhancementToolId, executablePath: string) {
    setIntegrationSettings((current) => bindEnhancementPath(current, toolId, executablePath));
  }

  async function installEnhancementTool(toolId: EnhancementToolId, localArchivePath?: string): Promise<EnhancementToolStatus | null> {
    if (isInstallingEnhancementTool) return null;
    setIsInstallingEnhancementTool(true);
    setEnhancementToolProgress({ phase: "checking", toolId, version: "", percent: 0 });
    setNotice(`${toolId === "magpie" ? "Magpie" : "Locale Emulator"} 正在准备安装…`);
    try {
      const result = await window.galLauncher.installEnhancementTool(toolId, localArchivePath ? { localArchivePath } : undefined);
      setEnhancementTools((current) => current.some((item) => item.id === toolId)
        ? current.map((item) => item.id === toolId ? { ...item, ...result } : item)
        : [...current, result]);
      applyEnhancementPath(toolId, result.executablePath || "");
      setNotice(`${toolId === "magpie" ? "Magpie" : "Locale Emulator"} 已就绪`);
      return result;
    } catch (error) {
      reportFailure("增强工具安装失败", "请检查网络和磁盘空间后重试；也可以在游戏资料中选择已经安装好的工具程序。", error, async () => { await installEnhancementTool(toolId, localArchivePath); }, "重新安装");
      return null;
    } finally {
      setIsInstallingEnhancementTool(false);
    }
  }

  async function selectExistingEnhancementTool(toolId: EnhancementToolId) {
    try {
      const picked = await window.galLauncher.pickLaunchFile();
      if (!picked) return;
      const result = await window.galLauncher.selectExistingEnhancementTool(toolId, picked.executablePath);
      setEnhancementTools((current) => current.some((item) => item.id === toolId)
        ? current.map((item) => item.id === toolId ? { ...item, ...result } : item)
        : [...current, result]);
      applyEnhancementPath(toolId, result.executablePath || "");
      setNotice(`${toolId === "magpie" ? "Magpie" : "Locale Emulator"} 已绑定`);
      return result;
    } catch (error) {
      reportFailure("工具未能绑定", `点击“重新选择程序”，选择 ${toolId === "magpie" ? "Magpie.exe" : "LEProc.exe"}，不要选择安装包或快捷方式。`, error, async () => { await selectExistingEnhancementTool(toolId); }, "重新选择程序");
    }
  }

  async function installEnhancementToolFromArchive(toolId: EnhancementToolId) {
    const archivePath = await window.galLauncher.pickEnhancementToolArchive(toolId);
    if (archivePath) await installEnhancementTool(toolId, archivePath);
  }

  async function toggleGameEnhancement(game: Game, toolId: EnhancementToolId, resolvedPath?: string, magpiePresetId?: MagpiePresetId) {
    const enabled = toolId === "magpie"
      ? game.magpieEnabled === true
      : game.localeEmulator?.enabled === true;
    if (enabled && !(toolId === "magpie" && magpiePresetId)) {
      const next = toolId === "magpie"
        ? { ...game, magpieEnabled: false, updatedAt: nowIso() }
        : { ...game, localeEmulator: { enabled: false, executablePath: game.localeEmulator?.executablePath || "" }, updatedAt: nowIso() };
      persistGame(next);
      setNotice(`${toolId === "magpie" ? "超分" : "转区"}已关闭`);
      return;
    }

    const available = enhancementTools.find(item => item.id === toolId && item.status === "available" && item.executablePath);
    let executablePath = resolvedPath || available?.executablePath || (toolId === "magpie"
      ? integrationSettings.magpiePath
      : game.localeEmulator?.executablePath || integrationSettings.localeEmulatorPath);
    if (!executablePath) {
      const installed = await installEnhancementTool(toolId);
      executablePath = installed?.executablePath || "";
    }
    if (toolId === "localeEmulator" && !executablePath) {
      setNotice("转区工具尚未就绪，未启用当前游戏");
      return;
    }
    if (toolId === "magpie" && !executablePath) {
      setNotice("超分工具尚未就绪，未启用当前游戏");
      return;
    }

    applyEnhancementPath(toolId, executablePath);
    const next = toolId === "magpie"
      ? enableMagpieForGame(game, magpiePresetId || game.magpiePresetId || "balanced")
      : { ...game, localeEmulator: { enabled: true, executablePath }, updatedAt: nowIso() };
    persistGame(next);
    setNotice(`${toolId === "magpie" ? "超分" : "转区"}已为《${game.title}》启用`);
  }

  const counts = {
    total: games.length,
    active: games.filter((game) => game.status === "进行中").length,
    done: games.filter((game) => game.status === "已通关").length
  };
  const totalSeconds = useMemo(() => {
    return games.reduce((sum, game) => sum + getTotalPlaySeconds(game, clockTick), 0);
  }, [games, clockTick]);
  const recentGames = useMemo(() => {
    return games
      .filter((g) => g.lastPlayedAt)
      .sort((a, b) => new Date(b.lastPlayedAt!).getTime() - new Date(a.lastPlayedAt!).getTime())
      .slice(0, 3);
  }, [games]);
  const popularTags = useMemo(() => {
    const freq: Record<string, number> = {};
    for (const g of games) {
      for (const t of g.tags || []) {
        if (t) freq[t] = (freq[t] || 0) + 1;
      }
    }
    return Object.entries(freq)
      .sort((a, b) => b[1] - a[1])
      .slice(0, 8)
      .map(([tag]) => tag);
  }, [games]);

  return {
    games,
    selectedId, setSelectedId,
    query, setQuery,
    statusFilter, setStatusFilter,
    viewMode, setViewMode,
    isCategoriesOpen, setIsCategoriesOpen,
    bookshelves, collectionScope, setCollectionScope, collectionBookshelfId, setCollectionBookshelfId, selectCollectionScope, collectionSort, setCollectionSort, collectionSortDirection, toggleCollectionSortDirection, reorderVisibleGames,
    collectionBaseCount: collectionBaseGames.length, openCollectionGame, clearCollectionFilters,
    createBookshelf, renameBookshelf, moveBookshelf, reorderBookshelves, setGameBookshelves, addGamesToBookshelves, removeGamesFromBookshelf, addTagsToGames, deleteBookshelf, bulkCandidates, setBulkCandidates, bulkScanItems, setBulkScanItems, isScanningBulk, bulkScanProgress, scanBulkImport, cancelBulkScan, importBulkCandidates,
    recentlyRemoved, removeGames, restoreRemovedGames,
    // Plan T13
    setPlayTimeTarget, clearPlayTimeAdjustment,
    // Plan T14 / LANG-01
    displayTitlePreference, setDisplayTitlePreference, displayTitleOf: (game: Game) => resolveDisplayTitle(game, displayTitlePreference),
    // Plan T14 / PROVIDER-01..03
    providerSettings, setProviderSettings, toggleProvider, toggleProviderCapability, setProviderPriority,
    providerSettingsReady, providerSettingsError,
    metadataProviders: DEFAULT_PROVIDERS,
    activeProvidersFor: (capability?: MetadataCapability) => activeProvidersFor(providerSettings, DEFAULT_PROVIDERS, capability),
    canProviderServe: (providerId: string, capability: MetadataCapability) => {
      const definition = DEFAULT_PROVIDERS.find(item => item.id === providerId);
      return definition ? canProviderServe(providerSettings, definition, capability) : false;
    },
    providerSearchPlan: (capability?: MetadataCapability) => providerSearchPlan(providerSettings, DEFAULT_PROVIDERS, capability),
    isEditing,
    isInfoOpen, setIsInfoOpen,
    isThemeOpen, setIsThemeOpen,
    theme, setTheme,
    draft, setDraft,
    notice, setNotice, reportFailure,
    saveFailure, operationFailure, recoveryBusy, runRecovery, saveCurrentLibrary,
    dismissOperationFailure: () => setOperationFailure(null),
  libraryBlocked,
    missingLaunchGame,
    imageCache,
    coverCandidates,
    isCoverPickerOpen, setIsCoverPickerOpen,
    isFindingCovers,
    coverSearchElapsedSeconds: coverSearchStartedAt ? Math.max(0, Math.floor((searchTick - coverSearchStartedAt) / 1000)) : 0,
    coverSearchError, retryCoverSearch, chooseLocalCover, cancelCoverSearch, applyDraftImage,
    metadataCandidates,
    candidateGameId,
    isCandidatePickerOpen, setIsCandidatePickerOpen,
    isSearchingMetadata,
    metadataSearchElapsedSeconds: metadataSearchStartedAt ? Math.max(0, Math.floor((searchTick - metadataSearchStartedAt) / 1000)) : 0,
    metadataSearchError,
    isApplyingMetadata,
    metadataKeyword, setMetadataKeyword,
    clockTick,
    fadingImage,
    tagFilter, setTagFilter, tagFilters, setTagFilters, toggleTagFilter,
    ctxMenu,
    shelfRef,
    selected,
    selectedImage,
    usesCoverFallback,
    filteredGames,
    collectionGames,
    bulkEnrichment,
    cancelBulkEnrichment,
    retryBulkEnrichmentFailures,
    metadataReviewCount: games.filter(game => game.metadataReviewCandidates?.length).length,
    isBulkMetadataReviewOpen,
    openBulkMetadataReview,
    skipBulkMetadataReview,
    counts,
    totalSeconds,
    recentGames,
    popularTags,
    persistGame,
    openMetadataCandidates,
    applyMetadataCandidate,
    closeMetadataCandidates,
    addGame,
    addGameFromPath,
    addSelectedLaunchPath, addSelectedLaunchPaths,
    addUnlinkedFolder,
    addIsoRecord,
    addUnavailableIsoRecord,
    missingLaunchReason,
    launch,
    rescanMetadata,
    exportBackup,
    importBackup,
    findCovers,
    chooseCover,
    deleteGame,
    startEdit,
    closeEdit,
    openContextMenu,
    closeContextMenu,
    saveDraft,
    chooseImage
    ,chooseLocaleEmulatorPath
    ,relinkMissingGame
    ,dismissMissingLaunch: () => { setMissingLaunchGame(null); setMissingLaunchReason(null); }
    ,retryBangumiRating
    ,openBangumi
    ,retryTranslation
    ,integrationSettings, setIntegrationSettings
    ,enhancementTools, enhancementToolProgress, isInstallingEnhancementTool
    ,installEnhancementTool, installEnhancementToolFromArchive, selectExistingEnhancementTool, toggleGameEnhancement
  };
}

export type LibraryController = ReturnType<typeof useLibrary>;
