import type React from "react";
import type {
  Bookshelf,
  CollectionScope,
  CollectionSort,
  CollectionSortDirection,
  Game,
  GameStatus
} from "../domain/types";
import type { ViewMode } from "../stores/filterStore";

/**
 * Frozen narrow view contract shared by all 6 presentation themes.
 * Layouts must depend ONLY on this contract and never import stores or God Objects.
 */
export interface ThemeViewProps {
  query: string;
  setQuery: (query: string) => void;
  statusFilter: GameStatus | "全部";
  setStatusFilter: (status: GameStatus | "全部") => void;
  viewMode: ViewMode;
  setViewMode: (mode: ViewMode) => void;

  bookshelves: readonly Bookshelf[];
  gamesCount: number;
  wishlistCount: number;
  unfiledCount: number;
  shelfCounts: Readonly<Record<string, number>>;
  collectionScope: CollectionScope;
  collectionBookshelfId: string;
  selectCollectionScope: (scope: CollectionScope, bookshelfId?: string) => void;

  collectionSort: CollectionSort;
  setCollectionSort: (sort: CollectionSort) => void;
  collectionSortDirection: CollectionSortDirection;
  toggleCollectionSortDirection: () => void;
  reorderVisibleGames: (visibleIdsAfter: string[]) => void;
  collectionBaseCount: number;
  openCollectionGame: (gameId: string) => void;
  clearCollectionFilters: () => void;

  isCategoriesOpen: boolean;
  setIsCategoriesOpen: (open: boolean) => void;
  setIsInfoOpen: (open: boolean) => void;
  setIsThemeOpen: (open: boolean) => void;
  openCommandPalette: () => void;
  openStats: () => void;
  openDiscover: () => void;

  tagFilter: string | null;
  setTagFilter: (tag: string | null) => void;

  shelfRef: React.RefObject<HTMLDivElement | null>;
  selected: Game | null;
  selectedImage: string;
  fadingImage: string | null;
  filteredGames: readonly Game[];
  collectionGames: readonly Game[];
  counts: { total: number; active: number; done: number };
  totalSeconds: number;
  recentGames: readonly Game[];
  popularTags: readonly string[];

  setSelectedId: (id: string) => void;
  displayTitleOf: (game: Game) => string;
  thumbUrlOf: (game: Game) => string;
  heroUrlOf: (game: Game) => string;
  playSecondsOf: (game: Game) => number;

  addGame: () => void;
  launch: (game: Game) => void;
  exportBackup: () => void;
  importBackup: () => void;
  openContextMenu: (event: React.MouseEvent, game: Game) => void;
}
