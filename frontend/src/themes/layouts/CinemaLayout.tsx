import React from "react";
import {
  BarChart3,
  Compass,
  FolderKanban,
  Gamepad2,
  Home,
  Library,
  Play,
  Plus,
  SlidersHorizontal
} from "lucide-react";
import { titleInitial } from "../../domain/displayTitle";
import { isVirtualWishlistGame } from "../../domain/gameUtils";
import { isGameNsfw } from "../../domain/nsfw";
import { horizontalScrollAmount } from "../../domain/horizontalScroll";
import { formatPlayTime } from "../../domain/playTime";
import { useUiStore } from "../../stores/uiStore";
import type { ThemeViewProps } from "../contract";
import { HeroImageFallback, ThemeThumbImg, useGameHeroImage } from "../GameMediaFallback";
import { ThemeFilterControls } from "../ThemeFilterControls";
import { ThemeScopeSelect } from "../ThemeScopeSelect";
import { useManualReorder } from "../useManualReorder";
import { cinemaBackdropPosition } from "../useNaturalAspectRatio";
import { CinemaShelfScrollbar } from "./CinemaShelfScrollbar";

export function CinemaLayout({ view }: { view: ThemeViewProps }) {
  const {
    query,
    setQuery,
    statusFilter,
    setStatusFilter,
    viewMode,
    setViewMode,
    bookshelves,
    gamesCount,
    wishlistCount,
    unfiledCount,
    shelfCounts,
    collectionScope,
    collectionBookshelfId,
    selectCollectionScope,
    collectionSort,
    setCollectionSort,
    collectionSortDirection,
    toggleCollectionSortDirection,
    reorderVisibleGames,
    collectionBaseCount,
    openCollectionGame,
    clearCollectionFilters,
    isCategoriesOpen,
    setIsCategoriesOpen,
    setIsInfoOpen,
    setIsThemeOpen,
    openCommandPalette,
    openStats,
    openDiscover,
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
    setSelectedId,
    displayTitleOf,
    thumbUrlOf,
    addGame,
    launch,
    openContextMenu
  } = view;

  const reorder = useManualReorder({
    games: collectionGames,
    sort: collectionSort,
    reorder: reorderVisibleGames
  });
  const hero = useGameHeroImage(selected, selectedImage);

  return (
    <>
      <div
        className="backdrop"
        style={{
          backgroundImage: hero.resolvedSrc ? `url("${hero.resolvedSrc}")` : undefined,
          backgroundPosition: cinemaBackdropPosition(selected)
        }}
      />
      {fadingImage && <div className="backdrop fading" style={{ backgroundImage: `url("${fadingImage}")` }} />}
      <div className="backdrop-mask" />

      <aside className="rail">
        <div className="rail-logo">
          <Gamepad2 size={24} />
        </div>
        <button
          className={viewMode === "library" && statusFilter === "全部" ? "rail-button active" : "rail-button"}
          aria-label="主页"
          onClick={() => {
            setViewMode("library");
            setStatusFilter("全部");
          }}
        >
          <Home size={20} />
        </button>
        <button
          className={viewMode === "collection" ? "rail-button active" : "rail-button"}
          aria-label="书架"
          onClick={() => {
            setViewMode("collection");
            setStatusFilter("全部");
          }}
        >
          <Library size={20} />
        </button>
        <button
          className={isCategoriesOpen ? "rail-button active" : "rail-button"}
          aria-label="分类"
          onClick={() => setIsCategoriesOpen(true)}
        >
          <FolderKanban size={20} />
        </button>
        <button className="rail-button" aria-label="发现与跳转" title="发现与跳转" onClick={openDiscover}>
          <Compass size={19} />
        </button>
        <button className="rail-button" aria-label="游玩统计" title="游玩统计" onClick={openStats}>
          <BarChart3 size={19} />
        </button>
        <button className="rail-button" aria-label="主题设置" onClick={() => setIsThemeOpen(true)}>
          <SlidersHorizontal size={19} />
        </button>
        <button className="rail-button add" aria-label="添加游戏" onClick={addGame}>
          <Plus size={20} />
        </button>
      </aside>

      <main
        className="stage"
        style={viewMode !== "library" ? ({ gridTemplateRows: "auto minmax(0, 1fr)" } as React.CSSProperties) : undefined}
      >
        <header className="stage-top">
          <div className="stage-top-main">
            <div className="search-pill">
              <ThemeScopeSelect
                collectionScope={collectionScope}
                collectionBookshelfId={collectionBookshelfId}
                bookshelves={bookshelves}
                gamesCount={gamesCount}
                wishlistCount={wishlistCount}
                unfiledCount={unfiledCount}
                shelfCounts={shelfCounts}
                onSelectScope={selectCollectionScope}
              />
              <input
                data-search-input="true"
                value={query}
                onChange={(event) => setQuery(event.target.value)}
                placeholder="搜索标题、会社、标签"
              />
              <button
                type="button"
                className="kbd-trigger"
                aria-label="打开命令面板"
                title="全局命令面板 (Ctrl+K)"
                onClick={openCommandPalette}
              >
                Ctrl+K
              </button>
            </div>
            <div className="stage-stats">
              <span>{formatPlayTime(totalSeconds)}</span>
              <span>{counts.total} 部作品</span>
              <span>进行中 {counts.active}</span>
              <span>已通关 {counts.done}</span>
            </div>
          </div>
          {viewMode === "library" && recentGames.length > 0 && (
            <div className="stage-top-chips">
              <div className="recent-row">
                <span className="recent-label">继续游戏</span>
                {recentGames.map((g) => (
                  <button
                    key={g.id}
                    className="recent-chip"
                    onClick={() => {
                      setSelectedId(g.id);
                      setStatusFilter("全部");
                      setTagFilter(null);
                    }}
                  >
                    {displayTitleOf(g)}
                  </button>
                ))}
              </div>
            </div>
          )}
        </header>

        {viewMode === "collection" ? (
          <section className="collection-view" data-game-grid>
            <div className="collection-toolbar">
              <strong>书架 · {collectionGames.length} 部作品</strong>
              <ThemeFilterControls
                statusFilter={statusFilter}
                onStatusFilterChange={setStatusFilter}
                collectionSort={collectionSort}
                onCollectionSortChange={setCollectionSort}
                collectionSortDirection={collectionSortDirection}
                onToggleSortDirection={toggleCollectionSortDirection}
              />
            </div>
            <div className="collection-wall">
              {collectionGames.map((game) => {
                const posterImage = thumbUrlOf(game);
                const shownTitle = displayTitleOf(game);
                return (
                  <button
                    key={game.id}
                    className={reorder.classNameFor(game.id, "collection-poster-card")}
                    data-game-id={game.id} data-nsfw={isGameNsfw(game) ? "true" : undefined} data-manual-nsfw={game.nsfw === true ? "true" : undefined}
                    data-title-initial={titleInitial(shownTitle)}
                    aria-label={shownTitle}
                    {...reorder.cardProps(game.id)}
                    onContextMenu={(e) => openContextMenu(e, game)}
                    onClick={() => {
                      openCollectionGame(game.id);
                      setIsInfoOpen(false);
                    }}
                  >
                    <div className="collection-poster-art">
                      <ThemeThumbImg game={game} fallbackUrl={posterImage} iconSize={24} />
                      {(game.playCount ?? 0) > 0 && (
                        <span className="collection-badge">{Math.min(game.playCount ?? 0, 99)}</span>
                      )}
                    </div>
                    <div className="collection-poster-title">
                      <strong>{shownTitle}</strong>
                      <span>{game.developer || game.status || "未开始"}</span>
                    </div>
                  </button>
                );
              })}
              {collectionGames.length === 0 && (
                <div className="collection-empty">
                  <Library size={36} />
                  <strong>{collectionBaseCount === 0 ? "这层书架还没有游戏" : "没有符合筛选的作品"}</strong>
                  <span>{collectionBaseCount === 0 ? "回到书架总览添加已有游戏。" : "换个关键词或清除筛选后再试。"}</span>
                  {collectionBaseCount > 0 && (
                    <button className="collection-clear-filter" onClick={clearCollectionFilters}>
                      清除筛选
                    </button>
                  )}
                </div>
              )}
            </div>
          </section>
        ) : selected ? (
          <section className="feature">
            <div className="showcase-art">
              {hero.resolvedSrc && (
                <img
                  src={hero.resolvedSrc}
                  alt=""
                  aria-hidden="true"
                  data-hero-probe="true"
                  style={{ position: "absolute", width: 0, height: 0, opacity: 0, pointerEvents: "none" }}
                  onError={hero.onError}
                />
              )}
              {hero.allFailed ? (
                <HeroImageFallback gameId={selected.id} />
              ) : (
                !hero.resolvedSrc && <Gamepad2 size={72} />
              )}
              <div className="showcase-glow" />
              <div className="showcase-overlay">
                <p>{selected.developer || "Visual Novel"}</p>
                <h1>{displayTitleOf(selected)}</h1>
                <span>{selected.originalTitle || selected.releaseDate || "本地游戏"}</span>
              </div>
              <button
                className="floating-play"
                title={selected.archived ? "查看封存" : isVirtualWishlistGame(selected) ? "绑定启动文件" : undefined}
                onClick={() => {
                  if (selected.archived) {
                    setIsInfoOpen(true);
                  } else if (isVirtualWishlistGame(selected)) {
                    useUiStore.getState().openEditor(selected.id);
                  } else {
                    launch(selected);
                  }
                }}
              >
                <Play size={22} fill="currentColor" />
                {selected.archived ? "查看封存" : isVirtualWishlistGame(selected) ? "绑定文件" : "启动"}
              </button>
              <button className="floating-info" onClick={() => setIsInfoOpen(true)}>
                资料
              </button>
            </div>
          </section>
        ) : (
          <section className="empty-hero">
            <Library size={40} />
            <h1>把第一部作品放进来</h1>
            <button className="play-button" onClick={addGame}>
              <Plus size={20} />
              添加游戏
            </button>
          </section>
        )}

        {viewMode === "library" && (
          <section className="shelf">
            <div className="shelf-title">
              <span className="accent-dot" />
              <h2>{collectionScope === "wishlist" && statusFilter === "全部" ? "想玩清单" : statusFilter === "全部" ? "Galgame" : statusFilter}</h2>
              <span>{filteredGames.length} 部</span>
            </div>

            <div className="cover-row-shell">
              <div
                className="cover-row"
                ref={shelfRef}
                onWheel={(event) => {
                  const element = shelfRef.current;
                  if (!element) return;
                  const amount = horizontalScrollAmount(event, element.clientWidth);
                  if (!amount) return;
                  event.preventDefault();
                  element.scrollBy({ left: amount, behavior: "auto" });
                }}
              >
                {filteredGames.map((game, index) => {
                  const thumb = thumbUrlOf(game);
                  const shownTitle = displayTitleOf(game);
                  return (
                    <button
                      key={game.id}
                      className={`shelf-card ${index < 6 ? "shelf-card-enter" : ""} ${game.id === selected?.id ? "active" : ""}`}
                      data-game-id={game.id} data-nsfw={isGameNsfw(game) ? "true" : undefined} data-manual-nsfw={game.nsfw === true ? "true" : undefined}
                      style={index < 6 ? { animationDelay: `${index * 6}ms` } : undefined}
                      onClick={() => setSelectedId(game.id)}
                      onContextMenu={(e) => openContextMenu(e, game)}
                      aria-label={shownTitle}
                    >
                      <div className="shelf-cover">
                        <ThemeThumbImg
                          game={game}
                          fallbackUrl={thumb}
                          iconSize={30}
                          loading={index < 6 ? "eager" : "lazy"}
                        />
                        <span>{shownTitle}</span>
                      </div>
                    </button>
                  );
                })}
              </div>
              <CinemaShelfScrollbar scrollRef={shelfRef} itemCount={filteredGames.length} />
            </div>
          </section>
        )}
      </main>
    </>
  );
}
