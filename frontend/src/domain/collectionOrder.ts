import { displaySortKey } from "./displayTitle";
import { displayPlaySeconds } from "./playTime";
import type {
  CollectionKey,
  CollectionPreference,
  CollectionScope,
  CollectionSort,
  CollectionSortDirection,
  DisplayTitlePreference,
  Game
} from "./types";

export const COLLECTION_SORT_OPTIONS: readonly { value: CollectionSort; label: string }[] = [
  { value: "manual", label: "手动排序" },
  { value: "lastPlayed", label: "最近游玩" },
  { value: "title", label: "标题 A–Z" },
  { value: "added", label: "最近添加" },
  { value: "playTime", label: "游玩时长" },
  { value: "releaseDate", label: "发售日期" },
  { value: "rating", label: "我的评分" }
];

export function collectionKey(scope: CollectionScope | string, bookshelfId = ""): CollectionKey {
  if (scope === "shelf") return `shelf:${bookshelfId}`;
  if (scope === "unfiled") return "unfiled";
  if (scope === "wishlist") return "wishlist";
  return "all";
}

export function defaultDirectionFor(sort: CollectionSort): CollectionSortDirection {
  return sort === "title" ? "asc" : "desc";
}

export function directionAfterSortChange(
  current: Pick<CollectionPreference, "sort" | "direction">,
  next: CollectionSort
): CollectionSortDirection {
  return next === current.sort ? current.direction : defaultDirectionFor(next);
}

export function defaultCollectionPreference(sort: CollectionSort = "lastPlayed"): CollectionPreference {
  return {
    sort,
    direction: defaultDirectionFor(sort),
    gameOrderIds: []
  };
}

function rankIn(order: string[], id: string): number {
  const index = order.indexOf(id);
  return index === -1 ? Number.MAX_SAFE_INTEGER : index;
}

export function applyManualOrder<T extends { id: string }>(games: readonly T[], order: string[]): T[] {
  return games
    .map((game, index) => ({ game, index }))
    .sort((left, right) => {
      const rank = rankIn(order, left.game.id) - rankIn(order, right.game.id);
      return rank || left.index - right.index;
    })
    .map((entry) => entry.game);
}

/**
 * Moves `sourceId` into the original slot occupied by `targetId`, preserving
 * target-slot semantics for both forward and backward adjacent/distant drags.
 */
export function moveInOrder(ids: readonly string[], sourceId: string, targetId: string): string[] {
  if (!sourceId || sourceId === targetId) return ids.slice();
  const next = ids.slice();
  const from = next.indexOf(sourceId);
  const at = next.indexOf(targetId);
  if (from < 0 || at < 0) return ids.slice();
  next.splice(at, 0, next.splice(from, 1)[0]);
  return next;
}

/**
 * Rewrites only the slots currently occupied by `visibleIdsBefore` using
 * `visibleIdsAfter`, leaving hidden items in their exact positions.
 */
export function mergeVisibleOrder(
  currentOrder: readonly string[],
  visibleIdsBefore: readonly string[],
  visibleIdsAfter: readonly string[]
): string[] {
  const before = new Set(visibleIdsBefore);
  if (before.size === 0 || visibleIdsAfter.length === 0) return currentOrder.slice();

  const queue = visibleIdsAfter.slice();
  const result: string[] = [];
  for (const id of currentOrder) {
    if (before.has(id)) {
      result.push(queue.shift() ?? id);
    } else {
      result.push(id);
    }
  }
  while (queue.length > 0) {
    const id = queue.shift() as string;
    if (!result.includes(id)) result.push(id);
  }
  return result;
}

export function seedManualOrder(
  preference: CollectionPreference,
  fullDisplayOrder: readonly string[]
): CollectionPreference {
  if (preference.sort === "manual" && preference.gameOrderIds.length > 0) return preference;
  return {
    sort: "manual",
    direction: preference.direction,
    gameOrderIds: fullDisplayOrder.slice()
  };
}

export function pruneOrder(order: readonly string[], currentIds: readonly string[]): string[] {
  const alive = new Set(currentIds);
  const kept = order.filter((id) => alive.has(id));
  for (const id of currentIds) {
    if (!kept.includes(id)) kept.push(id);
  }
  return kept;
}

const titleCollator = new Intl.Collator("zh-Hans-CN-u-co-pinyin", {
  numeric: true,
  sensitivity: "base"
});

function dateValue(value: string | null | undefined): number | null {
  if (!value) return null;
  const parsed = Date.parse(value);
  return Number.isFinite(parsed) ? parsed : null;
}

function compareTitles(left: Game, right: Game, preference: DisplayTitlePreference): number {
  return (
    titleCollator.compare(displaySortKey(left, preference), displaySortKey(right, preference)) ||
    left.id.localeCompare(right.id)
  );
}

export function compareCollectionGames(
  sort: CollectionSort,
  direction: CollectionSortDirection = defaultDirectionFor(sort),
  preference: DisplayTitlePreference = "chinese",
  nowMs?: number
): (left: Game, right: Game) => number {
  return (left: Game, right: Game) => {
    if (sort === "title") {
      return (direction === "asc" ? 1 : -1) * compareTitles(left, right, preference);
    }
    const leftValue =
      sort === "lastPlayed"
        ? dateValue(left.lastPlayedAt)
        : sort === "added"
          ? dateValue(left.createdAt)
          : sort === "releaseDate"
            ? dateValue(left.releaseDate)
            : sort === "playTime"
              ? displayPlaySeconds(left, nowMs)
              : Number(left.rating || 0);
    const rightValue =
      sort === "lastPlayed"
        ? dateValue(right.lastPlayedAt)
        : sort === "added"
          ? dateValue(right.createdAt)
          : sort === "releaseDate"
            ? dateValue(right.releaseDate)
            : sort === "playTime"
              ? displayPlaySeconds(right, nowMs)
              : Number(right.rating || 0);

    const leftMissing = leftValue === null || !Number.isFinite(leftValue);
    const rightMissing = rightValue === null || !Number.isFinite(rightValue);
    if (leftMissing !== rightMissing) return leftMissing ? 1 : -1;
    if (!leftMissing && !rightMissing && leftValue !== rightValue) {
      return (direction === "asc" ? 1 : -1) * (leftValue - rightValue);
    }
    return compareTitles(left, right, preference);
  };
}

/**
 * Shared sort entrypoint for both home shelf and collection grid views.
 */
export function sortCollectionGames(
  games: readonly Game[],
  preference: CollectionPreference,
  displayTitlePreference: DisplayTitlePreference = "chinese",
  nowMs?: number
): Game[] {
  if (preference.sort === "manual") {
    return applyManualOrder(games, preference.gameOrderIds);
  }
  return games
    .slice()
    .sort(compareCollectionGames(preference.sort, preference.direction, displayTitlePreference, nowMs));
}
