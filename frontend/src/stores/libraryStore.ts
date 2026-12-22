import { create } from "zustand";
import { getLauncherApi, normalizeApiError, type LauncherAPI } from "../api/client";
import { collectionKey, mergeVisibleOrder, pruneOrder, seedManualOrder } from "../domain/collectionOrder";
import type {
  Bookshelf,
  CollectionPreference,
  CollectionScope,
  Game,
  GamePatch,
  InstallStatusUpdate,
  LibraryBlockedState,
  RecentlyRemovedEntry,
  RecoveredSession,
  RestoreGamesResult,
  SoftDeleteResult
} from "../domain/types";
import { indexGames, normalizeLoadedLibrary, replaceGameInList, rollbackFailedPatch, stripPatchMeta } from "./libraryHelpers";

export interface HydrateResult {
  blocked: LibraryBlockedState | null;
  recoveredSessions: RecoveredSession[];
}

export interface LibraryStoreState {
  games: Game[];
  gamesById: Record<string, Game>;
  bookshelves: Bookshelf[];
  collectionPreferences: Record<string, CollectionPreference>;
  recentlyRemoved: RecentlyRemovedEntry[];
  installStatusByGameId: Record<string, InstallStatusUpdate>;
  hydrated: boolean;
  loading: boolean;
  blocked: LibraryBlockedState | null;

  hydrate: (api?: LauncherAPI) => Promise<HydrateResult>;
  patchGame: (id: string, patch: GamePatch, api?: LauncherAPI) => Promise<Game>;
  applyAuthoritativeGame: (game: Game) => void;
  applyInstallStatusBatch: (updates: InstallStatusUpdate[]) => void;
  setCollectionPreference: (key: string, pref: CollectionPreference, api?: LauncherAPI) => Promise<void>;
  reorderVisibleGames: (
    scope: CollectionScope,
    bookshelfId: string,
    visibleIdsBefore: string[],
    visibleIdsAfter: string[],
    fullCollectionOrderIds: string[],
    api?: LauncherAPI
  ) => Promise<void>;
  createBookshelf: (name: string, api?: LauncherAPI) => Promise<Bookshelf>;
  renameBookshelf: (id: string, name: string, api?: LauncherAPI) => Promise<Bookshelf>;
  reorderBookshelves: (orderedIds: string[], api?: LauncherAPI) => Promise<void>;
  deleteBookshelf: (id: string, api?: LauncherAPI) => Promise<void>;
  assignBookshelves: (gameIds: string[], bookshelfIds: string[], api?: LauncherAPI) => Promise<void>;
  removeGamesFromBookshelf: (gameIds: string[], bookshelfId: string, api?: LauncherAPI) => Promise<void>;
  softDeleteGames: (ids: string[], reason?: string, api?: LauncherAPI) => Promise<SoftDeleteResult>;
  restoreGames: (ids?: string[], api?: LauncherAPI) => Promise<RestoreGamesResult>;
  reset: () => void;
}

const initialState = {
  games: [] as Game[],
  gamesById: {} as Record<string, Game>,
  bookshelves: [] as Bookshelf[],
  collectionPreferences: {} as Record<string, CollectionPreference>,
  recentlyRemoved: [] as RecentlyRemovedEntry[],
  installStatusByGameId: {} as Record<string, InstallStatusUpdate>,
  hydrated: false,
  loading: false,
  blocked: null as LibraryBlockedState | null
};

export const useLibraryStore = create<LibraryStoreState>((set, get) => ({
  ...initialState,

  async hydrate(api = getLauncherApi()) {
    set({ loading: true });
    try {
      const { blocked, snapshot } = normalizeLoadedLibrary(await api.library.loadLibraryDocument());
      if (blocked || !snapshot) {
        set({ ...initialState, hydrated: true, loading: false, blocked });
        return { blocked, recoveredSessions: [] };
      }
      const { recoveredSessions, ...rest } = snapshot;
      set({ ...rest, hydrated: true, loading: false, blocked: null });
      return { blocked: null, recoveredSessions };
    } catch (error) {
      const normalized = normalizeApiError(error, "读取游戏库失败");
      set({
        loading: false,
        hydrated: true,
        blocked: {
          code: normalized.code,
          kind: normalized.kind || "connection-failed",
          message: normalized.message,
          path: normalized.path
        }
      });
      throw normalized;
    }
  },

  async patchGame(id, patch, api = getLauncherApi()) {
    const previous = get().gamesById[id];
    if (!previous) throw normalizeApiError(new Error(`找不到游戏: ${id}`));
    const patchFields = stripPatchMeta(patch);
    const optimistic: Game = { ...previous, ...patchFields };
    set((s) => ({ games: replaceGameInList(s.games, optimistic), gamesById: { ...s.gamesById, [id]: optimistic } }));
    try {
      const authoritative = await api.library.patchGame(id, patch);
      set((s) => ({ games: replaceGameInList(s.games, authoritative), gamesById: { ...s.gamesById, [id]: authoritative } }));
      return authoritative;
    } catch (error) {
      set((s) => {
        const current = s.gamesById[id] ?? previous;
        const rolledBack = rollbackFailedPatch(current, previous, optimistic, patchFields);
        return { games: replaceGameInList(s.games, rolledBack), gamesById: { ...s.gamesById, [id]: rolledBack } };
      });
      throw normalizeApiError(error, "保存游戏修改失败");
    }
  },

  applyAuthoritativeGame(game) {
    if (!game?.id) return;
    set((s) => ({ games: replaceGameInList(s.games, game), gamesById: { ...s.gamesById, [game.id]: game } }));
  },

  applyInstallStatusBatch(updates) {
    if (!Array.isArray(updates) || !updates.length) return;
    set((s) => {
      const next = { ...s.installStatusByGameId };
      for (const item of updates) if (item?.gameId) next[item.gameId] = item;
      return { installStatusByGameId: next };
    });
  },

  async setCollectionPreference(key, preference, api = getLauncherApi()) {
    const previous = get().collectionPreferences[key];
    set((s) => ({ collectionPreferences: { ...s.collectionPreferences, [key]: preference } }));
    try {
      await api.library.setCollectionPreference(key, preference);
    } catch (error) {
      set((s) => {
        const next = { ...s.collectionPreferences };
        if (previous) next[key] = previous;
        else delete next[key];
        return { collectionPreferences: next };
      });
      throw normalizeApiError(error, "保存排序偏好失败");
    }
  },

  async reorderVisibleGames(scope, bookshelfId, visibleIdsBefore, visibleIdsAfter, fullCollectionOrderIds, api = getLauncherApi()) {
    if (!visibleIdsAfter.length) return;
    const key = collectionKey(scope, bookshelfId);
    const currentPref = get().collectionPreferences[key] ?? { sort: "lastPlayed", direction: "desc", gameOrderIds: [] };
    const seeded = seedManualOrder(currentPref, fullCollectionOrderIds);
    const mergedOrder = mergeVisibleOrder(seeded.gameOrderIds, visibleIdsBefore, visibleIdsAfter);
    await get().setCollectionPreference(
      key,
      { ...seeded, sort: "manual", gameOrderIds: pruneOrder(mergedOrder, fullCollectionOrderIds) },
      api
    );
  },

  async createBookshelf(name, api = getLauncherApi()) {
    const shelf = await api.library.createBookshelf(name);
    set((s) => ({ bookshelves: [...s.bookshelves, shelf] }));
    return shelf;
  },

  async renameBookshelf(id, name, api = getLauncherApi()) {
    const updated = await api.library.renameBookshelf(id, name);
    set((s) => ({ bookshelves: s.bookshelves.map((item) => (item.id === id ? updated : item)) }));
    return updated;
  },

  async reorderBookshelves(orderedIds, api = getLauncherApi()) {
    set({ bookshelves: await api.library.reorderBookshelves(orderedIds) });
  },

  async deleteBookshelf(id, api = getLauncherApi()) {
    await api.library.deleteBookshelf(id);
    set((s) => {
      const nextGames = s.games.map((g) =>
        g.bookshelfIds?.includes(id) ? { ...g, bookshelfIds: g.bookshelfIds.filter((sid) => sid !== id) } : g
      );
      const nextPrefs = { ...s.collectionPreferences };
      delete nextPrefs[`shelf:${id}`];
      return {
        bookshelves: s.bookshelves.filter((item) => item.id !== id),
        games: nextGames,
        gamesById: indexGames(nextGames),
        collectionPreferences: nextPrefs
      };
    });
  },

  async assignBookshelves(gameIds, bookshelfIds, api = getLauncherApi()) {
    const updated = await api.library.assignBookshelves(gameIds, bookshelfIds);
    for (const game of updated) get().applyAuthoritativeGame(game);
  },

  async removeGamesFromBookshelf(gameIds, bookshelfId, api = getLauncherApi()) {
    const updated = await api.library.removeGamesFromBookshelf(gameIds, bookshelfId);
    for (const game of updated) get().applyAuthoritativeGame(game);
  },

  async softDeleteGames(ids, reason, api = getLauncherApi()) {
    const result = await api.backup.softDeleteGames(ids, reason);
    const removedIds = new Set(result.removed.map((entry) => entry.game.id));
    set((s) => {
      const games = s.games.filter((g) => !removedIds.has(g.id));
      return { games, gamesById: indexGames(games), recentlyRemoved: result.recentlyRemoved };
    });
    return result;
  },

  async restoreGames(ids, api = getLauncherApi()) {
    const result = await api.backup.restoreGames(ids);
    set((s) => {
      let games = s.games.slice();
      for (const restored of result.restored) games = replaceGameInList(games, restored);
      return { games, gamesById: indexGames(games), recentlyRemoved: result.recentlyRemoved };
    });
    return result;
  },

  reset() {
    set({ ...initialState });
  }
}));
