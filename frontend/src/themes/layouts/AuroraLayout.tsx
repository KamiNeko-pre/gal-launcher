import { completeness, isVirtualWishlistGame } from "../../domain/gameUtils";
import { isGameNsfw } from "../../domain/nsfw";
import { formatPlayTime } from "../../domain/playTime";
import { useUiStore } from "../../stores/uiStore";
import type { ThemeViewProps } from "../contract";
import { HeroImageFallback, useGameHeroImage } from "../GameMediaFallback";
import { ThemeFilterControls } from "../ThemeFilterControls";
import { ThemeScopeSelect } from "../ThemeScopeSelect";
import { useManualReorder } from "../useManualReorder";
import { useNaturalAspectRatio } from "../useNaturalAspectRatio";

export function AuroraLayout({ view }: { view: ThemeViewProps }) {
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

  const allOn = viewMode === "library" && statusFilter === "全部";
  const favOn = viewMode === "collection";

  function step(dir: -1 | 1) {
    if (!list.length) return;
    const base = idx < 0 ? 0 : idx;
    const target = list[(base + dir + list.length) % list.length];
    if (target) {
      if (viewMode === "collection") openCollectionGame(target.id);
      else setSelectedId(target.id);
    }
  }

  const ghostLeft = list.length ? (idx > 0 ? list[idx - 1] : list[list.length - 1]) : undefined;
  const ghostRight = list.length ? (idx >= 0 && idx < list.length - 1 ? list[idx + 1] : list[0]) : undefined;
  const ghostLeftImg = ghostLeft ? thumbUrlOf(ghostLeft) : "";
  const ghostRightImg = ghostRight ? thumbUrlOf(ghostRight) : "";

  return (
    <div className="au-root">
      <div className="sky" />
      <div className="aurora a1" />
      <div className="aurora a2" />
      <div className="aurora a3" />
      <div className="stars" />

      <header className="float-top">
        <div className="brand">
          <span className="orb" />
          <strong>Aurora</strong>
        </div>
        <nav className="orbs">
          <button
            className={`orbtn ${allOn ? "on" : ""}`}
            title="主页"
            onClick={() => {
              setViewMode("library");
              setStatusFilter("全部");
            }}
          >
            <i>◉</i>
            <em>主页</em>
          </button>
          <button
            className={`orbtn ${favOn ? "on" : ""}`}
            title="书架"
            onClick={() => {
              setViewMode("collection");
              setStatusFilter("全部");
            }}
          >
            <i>♡</i>
            <em>书架</em>
          </button>
          <button
            className={`orbtn ${isCategoriesOpen ? "on" : ""}`}
            aria-label="分类"
            onClick={() => setIsCategoriesOpen(true)}
          >
            <i>◐</i>
            <em>分类</em>
          </button>
          <button className="orbtn" title="发现与跳转" onClick={openDiscover}>
            <i>✦</i>
            <em>发现</em>
          </button>
          <button className="orbtn" title="游玩统计" onClick={openStats}>
            <i>◔</i>
            <em>统计</em>
          </button>
          <span className="osep" />
          <button className="orbtn" title="主题设置" onClick={() => setIsThemeOpen(true)}>
            <i>☀</i>
            <em>主题</em>
          </button>
          <button className="orbtn add" title="添加游戏" onClick={addGame}>
            <i>+</i>
            <em>添加</em>
          </button>
        </nav>
      </header>

      <div className="float-search">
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
        <button type="button" className="kbd kbd-trigger" aria-label="打开命令面板" title="全局命令面板 (Ctrl+K)" onClick={openCommandPalette}>Ctrl+K</button>
      </div>

      <main className="theater">
        <aside className="glass stat-card">
          <h3>今夜</h3>
          <div className="big-time">{formatPlayTime(totalSeconds)}</div>
          <span className="cap">累计阅读</span>
          <div className="mini-stats">
            <div>
              <b>{counts.total}</b>
              <i>收录</i>
            </div>
            <div>
              <b>{counts.active}</b>
              <i>进行</i>
            </div>
            <div>
              <b>{counts.done}</b>
              <i>通关</i>
            </div>
            <div>
              <b>{list.length}</b>
              <i>当前</i>
            </div>
          </div>
          {selected && (
            <div className="prog">
              <div className="pbar">
                <i style={{ width: `${completeness(selected)}%` }} />
              </div>
              <span>{selected.status || "未开始"} · 完整度 {completeness(selected)}%</span>
            </div>
          )}
        </aside>

        <section className="stage-center">
          {viewMode === "collection" ? (
            <div className="au-collection" data-game-grid>
              <div className="au-collection-head">
                <div className="cat-head-title">
                  <span>收藏柜</span>
                  <strong>{collectionGames.length} 部作品</strong>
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
                <div className="au-collection-grid">
                  {collectionGames.map((game) => {
                    const cv = thumbUrlOf(game);
                    const shownTitle = displayTitleOf(game);
                    return (
                      <button
                        key={game.id}
                        className={reorder.classNameFor(
                          game.id,
                          `au-collection-card ${game.id === selected?.id ? "on" : ""}`
                        )}
                        data-game-id={game.id} data-nsfw={isGameNsfw(game) ? "true" : undefined} data-manual-nsfw={game.nsfw === true ? "true" : undefined}
                        {...reorder.cardProps(game.id)}
                        onClick={() => openCollectionGame(game.id)}
                        onContextMenu={(e) => openContextMenu(e, game)}
                      >
                        <span className="au-collection-art" style={cv ? { backgroundImage: `url("${cv}")` } : undefined}>
                          {!cv && <i>{(shownTitle || "?").slice(0, 2)}</i>}
                        </span>
                        <b>{shownTitle}</b>
                        <em>{game.developer || game.status || "未开始"}</em>
                      </button>
                    );
                  })}
                </div>
              ) : (
                <div className="au-collection-empty">
                  <span>收藏柜还没有作品</span>
                  {(query || statusFilter !== "全部" || tagFilter) && (
                    <button type="button" className="collection-clear-filter" onClick={clearCollectionFilters}>
                      清除筛选
                    </button>
                  )}
                </div>
              )}
            </div>
          ) : selected ? (
            <>
              <button className="nav prev" title="上一部" onClick={() => step(-1)}>
                ‹
              </button>

              <div className="cover-stack">
                {ghostLeftImg && <div className="ghost-cover left" data-nsfw={isGameNsfw(ghostLeft) ? "true" : undefined} data-manual-nsfw={ghostLeft?.nsfw === true ? "true" : undefined} style={{ backgroundImage: `url("${ghostLeftImg}")` }} />}
                {ghostRightImg && <div className="ghost-cover right" data-nsfw={isGameNsfw(ghostRight) ? "true" : undefined} data-manual-nsfw={ghostRight?.nsfw === true ? "true" : undefined} style={{ backgroundImage: `url("${ghostRightImg}")` }} />}
                <div
                  className={hero.resolvedSrc ? "cover-main has-image" : "cover-main is-empty"}
                  style={hero.resolvedSrc ? heroFrame.ratioStyle : undefined}
                >
                  <div className={hero.resolvedSrc ? "cover-img has-image" : "cover-img is-empty"}>
                    {hero.resolvedSrc ? (
                      <img
                        ref={heroFrame.imgRef}
                        className="cover-art-img"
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
                      <div className="cover-empty">无封面</div>
                    )}
                  </div>
                  <div className="cover-glow" />
                </div>
              </div>

              <button className="nav next" title="下一部" onClick={() => step(1)}>
                ›
              </button>

              <div className="title-block">
                <span className="meta">
                  {selected.developer || "—"} ・ {selected.releaseDate || "—"} ・ {(selected.tags ?? []).slice(0, 2).join(" / ") || "VISUAL NOVEL"}
                </span>
                <h1>{displayTitleOf(selected)}</h1>
                {selected.originalTitle && <p className="sub">{selected.originalTitle}</p>}

                <div className="acts">
                  <button
                    className="play"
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
                    <span className="halo" />
                    <span className="tri" />
                    <span className="lbl">
                      {selected.archived ? "查看封存" : isVirtualWishlistGame(selected) ? "绑定文件" : "启动游戏"}
                    </span>
                    <span className="sub-lbl">
                      {selected.archived ? "ARCHIVED" : isVirtualWishlistGame(selected) ? "BIND" : "LAUNCH"}
                    </span>
                  </button>
                  <button className="ghost" title="资料" onClick={() => setIsInfoOpen(true)}>
                    资料
                  </button>
                </div>
              </div>
            </>
          ) : (
            <div className="title-block">
              <h1>夜空还很安静</h1>
              <p className="sub">添加第一部作品，点亮你的极光收藏。</p>
              <div className="acts">
                <button className="play" title="添加游戏" onClick={addGame}>
                  <span className="halo" />
                  <span className="tri" />
                  <span className="lbl">添加游戏</span>
                  <span className="sub-lbl">ADD</span>
                </button>
              </div>
            </div>
          )}
        </section>

        <aside className="glass queue-card">
          <h3>续读</h3>
          <ul className="queue">
            {recentGames.map((g) => {
              const cv = thumbUrlOf(g);
              return (
                <li
                  key={g.id}
                  className={g.id === selected?.id ? "on" : ""}
                  data-nsfw={isGameNsfw(g) ? "true" : undefined}
                  data-manual-nsfw={g.nsfw === true ? "true" : undefined}
                  onClick={() => {
                    setSelectedId(g.id);
                    setViewMode("library");
                    setStatusFilter("全部");
                    setTagFilter(null);
                  }}
                  onContextMenu={(e) => openContextMenu(e, g)}
                >
                  <div className="qcv" style={cv ? { backgroundImage: `url("${cv}")` } : undefined} />
                  <div>
                    <b>{displayTitleOf(g)}</b>
                    <span>{g.developer || g.status || "未开始"}</span>
                  </div>
                </li>
              );
            })}
            {recentGames.length === 0 && <li className="queue-empty">还没有游玩记录</li>}
          </ul>
        </aside>
      </main>

      <footer className="filmstrip">
        <span className="fl">
          {viewMode === "collection" ? "收藏柜" : "全部作品"} ・ {list.length}
        </span>
        <div
          className="strip"
          ref={shelfRef}
          onWheel={(event) => {
            const element = shelfRef.current;
            if (!element) return;
            element.scrollLeft += event.deltaY || event.deltaX;
          }}
        >
          {list.map((game) => {
            const cv = thumbUrlOf(game);
            const shownTitle = displayTitleOf(game);
            return (
              <button
                key={game.id}
                className={`frame ${game.id === selected?.id ? "on" : ""}`}
                data-game-id={game.id} data-nsfw={isGameNsfw(game) ? "true" : undefined} data-manual-nsfw={game.nsfw === true ? "true" : undefined}
                style={cv ? { backgroundImage: `url("${cv}")` } : undefined}
                title={shownTitle}
                onClick={() => {
                  if (viewMode === "collection") openCollectionGame(game.id);
                  else setSelectedId(game.id);
                }}
                onContextMenu={(e) => openContextMenu(e, game)}
              >
                {!cv && <span className="frame-empty">{(shownTitle || "?").slice(0, 2)}</span>}
              </button>
            );
          })}
          {list.length === 0 && <span className="strip-empty">没有匹配作品</span>}
        </div>
      </footer>
    </div>
  );
}
