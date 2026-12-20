import type { Game, GamePatch, GameStatus } from "./types";

export const statusMeta: Record<GameStatus, { tone: string }> = {
  想玩: { tone: "wish" },
  未开始: { tone: "idle" },
  进行中: { tone: "active" },
  已通关: { tone: "done" },
  搁置: { tone: "paused" }
};

export function formatDate(value: string | null | undefined): string {
  if (!value) return "尚未启动";
  const parsed = new Date(value);
  if (!Number.isFinite(parsed.getTime())) return "尚未启动";
  return new Intl.DateTimeFormat("zh-CN", {
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit"
  }).format(parsed);
}

export function formatBytes(value: number): string {
  if (!Number.isFinite(value) || value <= 0) return "0 B";
  const units = ["B", "KB", "MB", "GB", "TB"];
  const index = Math.min(units.length - 1, Math.floor(Math.log(value) / Math.log(1024)));
  return `${(value / 1024 ** index).toFixed(index ? 1 : 0)} ${units[index]}`;
}

export function normalizeTags(raw: string): string[] {
  return raw
    .split(/[，,]/)
    .map((item) => item.trim())
    .filter(Boolean);
}

export function metadataSourceLabel(source?: string): string {
  if (source === "galgamewiki") return "GalgameWiki";
  if (source === "vndb") return "VNDB";
  if (source === "ymgal") return "月幕 Galgame";
  if (source === "bangumi") return "Bangumi";
  if (source === "steam") return "Steam";
  if (source === "dlsite") return "DLsite";
  if (source === "community") return "社区信息";
  return source || "本地资料";
}

export function metadataSourceUrl(source?: string, sourceId?: string): string | null {
  const src = (source || "").trim().toLowerCase();
  const id = (sourceId || "").trim();
  if (!src || !id) return null;
  if (src === "vndb") {
    const clean = id.toLowerCase().startsWith("v") ? id.toLowerCase() : `v${id}`;
    return `https://vndb.org/${clean}`;
  }
  if (src === "bangumi") return `https://bgm.tv/subject/${id}`;
  if (src === "ymgal") {
    const num = id.replace(/^ga/i, "");
    return `https://www.ymgal.games/GA${num}`;
  }
  if (src === "steam") return `https://store.steampowered.com/app/${id}`;
  if (src === "dlsite") {
    const upper = id.toUpperCase();
    const site = upper.startsWith("VJ") ? "pro" : upper.startsWith("BJ") ? "books" : "maniax";
    return `https://www.dlsite.com/${site}/work/=/product_id/${upper}.html`;
  }
  return null;
}

export function formatBgmRating(game: Game, options?: { busy?: boolean }): string {
  if (options?.busy) return "查询中";
  if (
    game.bgmRatingStatus === "network_error" ||
    game.bgmRatingStatus === "rate_limited" ||
    game.bgmRatingStatus === "parse_error"
  ) {
    return "暂时无法连接";
  }
  if (game.bgmRatingStatus === "no_match") return "未找到可靠匹配";
  if (!game.bgmRatingCheckedAt && !game.bgmScore) return "尚未查询";
  if (!game.bgmScore) return "暂无";
  const count = game.bgmScoreCount ? ` / ${game.bgmScoreCount}人` : "";
  return `${game.bgmScore.toFixed(1)}${count}`;
}

export function metadataChecks(game: Game) {
  return [
    { label: "标题", ok: Boolean(game.title) },
    { label: "竖版封面", ok: Boolean(game.coverPath) },
    { label: "横版图", ok: Boolean(game.backgroundPath && game.backgroundPath !== game.coverPath) },
    { label: "简介", ok: Boolean(game.description && game.description.length > 24) },
    { label: "评分", ok: Boolean(game.bgmScore) },
    { label: "启动文件", ok: Boolean(game.executablePath) }
  ];
}

export function completeness(game: Game): number {
  const checks = metadataChecks(game);
  return Math.round((checks.filter((item) => item.ok).length / checks.length) * 100);
}

export function parseRatingInput(raw: string): number | null {
  const trimmed = raw.trim();
  if (!trimmed) return 0;
  const num = Number(trimmed);
  if (!Number.isFinite(num) || num < 0 || num > 10) return null;
  return Math.round(num * 10) / 10;
}

export function formatPersonalRating(rating?: number): string {
  if (typeof rating !== "number" || !Number.isFinite(rating) || rating <= 0) return "未评分";
  return `${rating.toFixed(1)} / 10`;
}

export interface EditableGameDraft {
  title: string;
  originalTitle: string;
  preferProviderName: boolean;
  developer: string;
  releaseDate: string;
  status: string;
  rating: number;
  ratingNote: string;
  nsfwMode: "auto" | "nsfw" | "sfw";
  tags: string[];
  bookshelfIds: string[];
  description: string;
  executablePath: string;
  launchArguments: string;
  workingDirectory: string;
  runAsAdministrator: boolean;
  localeEmulator: { enabled: boolean; executablePath: string };
  magpieEnabled: boolean;
  magpiePresetId: Game["magpiePresetId"];
  savePaths: string[];
  coverPath: string;
  backgroundPath: string;
  isoPath: string;
  isoInternalPath: string;
}

export function createEditableDraft(game: Game): EditableGameDraft {
  const rating =
    typeof game.rating === "number" && Number.isFinite(game.rating) && game.rating > 0
      ? Math.round(Math.min(10, game.rating) * 10) / 10
      : 0;
  return {
    title: game.title || "",
    originalTitle: game.originalTitle || "",
    preferProviderName: Boolean(game.preferProviderName),
    developer: game.developer || "",
    releaseDate: game.releaseDate || "",
    status: game.status || "未开始",
    rating,
    ratingNote: game.ratingNote || "",
    nsfwMode: game.nsfw === true ? "nsfw" : game.nsfw === false ? "sfw" : "auto",
    tags: Array.isArray(game.tags) ? game.tags.slice() : [],
    bookshelfIds: Array.isArray(game.bookshelfIds) ? game.bookshelfIds.slice() : [],
    description: game.description || "",
    executablePath: game.executablePath || "",
    launchArguments: game.launchArguments || "",
    workingDirectory: game.workingDirectory || "",
    runAsAdministrator: Boolean(game.runAsAdministrator),
    localeEmulator: {
      enabled: Boolean(game.localeEmulator?.enabled),
      executablePath: game.localeEmulator?.executablePath || ""
    },
    magpieEnabled: Boolean(game.magpieEnabled),
    magpiePresetId: game.magpiePresetId || "balanced",
    savePaths: Array.isArray(game.savePaths) ? game.savePaths.slice() : [],
    coverPath: game.coverPath || "",
    backgroundPath: game.backgroundPath || "",
    isoPath: game.isoPath || "",
    isoInternalPath: game.isoInternalPath || ""
  };
}

function sameStringArray(a: readonly string[], b: readonly string[]): boolean {
  return a.length === b.length && a.every((item, idx) => item === b[idx]);
}

/**
 * Computes a minimal field-level patch comparing `draft` against `baseline`.
 * Unchanged fields (such as concurrent bgmScore, playTime, or untouched text)
 * are NEVER included in the patch. When only one sub-field of `localeEmulator`
 * changed, the unchanged sub-field is merged from `latestLocaleEmulator` so
 * concurrent updates to the sibling sub-field are never clobbered.
 */
export function diffGameDraft(
  baseline: EditableGameDraft,
  draft: EditableGameDraft,
  latestLocaleEmulator?: Game["localeEmulator"]
): GamePatch | null {
  const patch: GamePatch = { mode: "manual" };
  let changed = false;

  const stringFields = [
    "title",
    "originalTitle",
    "developer",
    "releaseDate",
    "status",
    "description",
    "executablePath",
    "launchArguments",
    "workingDirectory",
    "coverPath",
    "backgroundPath",
    "isoPath",
    "isoInternalPath"
  ] as const;

  for (const key of stringFields) {
    if (draft[key] !== baseline[key]) {
      (patch as Record<string, unknown>)[key] = draft[key];
      changed = true;
    }
  }

  if (draft.preferProviderName !== baseline.preferProviderName) {
    patch.preferProviderName = draft.preferProviderName;
    changed = true;
  }

  if (draft.rating !== baseline.rating) {
    patch.rating = draft.rating;
    changed = true;
  }

  if (draft.ratingNote !== baseline.ratingNote) {
    patch.ratingNote = draft.ratingNote;
    changed = true;
  }

  if (draft.nsfwMode !== baseline.nsfwMode) {
    if (draft.nsfwMode === "nsfw") patch.nsfw = true;
    else if (draft.nsfwMode === "sfw") patch.nsfw = false;
    else patch.clearNsfw = true;
    changed = true;
  }

  if (!sameStringArray(draft.tags, baseline.tags)) {
    patch.tags = draft.tags.slice();
    changed = true;
  }
  if (!sameStringArray(draft.bookshelfIds, baseline.bookshelfIds)) {
    patch.bookshelfIds = draft.bookshelfIds.slice();
    changed = true;
  }
  if (!sameStringArray(draft.savePaths, baseline.savePaths)) {
    patch.savePaths = draft.savePaths.slice();
    changed = true;
  }
  if (draft.runAsAdministrator !== baseline.runAsAdministrator) {
    patch.runAsAdministrator = draft.runAsAdministrator;
    changed = true;
  }

  const leEnabledChanged = draft.localeEmulator.enabled !== baseline.localeEmulator.enabled;
  const lePathChanged = draft.localeEmulator.executablePath !== baseline.localeEmulator.executablePath;
  if (leEnabledChanged || lePathChanged) {
    patch.localeEmulator = {
      enabled: leEnabledChanged
        ? draft.localeEmulator.enabled
        : (latestLocaleEmulator?.enabled ?? draft.localeEmulator.enabled),
      executablePath: lePathChanged
        ? draft.localeEmulator.executablePath
        : (latestLocaleEmulator?.executablePath ?? draft.localeEmulator.executablePath)
    };
    changed = true;
  }

  if (draft.magpieEnabled !== baseline.magpieEnabled) {
    patch.magpieEnabled = draft.magpieEnabled;
    changed = true;
  }
  if (draft.magpiePresetId !== baseline.magpiePresetId) {
    patch.magpiePresetId = draft.magpiePresetId;
    changed = true;
  }

  return changed ? patch : null;
}

type LaunchTarget = Pick<Game, "executablePath" | "isoPath">;

export function hasLaunchTarget(game: LaunchTarget): boolean {
  // Imported Steam games have a steam:// executable path; metadata alone is not a launch target.
  return Boolean(game.executablePath?.trim() || game.isoPath?.trim());
}

export function isVirtualWishlistGame(game: (LaunchTarget & Pick<Game, "archived" | "status">) | null | undefined): boolean {
  return Boolean(game && !game.archived && game.status === "想玩" && !hasLaunchTarget(game));
}

export interface SearchFailureSummaryItem {
  source: string;
  status?: string;
  message?: string;
}

function humanizeSourceStatus(status?: string, message?: string): string {
  const msg = String(message || "").trim();
  if (msg) return msg;
  const st = String(status || "").trim().toLowerCase();
  if (st === "timeout" || st === "deadline_exceeded") return "响应超时";
  if (st === "rate_limited" || st === "429") return "请求限流";
  if (st === "auth_error" || st === "unauthorized" || st === "forbidden") return "鉴权失败";
  if (st === "network_error") return "网络连接失败";
  return "请求失败";
}

/** Formats per-provider failures into a concise, user-readable Chinese summary. */
export function formatSearchFailureSummary(failedSources: readonly SearchFailureSummaryItem[]): string {
  return failedSources
    .map((item) => {
      const label = metadataSourceLabel(item.source);
      return `${label}（${humanizeSourceStatus(item.status, item.message)}）`;
    })
    .join("、");
}
