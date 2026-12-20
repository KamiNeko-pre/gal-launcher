import type {
  Game,
  GamePatch,
  LibraryBlockedState,
  LibraryLoadResult
} from "../domain/types";

export function indexGames(games: readonly Game[]): Record<string, Game> {
  const map: Record<string, Game> = {};
  for (const game of games) {
    if (game?.id) map[game.id] = game;
  }
  return map;
}

export function replaceGameInList(games: readonly Game[], updated: Game): Game[] {
  const exists = games.some((item) => item.id === updated.id);
  if (!exists) return [...games, updated];
  return games.map((item) => (item.id === updated.id ? updated : item));
}

export function stripPatchMeta(patch: GamePatch): Partial<Game> {
  const { mode: _mode, ...fields } = patch;
  return fields;
}

/**
 * Rolls back only the fields owned by a failed patch whose values in `current`
 * still match `optimistic`, preserving concurrent updates to other fields.
 */
export function rollbackFailedPatch(
  current: Game,
  previous: Game,
  optimistic: Game,
  patchFields: Partial<Game>
): Game {
  const restored: Game = { ...current };
  const currentRecord = restored as unknown as Record<string, unknown>;
  const previousRecord = previous as unknown as Record<string, unknown>;
  const optimisticRecord = optimistic as unknown as Record<string, unknown>;

  for (const key of Object.keys(patchFields)) {
    if (Object.is(currentRecord[key], optimisticRecord[key])) {
      if (key in previousRecord) {
        currentRecord[key] = previousRecord[key];
      } else {
        delete currentRecord[key];
      }
    }
  }
  return restored;
}

export function normalizeLoadedLibrary(loaded: LibraryLoadResult) {
  if (loaded.state === "blocked") {
    const blocked: LibraryBlockedState = {
      code: loaded.code,
      kind: loaded.kind || "unreadable",
      message: loaded.message || "无法读取游戏库",
      path: loaded.path || ""
    };
    return { blocked, snapshot: null };
  }
  const games = Array.isArray(loaded.games) ? loaded.games : [];
  return {
    blocked: null,
    snapshot: {
      games,
      gamesById: indexGames(games),
      bookshelves: Array.isArray(loaded.bookshelves) ? loaded.bookshelves : [],
      collectionPreferences: loaded.collectionPreferences ?? {},
      recentlyRemoved: Array.isArray(loaded.recentlyRemoved) ? loaded.recentlyRemoved : [],
      recoveredSessions: Array.isArray(loaded.recoveredSessions) ? loaded.recoveredSessions : []
    }
  };
}
