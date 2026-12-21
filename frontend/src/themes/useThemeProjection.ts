import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { normalizeApiError } from "../api/client";
import { collectionKey, directionAfterSortChange, pruneOrder, seedManualOrder } from "../domain/collectionOrder";
import { resolveDisplayTitle } from "../domain/displayTitle";
import { isVirtualWishlistGame } from "../domain/gameUtils";
import { selectGameHeroUrl, selectGameThumbUrl } from "../domain/mediaUrl";
import { isGameNsfw, resolveEffectiveNsfwMode } from "../domain/nsfw";
import { displayPlaySeconds } from "../domain/playTime";
import type { CollectionSort, Game } from "../domain/types";
import {
  resolveActiveCollectionPreference,
  selectCollectionBaseGames,
  selectCollectionGames,
  selectFilteredGames,
  selectFullCollectionOrderIds,
  selectLibraryCounts,
  selectPopularTags,
  selectRecentGames,
  useFilterStore
} from "../stores/filterStore";
import { useLibraryStore } from "../stores/libraryStore";
import { useSessionStore } from "../stores/sessionStore";
import { useUiStore } from "../stores/uiStore";
import { launchGameWithRecovery } from "../features/launch/launchGameWithRecovery";
import { runPortableExportWithFeedback, runPortableImportWithFeedback } from "../features/trash-backup/TrashModal";
import type { ThemeViewProps } from "./contract";

export interface ThemeHostActions {
  onLaunchGame?: (game: Game) => void;
  onAddGame?: () => void;
  onExportBackup?: () => void;
  onImportBackup?: () => void;
}

export function useThemeProjection({
  onLaunchGame,
  onAddGame,
  onExportBackup,
  onImportBackup
}: ThemeHostActions) {
  const games = useLibraryStore((s) => s.games);
  const bookshelves = useLibraryStore((s) => s.bookshelves);
  const collectionPreferences = useLibraryStore((s) => s.collectionPreferences);
  const setCollectionPreference = useLibraryStore((s) => s.setCollectionPreference);
  const reorderVisibleGamesInStore = useLibraryStore((s) => s.reorderVisibleGames);

  const viewMode = useFilterStore((s) => s.viewMode);
  const collectionScope = useFilterStore((s) => s.collectionScope);
  const collectionBookshelfId = useFilterStore((s) => s.collectionBookshelfId);
  const query = useFilterStore((s) => s.query);
  const statusFilter = useFilterStore((s) => s.statusFilter);
  const tagFilters = useFilterStore((s) => s.tagFilters);
  const selectedId = useFilterStore((s) => s.selectedId);
  const collectionBrowseIds = useFilterStore((s) => s.collectionBrowseIds);
  const displayTitlePreference = useFilterStore((s) => s.displayTitlePreference);

  const setViewMode = useFilterStore((s) => s.setViewMode);
  const selectCollectionScope = useFilterStore((s) => s.selectCollectionScope);
  const setQuery = useFilterStore((s) => s.setQuery);
  const setStatusFilter = useFilterStore((s) => s.setStatusFilter);
  const setTagFilter = useFilterStore((s) => s.setTagFilter);
  const setSelectedId = useFilterStore((s) => s.setSelectedId);
  const openCollectionGameInFilter = useFilterStore((s) => s.openCollectionGame);
  const clearCollectionFilters = useFilterStore((s) => s.clearCollectionFilters);
  const reconcileSelection = useFilterStore((s) => s.reconcileSelection);

  const activeSessions = useSessionStore((s) => s.activeSessions);

  const isCategoriesOpen = useUiStore((s) => s.isCategoriesOpen);
  const setIsCategoriesOpen = useUiStore((s) => s.setIsCategoriesOpen);
  const isInfoOpen = useUiStore((s) => s.isInfoOpen);
  const setIsInfoOpen = useUiStore((s) => s.setIsInfoOpen);
  const setIsThemeOpen = useUiStore((s) => s.setIsThemeOpen);
  const setIsImportMenuOpen = useUiStore((s) => s.setIsImportMenuOpen);
  const setIsCommandPaletteOpen = useUiStore((s) => s.setIsCommandPaletteOpen);
  const setIsStatsOpen = useUiStore((s) => s.setIsStatsOpen);
  const setIsDiscoverOpen = useUiStore((s) => s.setIsDiscoverOpen);
  const openContextMenuInStore = useUiStore((s) => s.openContextMenu);
  const pushErrorNotice = useUiStore((s) => s.pushErrorNotice);
  const privacy = useUiStore((s) => s.privacy);
  const bossPrivacyActive = useUiStore((s) => s.bossPrivacyActive);
  const hideNsfwGames = resolveEffectiveNsfwMode(privacy, bossPrivacyActive) === "hide-r18";

  const shelfRef = useRef<HTMLDivElement | null>(null);

  const gamesWithLiveSessions = useMemo(() => {
    const visibleSource = hideNsfwGames ? games.filter((game) => !isGameNsfw(game)) : games;
    if (!Object.keys(activeSessions).length) return visibleSource;
    return visibleSource.map((game) => {
      const live = activeSessions[game.id];
      return live
        ? {
            ...game,
            currentSessionId: live.sessionId,
            currentSessionStartedAt: live.startedAt,
            currentSessionObservedSeconds: live.observedSeconds,
            currentSessionObservedAt: live.observedAt,
            currentSessionMonitoringState: live.monitoringState
          }
        : game;
    });
  }, [games, activeSessions, hideNsfwGames]);

  const filterSnapshot = useMemo(
    () => ({
      collectionScope,
      collectionBookshelfId,
      query,
      statusFilter,
      tagFilters,
      displayTitlePreference
    }),
    [collectionScope, collectionBookshelfId, query, statusFilter, tagFilters, displayTitlePreference]
  );

  const collectionBaseGames = useMemo(
    () => selectCollectionBaseGames(gamesWithLiveSessions, collectionScope, collectionBookshelfId),
    [gamesWithLiveSessions, collectionScope, collectionBookshelfId]
  );

  const collectionGames = useMemo(
    () => selectCollectionGames(gamesWithLiveSessions, filterSnapshot, collectionPreferences),
    [gamesWithLiveSessions, filterSnapshot, collectionPreferences]
  );

  const filteredGames = useMemo(
    () => selectFilteredGames(collectionGames, collectionBrowseIds),
    [collectionGames, collectionBrowseIds]
  );

  useEffect(() => {
    const visible = viewMode === "collection" ? collectionGames : filteredGames;
    if (isInfoOpen && selectedId && gamesWithLiveSessions.some((g) => g.id === selectedId)) {
      return;
    }
    reconcileSelection(visible);
  }, [viewMode, collectionGames, filteredGames, isInfoOpen, selectedId, gamesWithLiveSessions, reconcileSelection]);

  const selected = useMemo(
    () => (selectedId ? gamesWithLiveSessions.find((g) => g.id === selectedId) ?? null : null),
    [gamesWithLiveSessions, selectedId]
  );

  const selectedImage = useMemo(() => selectGameHeroUrl(selected), [selected]);
  const [prevImage, setPrevImage] = useState<string | null>(null);
  const [fadingImage, setFadingImage] = useState<string | null>(null);

  useEffect(() => {
    if (selectedImage && selectedImage !== prevImage && prevImage !== null) {
      setFadingImage(prevImage);
      const timer = window.setTimeout(() => setFadingImage(null), 500);
      setPrevImage(selectedImage);
      return () => window.clearTimeout(timer);
    }
    setPrevImage(selectedImage);
  }, [selectedImage, prevImage]);

  // Warm local hero thumbnails for immediate neighbors (±2) during idle time so
  // stepping through the shelf paints immediately without bulk-preloading remote URLs.
  useEffect(() => {
    const visible = viewMode === "collection" ? collectionGames : filteredGames;
    if (!selected || visible.length <= 1 || typeof Image === "undefined") return;
    const idx = visible.findIndex((g) => g.id === selected.id);
    if (idx < 0) return;

    const neighborUrls: string[] = [];
    for (const offset of [-1, 1, -2, 2]) {
      const neighbor = visible[idx + offset];
      if (!neighbor) continue;
      const url = selectGameHeroUrl(neighbor);
      if (url.startsWith("/media/")) neighborUrls.push(url);
    }
    if (!neighborUrls.length) return;

    let cancelled = false;
    const preloaded: HTMLImageElement[] = [];
    const timer = window.setTimeout(() => {
      if (cancelled) return;
      for (const url of neighborUrls) {
        const img = new Image();
        img.decoding = "async";
        img.src = url;
        preloaded.push(img);
      }
    }, 60);

    return () => {
      cancelled = true;
      window.clearTimeout(timer);
      preloaded.length = 0;
    };
  }, [viewMode, collectionGames, filteredGames, selected]);

  const counts = useMemo(() => selectLibraryCounts(gamesWithLiveSessions), [gamesWithLiveSessions]);
  const recentGames = useMemo(() => selectRecentGames(gamesWithLiveSessions), [gamesWithLiveSessions]);
  const popularTags = useMemo(() => selectPopularTags(gamesWithLiveSessions), [gamesWithLiveSessions]);
  const totalSeconds = useMemo(
    () => gamesWithLiveSessions.reduce((sum, game) => sum + displayPlaySeconds(game), 0),
    [gamesWithLiveSessions]
  );

  const { libraryCount, wishlistCount, unfiledCount, shelfCounts } = useMemo(() => {
    let library = 0;
    let wishlist = 0;
    let unfiled = 0;
    const byShelf: Record<string, number> = {};
    for (const shelf of bookshelves) byShelf[shelf.id] = 0;
    for (const game of gamesWithLiveSessions) {
      const ids = game.bookshelfIds ?? [];
      for (const sid of ids) byShelf[sid] = (byShelf[sid] || 0) + 1;
      if (isVirtualWishlistGame(game)) {
        wishlist += 1;
      } else {
        library += 1;
        if (!ids.length) unfiled += 1;
      }
    }
    return { libraryCount: library, wishlistCount: wishlist, unfiledCount: unfiled, shelfCounts: byShelf };
  }, [gamesWithLiveSessions, bookshelves]);

  const activePref = resolveActiveCollectionPreference(
    collectionPreferences,
    collectionScope,
    collectionBookshelfId
  );

  const defaultLaunch = useCallback(
    async (game: Game) => {
      if (onLaunchGame) {
        onLaunchGame(game);
        return;
      }
      await launchGameWithRecovery(game);
    },
    [onLaunchGame]
  );

  const viewProps: ThemeViewProps = {
    query,
    setQuery,
    statusFilter,
    setStatusFilter,
    viewMode,
    setViewMode: (next) => {
      setIsCategoriesOpen(false);
      setViewMode(next);
    },
    bookshelves,
    gamesCount: libraryCount,
    wishlistCount,
    unfiledCount,
    shelfCounts,
    collectionScope,
    collectionBookshelfId,
    selectCollectionScope,
    collectionSort: activePref.sort,
    setCollectionSort: (nextSort: CollectionSort) => {
      const key = collectionKey(collectionScope, collectionBookshelfId);
      let nextGameOrderIds = activePref.gameOrderIds;
      if (nextSort === "manual") {
        const fullOrderIds = selectFullCollectionOrderIds(
          gamesWithLiveSessions,
          collectionScope,
          collectionBookshelfId,
          collectionPreferences,
          displayTitlePreference
        );
        const seeded = seedManualOrder(activePref, fullOrderIds);
        nextGameOrderIds = pruneOrder(seeded.gameOrderIds, fullOrderIds);
      }
      const nextPref = {
        ...activePref,
        sort: nextSort,
        direction: directionAfterSortChange(activePref, nextSort),
        gameOrderIds: nextGameOrderIds
      };
      void setCollectionPreference(key, nextPref).catch((error) => {
        pushErrorNotice({ title: "排序偏好未能保存", guidance: "请稍后重试。", details: normalizeApiError(error).message });
      });
    },
    collectionSortDirection: activePref.direction,
    toggleCollectionSortDirection: () => {
      const key = collectionKey(collectionScope, collectionBookshelfId);
      void setCollectionPreference(key, {
        ...activePref,
        direction: activePref.direction === "asc" ? "desc" : "asc"
      }).catch((error) => {
        pushErrorNotice({ title: "排序方向未能保存", guidance: "请稍后重试。", details: normalizeApiError(error).message });
      });
    },
    reorderVisibleGames: (visibleIdsAfter: string[]) => {
      const fullOrderIds = selectFullCollectionOrderIds(
        gamesWithLiveSessions,
        collectionScope,
        collectionBookshelfId,
        collectionPreferences,
        displayTitlePreference
      );
      void reorderVisibleGamesInStore(
        collectionScope,
        collectionBookshelfId,
        collectionGames.map((g) => g.id),
        visibleIdsAfter,
        fullOrderIds
      ).catch((error) => {
        pushErrorNotice({ title: "手动排序未能保存", guidance: "请稍后重试。", details: normalizeApiError(error).message });
      });
    },
    collectionBaseCount: collectionBaseGames.length,
    openCollectionGame: (gameId: string) => {
      setIsCategoriesOpen(false);
      openCollectionGameInFilter(gameId, collectionGames.map((g) => g.id));
    },
    clearCollectionFilters,
    isCategoriesOpen,
    setIsCategoriesOpen,
    setIsInfoOpen,
    setIsThemeOpen,
    openCommandPalette: () => setIsCommandPaletteOpen(true),
    openStats: () => setIsStatsOpen(true),
    openDiscover: () => setIsDiscoverOpen(true),
    tagFilter: tagFilters[0] || null,
    setTagFilter,
    shelfRef,
    selected,
    selectedImage,
    fadingImage,
    filteredGames,
    collectionGames,
    counts,
    totalSeconds,
    recentGames,
    popularTags,
    setSelectedId,
    displayTitleOf: (game: Game) => resolveDisplayTitle(game, displayTitlePreference),
    thumbUrlOf: (game: Game) => selectGameThumbUrl(game),
    heroUrlOf: (game: Game) => selectGameHeroUrl(game),
    playSecondsOf: (game: Game) => displayPlaySeconds(game),
    addGame: () => {
      if (onAddGame) onAddGame();
      else setIsImportMenuOpen(true);
    },
    launch: (game: Game) => {
      void defaultLaunch(game);
    },
    exportBackup: () => {
      if (onExportBackup) {
        onExportBackup();
        return;
      }
      void runPortableExportWithFeedback();
    },
    importBackup: () => {
      if (onImportBackup) {
        onImportBackup();
        return;
      }
      void runPortableImportWithFeedback();
    },
    openContextMenu: (event, game) => {
      event.preventDefault();
      openContextMenuInStore(game.id, event.clientX, event.clientY);
    }
  };

  return { viewProps, selected };
}
