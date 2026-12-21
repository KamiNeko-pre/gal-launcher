import { create } from "zustand";
import type {
  CollectionScope,
  DisplayTitlePreference,
  Game,
  GameStatus
} from "../domain/types";

export {
  resolveActiveCollectionPreference,
  selectCollectionBaseGames,
  selectCollectionGames,
  selectFilteredGames,
  selectFullCollectionOrderIds,
  selectLibraryCounts,
  selectPopularTags,
  selectRecentGames
} from "./filterSelectors";

export type ViewMode = "library" | "collection";

export interface FilterStoreState {
  viewMode: ViewMode;
  collectionScope: CollectionScope;
  collectionBookshelfId: string;
  query: string;
  statusFilter: GameStatus | "全部";
  tagFilters: string[];
  selectedId: string;
  collectionBrowseIds: string[] | null;
  displayTitlePreference: DisplayTitlePreference;

  setViewMode: (mode: ViewMode) => void;
  selectCollectionScope: (scope: CollectionScope, bookshelfId?: string) => void;
  setQuery: (query: string) => void;
  setStatusFilter: (status: GameStatus | "全部") => void;
  setTagFilter: (tag: string | null) => void;
  toggleTagFilter: (tag: string) => void;
  setSelectedId: (id: string) => void;
  openCollectionGame: (gameId: string, collectionGameIds: string[]) => void;
  clearCollectionFilters: () => void;
  setDisplayTitlePreference: (pref: DisplayTitlePreference) => void;
  reconcileSelection: (visibleGames: readonly Game[]) => void;
  reset: () => void;
}

const initialState = {
  viewMode: "library" as ViewMode,
  collectionScope: "all" as CollectionScope,
  collectionBookshelfId: "",
  query: "",
  statusFilter: "全部" as GameStatus | "全部",
  tagFilters: [] as string[],
  selectedId: "",
  collectionBrowseIds: null as string[] | null,
  displayTitlePreference: "chinese" as DisplayTitlePreference
};

export const useFilterStore = create<FilterStoreState>((set) => ({
  ...initialState,

  setViewMode(mode) {
    set({ viewMode: mode, collectionBrowseIds: null });
  },

  selectCollectionScope(scope, bookshelfId = "") {
    set({
      collectionScope: scope,
      collectionBookshelfId: scope === "shelf" ? bookshelfId : "",
      collectionBrowseIds: null,
      statusFilter: "全部",
      tagFilters: []
    });
  },

  setQuery(query) {
    set({ query });
  },

  setStatusFilter(statusFilter) {
    set({ statusFilter });
  },

  setTagFilter(tag) {
    set({ tagFilters: tag ? [tag] : [] });
  },

  toggleTagFilter(tag) {
    set((state) => ({
      tagFilters: state.tagFilters.includes(tag)
        ? state.tagFilters.filter((item) => item !== tag)
        : [...state.tagFilters, tag]
    }));
  },

  setSelectedId(selectedId) {
    set({ selectedId });
  },

  openCollectionGame(gameId, collectionGameIds) {
    if (!collectionGameIds.includes(gameId)) return;
    set({
      collectionBrowseIds: collectionGameIds.slice(),
      selectedId: gameId,
      viewMode: "library"
    });
  },

  clearCollectionFilters() {
    set({ query: "", statusFilter: "全部", tagFilters: [] });
  },

  setDisplayTitlePreference(displayTitlePreference) {
    set({ displayTitlePreference });
  },

  reconcileSelection(visibleGames) {
    set((state) => {
      if (!visibleGames.length) {
        return state.selectedId ? { selectedId: "" } : state;
      }
      if (visibleGames.some((game) => game.id === state.selectedId)) {
        return state;
      }
      return { selectedId: visibleGames[0].id };
    });
  },

  reset() {
    set({ ...initialState });
  }
}));
