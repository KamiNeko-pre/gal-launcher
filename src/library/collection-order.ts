// Plan T06: shared manual ordering for games and shelves.
//
// The renderer keeps a display order per collection, but it must be able to
// derive that order from a filtered view without corrupting the hidden slots.
// All of the arithmetic lives here so the bookshelf grid, the category grid and
// any future view agree on the same answer.

export type CollectionKey = "all" | "unfiled" | `shelf:${string}`;

export type CollectionSort =
  | "manual"
  | "lastPlayed"
  | "title"
  | "added"
  | "playTime"
  | "releaseDate"
  | "rating";

export type CollectionPreference = {
  sort: CollectionSort;
  direction: "asc" | "desc";
  gameOrderIds: string[];
};

export function collectionKey(scope: string, bookshelfId = ""): CollectionKey {
  if (scope === "shelf") return `shelf:${bookshelfId}`;
  return scope === "unfiled" ? "unfiled" : "all";
}

export const LEGACY_PREFERENCE_KEYS = [
  "gal-launcher-collection-sorts",
  "gal-launcher-collection-sort-directions"
] as const;

// Plan T02/T06: the pre-v3 build kept browsing preferences in localStorage, so a
// user upgrading would silently lose their per-collection sort. This reads the
// legacy keys once and maps the old scope names onto v3 collection keys.
//
// The old keys used the bare shelf id as the scope name, so a shelf named
// "rain" collided with the reserved scopes; those collisions are resolved in
// favour of the reserved scope and the shelf preference is dropped rather than
// applied to the wrong collection.
export function readLegacyPreferences(
  storage: { getItem(key: string): string | null },
  shelfIds: string[]
): Record<string, CollectionPreference> {
  const read = (key: string): Record<string, unknown> => {
    try {
      const raw = storage.getItem(key);
      if (!raw) return {};
      const parsed = JSON.parse(raw);
      return parsed && typeof parsed === "object" && !Array.isArray(parsed)
        ? (parsed as Record<string, unknown>)
        : {};
    } catch {
      return {};
    }
  };
  const sorts = read(LEGACY_PREFERENCE_KEYS[0]);
  const directions = read(LEGACY_PREFERENCE_KEYS[1]);
  if (!Object.keys(sorts).length && !Object.keys(directions).length) return {};

  const shelfSet = new Set(shelfIds);
  const result: Record<string, CollectionPreference> = {};
  for (const scope of new Set([...Object.keys(sorts), ...Object.keys(directions)])) {
    if (!scope) continue;
    // A legacy shelf scope is a bare id; "all"/"unfiled" are already v3 keys.
    const key = scope === "all" || scope === "unfiled"
      ? scope
      : shelfSet.has(scope)
        ? `shelf:${scope}`
        : "";
    if (!key) continue;
    const sort = sorts[scope];
    const direction = directions[scope];
    result[key] = {
      sort: typeof sort === "string" ? (sort as CollectionSort) : "lastPlayed",
      direction: direction === "asc" || direction === "desc" ? direction : defaultDirectionFor(sort as CollectionSort),
      gameOrderIds: []
    };
  }
  return result;
}

// Merges migrated legacy preferences into the persisted ones without ever
// overwriting something the user already set in the new build.
export function mergeLegacyPreferences(
  persisted: Record<string, CollectionPreference>,
  legacy: Record<string, CollectionPreference>,
  overwriteDefaults = false
): Record<string, CollectionPreference> {
  const merged = { ...persisted };
  for (const [key, value] of Object.entries(legacy)) {
    if (merged[key] && !overwriteDefaults) continue;
    merged[key] = value;
  }
  return merged;
}

export function defaultDirectionFor(sort: CollectionSort): "asc" | "desc" {
  return sort === "title" ? "asc" : "desc";
}

/**
 * Direction to use after the user picks a different sort.
 *
 * Re-picking the same sort keeps the current direction, so a deliberate flip is
 * not undone. Switching to a new sort adopts that sort's natural direction --
 * otherwise "标题 A–Z" would silently render Z–A whenever the user came from a
 * descending sort, which reads as a broken dropdown.
 */
export function directionAfterSortChange(
  current: Pick<CollectionPreference, "sort" | "direction">,
  next: CollectionSort
): "asc" | "desc" {
  return next === current.sort ? current.direction : defaultDirectionFor(next);
}

// Every sort dropdown must offer the same options, otherwise manual ordering
// becomes reachable from one view and unreachable from another.
export const COLLECTION_SORT_OPTIONS: { value: CollectionSort; label: string }[] = [
  { value: "manual", label: "手动排序" },
  { value: "lastPlayed", label: "最近游玩" },
  { value: "title", label: "标题 A–Z" },
  { value: "added", label: "最近添加" },
  { value: "playTime", label: "游玩时长" },
  { value: "releaseDate", label: "发售日期" },
  { value: "rating", label: "我的评分" }
];

// Ordinal for a game inside a manual order. Unknown ids sort after known ones so
// a newly added game appears at the end rather than jumping to the front.
function rankIn(order: string[], id: string): number {
  const index = order.indexOf(id);
  return index === -1 ? Number.MAX_SAFE_INTEGER : index;
}

export function applyManualOrder<T extends { id: string }>(games: T[], order: string[]): T[] {
  return games
    .map((game, index) => ({ game, index }))
    .sort((left, right) => {
      const rank = rankIn(order, left.game.id) - rankIn(order, right.game.id);
      // Fall back to the pre-existing display order so equal ranks stay stable.
      return rank || left.index - right.index;
    })
    .map(entry => entry.game);
}

// ORD-02: reordering inside a filtered view may only rewrite the slots the
// visible ids already occupy. `[a,b,c,d]` with visible `[b,d]` reordered to
// `[d,b]` must produce `[a,d,c,b]` -- `a` and `c` keep their positions.
export function mergeVisibleOrder(
  currentOrder: string[],
  visibleIdsBefore: string[],
  visibleIdsAfter: string[]
): string[] {
  const before = new Set(visibleIdsBefore);
  if (before.size === 0 || visibleIdsAfter.length === 0) return currentOrder.slice();

  const queue = visibleIdsAfter.slice();
  const result: string[] = [];
  // Walk only the ids that already have a slot. Hidden ids keep their exact
  // position; a visible slot is filled from the new visible sequence.
  for (const id of currentOrder) {
    if (before.has(id)) {
      result.push(queue.shift() ?? id);
    } else {
      result.push(id);
    }
  }
  // Visible ids that had no slot (newly added games) go to the end, and anything
  // the queue still holds is appended so no visible id can be lost.
  while (queue.length) {
    const id = queue.shift() as string;
    if (!result.includes(id)) result.push(id);
  }
  return result;
}

// ORD-01: the first successful manual reorder of an automatically sorted
// collection seeds the order from the current full display order. Doing this in
// one place keeps every entry point consistent.
export function seedManualOrder(
  preference: CollectionPreference,
  fullDisplayOrder: string[]
): CollectionPreference {
  if (preference.sort === "manual" && preference.gameOrderIds.length) return preference;
  return {
    sort: "manual",
    direction: preference.direction,
    gameOrderIds: fullDisplayOrder.slice()
  };
}

// ORD-04: membership changes keep the stored order valid.
export function pruneOrder(order: string[], currentIds: string[]): string[] {
  const alive = new Set(currentIds);
  const kept = order.filter(id => alive.has(id));
  // Newly seen ids go to the end so nothing is lost.
  for (const id of currentIds) if (!kept.includes(id)) kept.push(id);
  return kept;
}

export function shelfOrderAfterDelete(order: string[], deletedShelfId: string): string[] {
  void deletedShelfId;
  return order.slice();
}
