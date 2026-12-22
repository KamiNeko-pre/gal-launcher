import type React from "react";
import { isVirtualWishlistGame } from "../../domain/gameUtils";
import { isGameNsfw } from "../../domain/nsfw";
import { formatPlayTime } from "../../domain/playTime";
import { useUiStore } from "../../stores/uiStore";
import type { ThemeViewProps } from "../contract";
import { HeroImageFallback, useGameHeroImage } from "../GameMediaFallback";
import { ThemeFilterControls } from "../ThemeFilterControls";
import { ThemeScopeSelect } from "../ThemeScopeSelect";
import { useManualReorder } from "../useManualReorder";
import { useNaturalAspectRatio } from "../useNaturalAspectRatio";

export function AtelierLayout({ view }: { view: ThemeViewProps }) {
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
    isCategoriesOpen,
    setIsCategoriesOpen,
    setIsInfoOpen,
    setIsThemeOpen,
    openCommandPalette,
    openStats,
    openDiscover,
    tagFilter,
    selected,
    selectedImage,
    filteredGames,
    collectionGames,
    openCollectionGame,
    clearCollectionFilters,
    counts,
    totalSeconds,
    setSelectedId,
    displayTitleOf,
    thumbUrlOf,
    playSecondsOf,
    addGame,
    launch,
    openContextMenu,
    shelfRef
  } = view;

  const reorder = useManualReorder({
    games: collectionGames,
    sort: collectionSort,
    reorder: reorderVisibleGames
  });
  const hero = useGameHeroImage(selected, selectedImage);
  const heroFrame = useNaturalAspectRatio(hero.resolvedSrc, selected);

  const list = viewMode === "collection" ? collectionGames : filteredGames;
  const no = selected ? Math.max(1, list.findIndex((g) => g.id === selected.id) + 1) : 0;
  const lastPlayed = selected?.lastPlayedAt ? new Date(selected.lastPlayedAt) : null;
  const lastPlayedValid = lastPlayed && Number.isFinite(lastPlayed.getTime()) ? lastPlayed : null;

  const allOn = viewMode === "library" && statusFilter === "全部";
  const favOn = viewMode === "collection";

  return (
    <div className="at-root">
      <div className="desk" />

      <div className="clipbar">
        <div className="logo">
          <span className="stamp">GAL</span>
          <strong>atelier</strong>
          <em>～ 我的视觉小说手账</em>
        </div>
        <div className="search">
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
            aria-label="搜索游戏"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="搜索标题、会社、标签"
          />
          <button type="button" className="kbd-trigger" aria-label="打开命令面板" title="全局命令面板 (Ctrl+K)" onClick={openCommandPalette}>
            Ctrl+K
          </button>
        </div>
        <div className="clips">
          <button
            className={`clip ${allOn ? "on" : ""}`}
            title="主页"
            onClick={() => {
              setViewMode("library");
              setStatusFilter("全部");
            }}
          >
            <span>主页</span>
          </button>
          <button
            className={`clip ${favOn ? "on" : ""}`}
            title="书架"
            onClick={() => {
              setViewMode("collection");
              setStatusFilter("全部");
            }}
          >
            <span>书架</span>
          </button>
          <button
            className={`clip ${isCategoriesOpen ? "on" : ""}`}
            aria-label="分类"
            onClick={() => setIsCategoriesOpen(true)}
          >
            <span>分类</span>
          </button>
          <button className="clip" title="发现与跳转" onClick={openDiscover}>
            <span>发现</span>
          </button>
          <button className="clip" title="游玩统计" onClick={openStats}>
            <span>统计</span>
          </button>
          <button className="clip" title="主题设置" onClick={() => setIsThemeOpen(true)}>
            <span>主题</span>
          </button>
        </div>
      </div>

      {viewMode === "collection" ? (
        <main className="board catalog-board" data-game-grid>
          <div className="cat-head">
            <div className="cat-head-title">
              <h2>我的相册</h2>
              <span>{collectionGames.length} 张</span>
            </div>
            <ThemeFilterControls
              statusFilter={statusFilter}
              onStatusFilterChange={setStatusFilter}
              collectionSort={collectionSort}
              onCollectionSortChange={setCollectionSort}
              collectionSortDirection={collectionSortDirection}
              onToggleSortDirection={toggleCollectionSortDirection}
            />
          </div>
          {collectionGames.length > 0 ? (
            <div className="cat-grid">
              {collectionGames.map((game, i) => {
                const poster = thumbUrlOf(game);
                return (
                  <button
                    key={game.id}
                    className={reorder.classNameFor(game.id, `cat-card ${game.id === selected?.id ? "on" : ""}`)}
                    data-game-id={game.id} data-nsfw={isGameNsfw(game) ? "true" : undefined} data-manual-nsfw={game.nsfw === true ? "true" : undefined}
                    {...reorder.cardProps(game.id)}
                    style={{ "--r": `${((i % 5) - 2) * 1.6}deg` } as React.CSSProperties}
                    onClick={() => openCollectionGame(game.id)}
                    onContextMenu={(e) => openContextMenu(e, game)}
                  >
                    <div className="cat-ph" style={poster ? { backgroundImage: `url("${poster}")` } : undefined}>
                      {!poster && <div className="cat-empty">no photo</div>}
                    </div>
                    <span>{displayTitleOf(game)}</span>
                  </button>
                );
              })}
            </div>
          ) : (
            <div className="cat-empty-state">
              <span>相册里还没有照片</span>
              {(query || statusFilter !== "全部" || tagFilter) && (
                <button type="button" className="collection-clear-filter" onClick={clearCollectionFilters}>
                  清除筛选
                </button>
              )}
            </div>
          )}
        </main>
      ) : selected ? (
        <main className="board">
          <div className="polaroid-stage">
            <article className="hero-polaroid" style={{ "--rot": "-1.5deg" } as React.CSSProperties}>
            <div className="washi top" />
            <div className="ph-slot">
              <div
                className={hero.resolvedSrc ? "ph has-image" : "ph is-empty"}
                style={hero.resolvedSrc ? heroFrame.ratioStyle : undefined}
              >
                {hero.resolvedSrc ? (
                  <img
                    ref={heroFrame.imgRef}
                    className="ph-img"
                    src={hero.resolvedSrc}
                    style={heroFrame.imgStyle}
                    alt=""
                    loading="eager"
                    fetchPriority="high"
                    draggable={false}
                    decoding="async"
                    onLoad={heroFrame.onLoad}
                    onError={hero.onError}
                  />
                ) : hero.allFailed ? (
                  <HeroImageFallback gameId={selected.id} />
                ) : (
                  <div className="ph-empty">no photo</div>
                )}
              </div>
            </div>
            <div className="hand">
              <span className="num">
                No.{String(no).padStart(3, "0")} ・ {selected.developer || "—"} ・ {selected.releaseDate || "—"}
              </span>
              <h1>{displayTitleOf(selected)}</h1>
              {selected.originalTitle && <p className="kana">{selected.originalTitle}</p>}
              <p className="memo">{selected.description || "还没有写下感想，点开资料卡补全这部作品 ♡"}</p>
              <div className="rate">
                <em>
                  {selected.status || "未开始"} ・ {formatPlayTime(playSecondsOf(selected))}
                </em>
              </div>
            </div>
            <div className="desk-actions">
              <button
                className="play-stamp"
                title={selected.archived ? "查看封存" : isVirtualWishlistGame(selected) ? "绑定启动文件" : "启动游戏"}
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
                <span className="ink" />
                <span className="pt">
                  {selected.archived ? "INFO" : isVirtualWishlistGame(selected) ? "BIND" : "▶ PLAY"}
                </span>
                <span className="ps">
                  {selected.archived ? "查 看 封 存" : isVirtualWishlistGame(selected) ? "绑 定 文 件" : "点 此 开 始"}
                </span>
              </button>
              <button className="add-pin" title="添加游戏" onClick={addGame}>
                <b>+</b>
                <span>
                  夹一张
                  <br />
                  新照片
                </span>
              </button>
            </div>
          </article>
          </div>

          <div className="desk-notes">
            <aside className="note ynote" style={{ "--rot": "3deg" } as React.CSSProperties}>
              <strong>上次游玩</strong>
              <p>
                {lastPlayedValid
                  ? `${lastPlayedValid.getFullYear()}.${String(lastPlayedValid.getMonth() + 1).padStart(2, "0")}.${String(lastPlayedValid.getDate()).padStart(2, "0")}`
                  : "尚未游玩"}
              </p>
              <em>启动 {selected.playCount ?? 0} 次</em>
            </aside>

            <button
              className="note info-note"
              style={{ "--rot": "-2.4deg" } as React.CSSProperties}
              title="资料"
              onClick={() => setIsInfoOpen(true)}
            >
              <strong>翻看资料 →</strong>
              <p>
                会社・发售日
                <br />
                标签・简介
              </p>
              <em>INFO</em>
            </button>

            <aside className="ticket" style={{ "--rot": "1.6deg" } as React.CSSProperties}>
              <span>READING LOG</span>
              <div className="trow">
                <b>{formatPlayTime(totalSeconds)}</b>
                <i>累计</i>
              </div>
              <div className="trow">
                <b>{counts.total}</b>
                <i>收录</i>
              </div>
              <div className="trow">
                <b>
                  {counts.active} / {counts.done}
                </b>
                <i>进行 / 通关</i>
              </div>
            </aside>
          </div>
        </main>
      ) : (
        <main className="board">
          <article className="hero-polaroid empty" style={{ "--rot": "-1.5deg" } as React.CSSProperties}>
            <div className="hand">
              <h1>相册还是空的</h1>
              <p className="memo">夹一张新照片，开始你的视觉小说手账 ♡</p>
            </div>
            <button className="play-stamp" title="添加游戏" onClick={addGame}>
              <span className="ink" />
              <span className="pt">+ ADD</span>
              <span className="ps">收 录 第 一 部</span>
            </button>
          </article>
        </main>
      )}

      <footer className="album">
        <span className="album-l">— 我的相册 ・ {list.length} 张 —</span>
        <div
          className="scatter"
          ref={shelfRef}
          onWheel={(event) => {
            const element = shelfRef.current;
            if (!element) return;
            element.scrollLeft += event.deltaY || event.deltaX;
          }}
        >
          {list.map((game, i) => {
            const poster = thumbUrlOf(game);
            return (
              <button
                key={game.id}
                className={`snap ${game.id === selected?.id ? "on" : ""}`}
                data-game-id={game.id} data-nsfw={isGameNsfw(game) ? "true" : undefined} data-manual-nsfw={game.nsfw === true ? "true" : undefined}
                style={{ "--r": `${((i % 5) - 2) * 2}deg` } as React.CSSProperties}
                onClick={() => {
                  if (viewMode === "collection") openCollectionGame(game.id);
                  else setSelectedId(game.id);
                }}
                onContextMenu={(e) => openContextMenu(e, game)}
              >
                <div className="s-ph" style={poster ? { backgroundImage: `url("${poster}")` } : undefined} />
                <span>{displayTitleOf(game)}</span>
              </button>
            );
          })}
          {list.length === 0 && <span className="scatter-empty">还没有照片</span>}
        </div>
      </footer>
    </div>
  );
}
