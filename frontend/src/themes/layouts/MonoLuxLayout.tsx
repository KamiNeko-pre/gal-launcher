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

export function MonoLuxLayout({ view }: { view: ThemeViewProps }) {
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
    clearCollectionFilters,
    selected,
    selectedImage,
    filteredGames,
    collectionGames,
    openCollectionGame,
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
  const idx = selected ? list.findIndex((g) => g.id === selected.id) : -1;
  const no = idx >= 0 ? idx + 1 : 0;

  const allOn = viewMode === "library" && statusFilter === "全部";
  const favOn = viewMode === "collection";

  function walk(dir: -1 | 1) {
    if (!list.length) return;
    const base = idx < 0 ? 0 : idx;
    const target = list[(base + dir + list.length) % list.length];
    if (target) {
      if (viewMode === "collection") openCollectionGame(target.id);
      else setSelectedId(target.id);
    }
  }

  const nearLeft = list.length ? list[(idx - 1 + list.length) % list.length] : undefined;
  const nearRight = list.length ? list[(idx + 1) % list.length] : undefined;
  const img = (g?: typeof selected) => (g ? thumbUrlOf(g) : "");

  return (
    <div className="ml-root">
      <div className="grain" />

      <header className="lintel">
        <div className="house">
          <span className="g">L</span>
          <span className="l">S</span>
          <em>LUMEN SHELF</em>
        </div>
        <nav className="guide">
          <button
            className={`gtab ${allOn ? "on" : ""}`}
            title="主页"
            onClick={() => {
              setViewMode("library");
              setStatusFilter("全部");
            }}
          >
            主页
          </button>
          <button
            className={`gtab ${favOn ? "on" : ""}`}
            title="收藏书架"
            onClick={() => {
              setViewMode("collection");
              setStatusFilter("全部");
            }}
          >
            书架
          </button>
          <button
            className={`gtab ${isCategoriesOpen ? "on" : ""}`}
            title="分类"
            onClick={() => setIsCategoriesOpen(true)}
          >
            分类
          </button>
        </nav>
        <div className="seek">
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
            placeholder="title / studio / tag"
          />
          <button type="button" className="kbd kbd-trigger" aria-label="打开命令面板" title="全局命令面板 (Ctrl+K)" onClick={openCommandPalette}>Ctrl+K</button>
        </div>
        <div className="curator">
          <button className="cbtn" title="发现与跳转" onClick={openDiscover}>
            <i>✦</i>
            <em>发现</em>
          </button>
          <button className="cbtn" title="游玩统计" onClick={openStats}>
            <i>◔</i>
            <em>统计</em>
          </button>
          <button className="cbtn" title="主题设置" onClick={() => setIsThemeOpen(true)}>
            <i>☼</i>
            <em>主题</em>
          </button>
          <button className="cbtn add" title="添加游戏" onClick={addGame}>
            <i>+</i>
            <em>添加</em>
          </button>
        </div>
      </header>

      {viewMode === "collection" ? (
        <main className="gallery catalog-gallery" data-game-grid>
          <div className="cat-head">
            <div className="cat-head-title">
              <h2>书架目录</h2>
              <span>{collectionGames.length} titles</span>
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
                const cv = img(game);
                return (
                  <button
                    key={game.id}
                    className={reorder.classNameFor(game.id, `cat-card ${game.id === selected?.id ? "on" : ""}`)}
                    data-game-id={game.id} data-nsfw={isGameNsfw(game) ? "true" : undefined} data-manual-nsfw={game.nsfw === true ? "true" : undefined}
                    {...reorder.cardProps(game.id)}
                    onClick={() => openCollectionGame(game.id)}
                    onContextMenu={(e) => openContextMenu(e, game)}
                  >
                    <div className="cat-art" style={cv ? { backgroundImage: `url("${cv}")` } : undefined}>
                      {!cv && <span className="cat-empty">N&deg;</span>}
                    </div>
                    <span className="pn">{String(i + 1).padStart(3, "0")}</span>
                    <b>{displayTitleOf(game)}</b>
                    <em>{game.developer || "Unknown studio"}</em>
                  </button>
                );
              })}
            </div>
          ) : (
            <div className="cat-empty-state">
              <span>书架暂空</span>
              {(query || statusFilter !== "全部" || tagFilter) && (
                <button type="button" className="collection-clear-filter" onClick={clearCollectionFilters}>
                  清除筛选
                </button>
              )}
            </div>
          )}
        </main>
      ) : selected ? (
        <main className="gallery">
          <button className="walk left" title="上一部" onClick={() => walk(-1)}>
            ‹
          </button>

          <div className="wall">
            {img(nearLeft) && nearLeft !== selected && (
              <figure
                className="frame near ll"
                data-nsfw={isGameNsfw(nearLeft) ? "true" : undefined}
                data-manual-nsfw={nearLeft?.nsfw === true ? "true" : undefined}
                style={{ "--img": `url("${img(nearLeft)}")` } as React.CSSProperties}
              />
            )}

            <figure className="frame focus">
              <div
                className={hero.resolvedSrc ? "art has-image" : "art is-empty"}
                style={hero.resolvedSrc ? heroFrame.ratioStyle : undefined}
              >
                {hero.resolvedSrc ? (
                  <img
                    ref={heroFrame.imgRef}
                    className="art-img"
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
                  <div className="art-empty">N&deg; {String(no).padStart(3, "0")}</div>
                )}
              </div>
              <figcaption className="plaque">
                <span className="no">N&deg; {String(no).padStart(3, "0")}</span>
                <strong>{displayTitleOf(selected)}</strong>
                <em>
                  {selected.developer || "Unknown"} · {selected.releaseDate || "No date"}
                </em>
              </figcaption>
            </figure>

            {img(nearRight) && nearRight !== selected && (
              <figure
                className="frame near rr"
                data-nsfw={isGameNsfw(nearRight) ? "true" : undefined}
                data-manual-nsfw={nearRight?.nsfw === true ? "true" : undefined}
                style={{ "--img": `url("${img(nearRight)}")` } as React.CSSProperties}
              />
            )}
          </div>

          <button className="walk right" title="下一部" onClick={() => walk(1)}>
            ›
          </button>

          <aside className="placard">
            <div className="kicker">CURRENT TITLE · {String(no).padStart(3, "0")}</div>
            <h1>
              <span className="serif">{displayTitleOf(selected)}</span>
              {selected.originalTitle && <span className="thin">{selected.originalTitle}</span>}
            </h1>
            {selected.description && <p className="lede">{selected.description}</p>}
            <dl className="spec">
              <dt>Studio</dt>
              <dd>{selected.developer || "Unknown"}</dd>
              <dt>Date</dt>
              <dd>{selected.releaseDate || "No date"}</dd>
              <dt>Time</dt>
              <dd>
                {formatPlayTime(playSecondsOf(selected))} · {selected.playCount ?? 0} 次
              </dd>
              <dt>Status</dt>
              <dd>{selected.status || "未开始"}</dd>
            </dl>

            <button
              className="enter"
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
              <span className="tri">&#9654;</span>
              <span className="et">
                {selected.archived ? "查看封存" : isVirtualWishlistGame(selected) ? "绑定文件" : "启动游戏"}
              </span>
              <span className="es">
                {selected.archived ? "ARCHIVED" : isVirtualWishlistGame(selected) ? "BIND EXE" : "LAUNCH"}
              </span>
            </button>
            <button className="catalogue" title="资料" onClick={() => setIsInfoOpen(true)}>
              资料卡 · INFO
            </button>
          </aside>
        </main>
      ) : (
        <main className="gallery">
          <aside className="placard placard-empty">
            <div className="kicker">EMPTY SHELF</div>
            <h1>
              <span className="serif">书架待点亮</span>
            </h1>
            <p className="lede">添加第一部作品后，这里会生成明亮的索引桌面。</p>
            <button className="enter" title="添加游戏" onClick={addGame}>
              <span className="tri">+</span>
              <span className="et">添加作品</span>
              <span className="es">ADD NEW</span>
            </button>
          </aside>
        </main>
      )}

      <footer className="index-bar">
        <div className="ib-head">
          <span className="ibl">{viewMode === "collection" ? "书架目录 · SHELF" : "作品索引 · LIBRARY"}</span>
          <span className="ibc">{list.length > 0 ? `001 - ${String(list.length).padStart(3, "0")}` : "000"}</span>
        </div>
        <div
          className="plates"
          ref={shelfRef}
          onWheel={(event) => {
            const element = shelfRef.current;
            if (!element) return;
            element.scrollLeft += event.deltaY || event.deltaX;
          }}
        >
          {list.map((game, i) => {
            const cv = img(game);
            return (
              <button
                key={game.id}
                className={`plate ${game.id === selected?.id ? "on" : ""}`}
                data-game-id={game.id} data-nsfw={isGameNsfw(game) ? "true" : undefined} data-manual-nsfw={game.nsfw === true ? "true" : undefined}
                onClick={() => {
                  if (viewMode === "collection") openCollectionGame(game.id);
                  else setSelectedId(game.id);
                }}
                onContextMenu={(e) => openContextMenu(e, game)}
              >
                <div className="pcv" style={cv ? { backgroundImage: `url("${cv}")` } : undefined} />
                <span className="pn">{String(i + 1).padStart(3, "0")}</span>
                <b>{displayTitleOf(game)}</b>
              </button>
            );
          })}
          {list.length === 0 && <span className="plates-empty">没有匹配作品</span>}
        </div>
      </footer>
    </div>
  );
}
