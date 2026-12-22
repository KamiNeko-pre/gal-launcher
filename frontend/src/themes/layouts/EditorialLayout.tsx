import { useRef, useState } from "react";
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

export function EditorialLayout({ view }: { view: ThemeViewProps }) {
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
    setTagFilter,
    selected,
    selectedImage,
    filteredGames,
    collectionGames,
    openCollectionGame,
    clearCollectionFilters,
    counts,
    totalSeconds,
    recentGames,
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

  const lastFlipAt = useRef(-Infinity);
  const [turning, setTurning] = useState<{ dir: "prev" | "next"; targetId: string } | null>(null);

  const list = viewMode === "collection" ? collectionGames : filteredGames;
  const folio = selected ? Math.max(1, list.findIndex((g) => g.id === selected.id) + 1) : 0;
  const progressTag = selected?.status || "未开始";

  function flip(dir: "prev" | "next") {
    if (!list.length) return;
    const idx = selected ? list.findIndex((g) => g.id === selected.id) : 0;
    const target =
      dir === "prev"
        ? list[(idx - 1 + list.length) % list.length]
        : list[(idx + 1) % list.length];
    if (!target || target.id === selected?.id) return;
    const now = performance.now();
    const quickBrowse = now - lastFlipAt.current < 260;
    lastFlipAt.current = now;
    const reducedMotion = window.matchMedia?.("(prefers-reduced-motion: reduce)")?.matches;
    setTurning(quickBrowse || reducedMotion ? null : { dir, targetId: target.id });
    if (viewMode === "collection") openCollectionGame(target.id);
    else setSelectedId(target.id);
  }

  function finishFlip() {
    setTurning(null);
  }

  return (
    <div className="ed-root">
      <div className="paper" />

      <header className="masthead">
        <div className="brand">
          <div className="mark">G/L</div>
          <div className="info">
            <strong>GAL ATELIER</strong>
            <em>Library . {counts.total} works</em>
          </div>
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
          <input data-search-input="true" value={query} onChange={(e) => setQuery(e.target.value)} placeholder="搜索标题、会社、标签" />
          <button type="button" className="kbd kbd-trigger" aria-label="打开命令面板" title="全局命令面板 (Ctrl+K)" onClick={openCommandPalette}>Ctrl+K</button>
        </div>

        <nav className="toolbar" aria-label="功能">
          <button
            className={`tool ${viewMode === "library" && statusFilter === "全部" ? "on" : ""}`}
            title="主页"
            onClick={() => {
              setViewMode("library");
              setStatusFilter("全部");
            }}
          >
            <b>主</b>
            <span>主页</span>
          </button>
          <button
            className={`tool ${viewMode === "collection" ? "on" : ""}`}
            title="书架"
            onClick={() => {
              setViewMode("collection");
              setStatusFilter("全部");
            }}
          >
            <b>柜</b>
            <span>书架</span>
          </button>
          <button
            className={`tool ${isCategoriesOpen ? "on" : ""}`}
            title="分类"
            onClick={() => setIsCategoriesOpen(true)}
          >
            <b>类</b>
            <span>分类</span>
          </button>
          <button className="tool" title="发现与跳转" onClick={openDiscover}>
            <b>探</b>
            <span>发现</span>
          </button>
          <button className="tool" title="游玩统计" onClick={openStats}>
            <b>计</b>
            <span>统计</span>
          </button>
          <span className="tsep" />
          <button className="tool" title="主题设置" onClick={() => setIsThemeOpen(true)}>
            <b>&#9728;</b>
            <span>主题</span>
          </button>
          <button className="tool add" title="添加游戏" onClick={addGame}>
            <b>+</b>
            <span>收录</span>
          </button>
        </nav>
      </header>

      <div className="ribbon">
        <div className="circ">
          <span className="ci">
            <b>{formatPlayTime(totalSeconds)}</b>累计阅读
          </span>
          <span className="ci">
            <b>{counts.total}</b>收录
          </span>
          <span className="ci">
            <b>{counts.active}</b>连载中
          </span>
          <span className="ci">
            <b>{counts.done}</b>已完结
          </span>
        </div>
        {recentGames.length > 0 && (
          <div className="resume">
            <span className="rl">续读</span>
            {recentGames.map((g) => (
              <button
                key={g.id}
                className={`rchip ${g.id === selected?.id ? "on" : ""}`}
                onClick={() => {
                  setSelectedId(g.id);
                  setViewMode("library");
                  setStatusFilter("全部");
                  setTagFilter(null);
                }}
              >
                {displayTitleOf(g)}
              </button>
            ))}
          </div>
        )}
      </div>

      {viewMode === "collection" ? (
        <main className="catalog" data-game-grid>
          <div className="cat-head">
            <div className="cat-head-title">
              <h2>收藏柜</h2>
              <span>{collectionGames.length} 部</span>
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
              {collectionGames.map((game) => {
                const poster = thumbUrlOf(game);
                return (
                  <button
                    key={game.id}
                    className={reorder.classNameFor(game.id, `cat-card ${game.id === selected?.id ? "on" : ""}`)}
                    data-game-id={game.id} data-nsfw={isGameNsfw(game) ? "true" : undefined} data-manual-nsfw={game.nsfw === true ? "true" : undefined}
                    {...reorder.cardProps(game.id)}
                    onClick={() => openCollectionGame(game.id)}
                    onContextMenu={(e) => openContextMenu(e, game)}
                  >
                    <div className="cat-art" style={poster ? { backgroundImage: `url("${poster}")` } : undefined}>
                      {!poster && <div className="cat-empty">NO IMAGE</div>}
                    </div>
                    <div className="cat-info">
                      <strong>{displayTitleOf(game)}</strong>
                      <em>{game.developer || game.status || "未开始"}</em>
                    </div>
                  </button>
                );
              })}
            </div>
          ) : (
            <div className="cat-empty-state">
              <span>暂无匹配作品</span>
              {(query || statusFilter !== "全部" || tagFilter) && (
                <button type="button" className="collection-clear-filter" onClick={clearCollectionFilters}>
                  清除筛选
                </button>
              )}
            </div>
          )}
        </main>
      ) : selected ? (
        <main className={`spread ${turning ? `turn-${turning.dir}` : ""}`}>
          <div className="binding" />
          {turning && turning.targetId === selected.id && <div key={turning.targetId} className="turning-page" aria-hidden="true" onAnimationEnd={finishFlip} />}

          <section className="page left">
            <div className="folio">p. {String(folio).padStart(3, "0")}</div>
            <div className="plate-slot">
              <div
                className={hero.resolvedSrc ? "plate has-image" : "plate is-empty"}
                style={hero.resolvedSrc ? heroFrame.ratioStyle : undefined}
              >
                {hero.resolvedSrc ? (
                  <img
                    ref={heroFrame.imgRef}
                    className="plate-img"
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
                  <div className="plate-empty">NO IMAGE</div>
                )}
                <div className="plate-cap">封面故事 . COVER STORY</div>
              </div>
            </div>
            <div className="caption">
              <span>{displayTitleOf(selected)}</span>
              <em>
                {selected.developer || "Visual Novel"} . {selected.releaseDate || "—"}
              </em>
            </div>
          </section>

          <section className="page right">
            <div className="folio">p. {String(folio + 1).padStart(3, "0")}</div>
            <div className="kicker">特集 . 第 {String(folio).padStart(3, "0")} 号</div>
            <h1>{displayTitleOf(selected)}</h1>
            {selected.originalTitle && <p className="standfirst">{selected.originalTitle}</p>}
            <p className="body-text">
              {selected.description ? (
                <>
                  <span className="dropcap">{selected.description.slice(0, 1)}</span>
                  {selected.description.slice(1)}
                </>
              ) : (
                "暂无简介。点击右侧资料卡补全作品信息，或重新搜索元数据。"
              )}
            </p>
            <dl className="masthead-meta">
              <div>
                <dt>会社</dt>
                <dd>{selected.developer || "—"}</dd>
              </div>
              <div>
                <dt>发售</dt>
                <dd>{selected.releaseDate || "—"}</dd>
              </div>
              <div>
                <dt>时长</dt>
                <dd>{formatPlayTime(playSecondsOf(selected))}</dd>
              </div>
              <div>
                <dt>状态</dt>
                <dd>{progressTag}</dd>
              </div>
            </dl>

            <div className="action">
              <button
                className="launch"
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
                <span className="lg" />
                <span className="tri" />
                <span className="lt">
                  {selected.archived ? "查看封存" : isVirtualWishlistGame(selected) ? "绑定文件" : "立即阅读"}
                </span>
                <span className="ls">LAUNCH . 第 {String(folio).padStart(3, "0")} 号</span>
              </button>
              <button className="dossier" onClick={() => setIsInfoOpen(true)}>
                资料卡 INFO
              </button>
            </div>
          </section>
        </main>
      ) : (
        <main className="spread spread-empty">
          <div className="empty-note">
            <h1>书架还是空的</h1>
            <button className="launch" onClick={addGame}>
              <span className="lg" />
              <span className="tri" />
              <span className="lt">收录第一部</span>
              <span className="ls">ADD . NEW</span>
            </button>
          </div>
        </main>
      )}

      <footer className="pager">
        <button className="flip prev" title="上一部" onClick={() => flip("prev")}>
          &#8249; 前页
        </button>
        <div
          className="contents"
          role="list"
          ref={shelfRef}
          onWheel={(event) => {
            const element = shelfRef.current;
            if (!element) return;
            element.scrollLeft += event.deltaY || event.deltaX;
          }}
        >
          {list.map((game, i) => (
            <button
              key={game.id}
              className={`toc ${game.id === selected?.id ? "on" : ""}`}
              data-game-id={game.id} data-nsfw={isGameNsfw(game) ? "true" : undefined} data-manual-nsfw={game.nsfw === true ? "true" : undefined}
              role="listitem"
              onClick={() => {
                if (viewMode === "collection") openCollectionGame(game.id);
                else setSelectedId(game.id);
              }}
              onContextMenu={(e) => openContextMenu(e, game)}
            >
              <span className="tn">{String(i + 1).padStart(3, "0")}</span>
              <span className="tt">{displayTitleOf(game)}</span>
            </button>
          ))}
          {list.length === 0 && <span className="toc-empty">没有匹配作品</span>}
        </div>
        <button className="flip next" title="下一部" onClick={() => flip("next")}>
          后页 &#8250;
        </button>
      </footer>
    </div>
  );
}
