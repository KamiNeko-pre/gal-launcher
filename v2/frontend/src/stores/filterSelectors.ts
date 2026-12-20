import {
  applyManualOrder,
  collectionKey,
  defaultCollectionPreference,
  sortCollectionGames
} from "../domain/collectionOrder";
import { searchTitleHaystack } from "../domain/displayTitle";
import { isVirtualWishlistGame } from "../domain/gameUtils";
import type {
  CollectionPreference,
  CollectionScope,
  DisplayTitlePreference,
  Game,
  GameStatus
} from "../domain/types";

export interface FilterCriteria {
  collectionScope: CollectionScope;
  collectionBookshelfId: string;
  query: string;
  statusFilter: GameStatus | "全部";
  tagFilters: string[];
  displayTitlePreference: DisplayTitlePreference;
}

export function selectCollectionBaseGames(
  games: readonly Game[],
  scope: CollectionScope,
  bookshelfId: string
): Game[] {
  if (scope === "wishlist") {
    return games.filter((game) => isVirtualWishlistGame(game));
  }
  if (scope === "shelf") {
    return games.filter((game) => Boolean(game.bookshelfIds?.includes(bookshelfId)));
  }
  if (scope === "unfiled") {
    return games.filter((game) => !isVirtualWishlistGame(game) && !(game.bookshelfIds && game.bookshelfIds.length > 0));
  }
  return games.filter((game) => !isVirtualWishlistGame(game));
}

export function resolveActiveCollectionPreference(
  collectionPreferences: Record<string, CollectionPreference>,
  scope: CollectionScope,
  bookshelfId: string
): CollectionPreference {
  const key = collectionKey(scope, bookshelfId);
  return collectionPreferences[key] ?? defaultCollectionPreference("lastPlayed");
}

/**
 * Shared ordered collection derivation used by both home and collection views.
 */
export function selectCollectionGames(
  games: readonly Game[],
  filter: FilterCriteria,
  collectionPreferences: Record<string, CollectionPreference>,
  nowMs?: number
): Game[] {
  const base =
    filter.collectionScope === "all" && filter.statusFilter === "想玩"
      ? games.filter((game) => game.status === "想玩")
      : selectCollectionBaseGames(games, filter.collectionScope, filter.collectionBookshelfId);
  const needle = filter.query.trim().toLowerCase();

  const scoped = base
    .filter((game) => filter.statusFilter === "全部" || game.status === filter.statusFilter)
    .filter((game) => {
      if (!filter.tagFilters.length) return true;
      const gameTags = Array.isArray(game.tags) ? game.tags : [];
      return filter.tagFilters.some((tag) => gameTags.includes(tag));
    })
    .filter((game) => {
      if (!needle) return true;
      const haystack = [
        ...searchTitleHaystack(game),
        game.developer || "",
        ...(Array.isArray(game.tags) ? game.tags : [])
      ];
      return haystack.some((value) => (value || "").toLowerCase().includes(needle));
    });

  const pref = resolveActiveCollectionPreference(
    collectionPreferences,
    filter.collectionScope,
    filter.collectionBookshelfId
  );
  return sortCollectionGames(scoped, pref, filter.displayTitlePreference, nowMs);
}

export function selectFullCollectionOrderIds(
  games: readonly Game[],
  scope: CollectionScope,
  bookshelfId: string,
  collectionPreferences: Record<string, CollectionPreference>,
  displayTitlePreference: DisplayTitlePreference,
  nowMs?: number
): string[] {
  const base = selectCollectionBaseGames(games, scope, bookshelfId);
  const pref = resolveActiveCollectionPreference(collectionPreferences, scope, bookshelfId);
  if (pref.sort === "manual") {
    return applyManualOrder(base, pref.gameOrderIds).map((g) => g.id);
  }
  return sortCollectionGames(base, pref, displayTitlePreference, nowMs).map((g) => g.id);
}

export function selectFilteredGames(
  collectionGames: readonly Game[],
  collectionBrowseIds: readonly string[] | null
): Game[] {
  if (!collectionBrowseIds) return collectionGames.slice();
  const allowed = new Set(collectionBrowseIds);
  return collectionGames.filter((game) => allowed.has(game.id));
}

export function selectLibraryCounts(games: readonly Game[]) {
  let total = 0;
  let active = 0;
  let done = 0;
  for (const game of games) {
    if (isVirtualWishlistGame(game)) continue;
    total += 1;
    if (game.status === "进行中") active += 1;
    else if (game.status === "已通关") done += 1;
  }
  return { total, active, done };
}

export function selectRecentGames(games: readonly Game[], limit = 3): Game[] {
  return games
    .filter((game) => Boolean(game.lastPlayedAt))
    .slice()
    .sort((a, b) => Date.parse(b.lastPlayedAt || "") - Date.parse(a.lastPlayedAt || ""))
    .slice(0, limit);
}

export function selectPopularTags(games: readonly Game[], limit = 8): string[] {
  const freq: Record<string, number> = {};
  for (const game of games) {
    if (isVirtualWishlistGame(game)) continue;
    for (const tag of game.tags ?? []) {
      if (tag) freq[tag] = (freq[tag] || 0) + 1;
    }
  }
  return Object.entries(freq)
    .sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]))
    .slice(0, limit)
    .map(([tag]) => tag);
}
