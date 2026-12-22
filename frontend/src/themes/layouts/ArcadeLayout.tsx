import { useEffect, useState, type CSSProperties } from "react";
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

function formatMinuteClock(): string {
  return new Date().toLocaleTimeString("en-GB", {
    hour: "2-digit",
    minute: "2-digit",
    hour12: false
  });
}

export function ArcadeLayout({ view }: { view: ThemeViewProps }) {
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

  const [clock, setClock] = useState(formatMinuteClock);
  useEffect(() => {
    const timer = window.setInterval(() => setClock(formatMinuteClock()), 15_000);
    return () => window.clearInterval(timer);
  }, []);

  const list = viewMode === "collection" ? collectionGames : filteredGames;
  const stageNo = selected ? Math.max(1, list.findIndex((g) => g.id === selected.id) + 1) : 0;
  const maxPlaySeconds = list.reduce((max, g) => Math.max(max, playSecondsOf(g)), 3600);
  const selectedSeconds = selected ? playSecondsOf(selected) : 0;
  const timePercent = selectedSeconds > 0 ? Math.max(6, Math.min(100, Math.round((selectedSeconds / maxPlaySeconds) * 100))) : 0;
  const maxRuns = list.reduce((max, g) => Math.max(max, g.playCount ?? 0), 1);
  const selectedRuns = selected?.playCount ?? 0;
  const runsPercent = selectedRuns > 0 ? Math.max(8, Math.min(100, Math.round((selectedRuns / maxRuns) * 100))) : 0;
  const dataCompleteness = selected ? completeness(selected) : 0;

  const allOn = viewMode === "library" && statusFilter === "全部";
  const favOn = viewMode === "collection";

  return (
    <div className="ac-root">
      <div className="room" />

      <div className="console">
        <div className="deck-top">
          <div className="badge">
            <span className="hex">[//]</span> GAL<b>ARCADE</b> <span className="model">mk-VII</span>
          </div>
          <div className="power">
            <span className="led grn" />
            POWER
            <span className="led amb" />
            DISK
            <span className="clock">{clock}</span>
          </div>
        </div>

        <div className="deck-body">
          <aside className="pad-left">
            <div className="pad-label">SELECT MODE</div>
            <div className="dpad">
              <button
                className={`dbtn up ${allOn ? "on" : ""}`}
                title="主页"
                onClick={() => {
                  setViewMode("library");
                  setStatusFilter("全部");
                }}
              >
                <b>主</b>
                <span>HOME</span>
              </button>
              <button
                className={`dbtn left ${favOn ? "on" : ""}`}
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
                className={`dbtn right ${isCategoriesOpen ? "on" : ""}`}
                aria-label="分类"
                onClick={() => setIsCategoriesOpen(true)}
              >
                <b>类</b>
                <span>分类</span>
              </button>
              <div className="dhub" />
            </div>
            <div className="pad-label sys">SYSTEM</div>
            <div className="sysrow">
              <button className="sbtn" title="主题设置" onClick={() => setIsThemeOpen(true)}>
                <b>&#9728;</b>
                <span>SKIN</span>
              </button>
              <button className="sbtn" title="发现与跳转" onClick={openDiscover}>
                <b>✦</b>
                <span>FIND</span>
              </button>
              <button className="sbtn" title="游玩统计" onClick={openStats}>
                <b>◔</b>
                <span>STAT</span>
              </button>
            </div>
          </aside>

          <section className="crt-screen">
            <div className="scan" />
            <div className="screen-glow" />

            <div className="hud">
              <div className="hud-search">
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
                  onChange={(e) => setQuery(e.target.value)}
                  placeholder="title / studio / tag"
                />
                <button type="button" className="kbd-trigger" aria-label="打开命令面板" title="全局命令面板 (Ctrl+K)" onClick={openCommandPalette}>
                  Ctrl+K
                </button>
                <span className="cur">_</span>
              </div>
              <div className="hud-stat">
                <span>
                  <i>TIME</i>
                  {formatPlayTime(totalSeconds)}
                </span>
                <span>
                  <i>ENT</i>
                  {counts.total}
                </span>
                <span>
                  <i>RUN</i>
                  {String(counts.active).padStart(2, "0")}
                </span>
                <span>
                  <i>END</i>
                  {String(counts.done).padStart(2, "0")}
                </span>
              </div>
            </div>

            {viewMode === "collection" ? (
              <div className="ac-catalog" data-game-grid>
                <div className="cat-head">
                  <div className="cat-head-title">
                    <h2>FAVORITES</h2>
                    <span>{collectionGames.length}</span>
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
                            {!poster && <div className="cat-empty">NO DATA</div>}
                          </div>
                          <strong>{displayTitleOf(game)}</strong>
                        </button>
                      );
                    })}
                  </div>
                ) : (
                  <div className="cat-empty-state">
                    <span>NO ENTRIES</span>
                    {(query || statusFilter !== "全部" || tagFilter) && (
                      <button type="button" className="collection-clear-filter" onClick={clearCollectionFilters}>
                        清除筛选
                      </button>
                    )}
                  </div>
                )}
              </div>
            ) : selected ? (
              <div className="game-view">
                <div className="poster-slot">
                  <div
                    className={hero.resolvedSrc ? "poster has-image" : "poster is-empty"}
                    style={hero.resolvedSrc ? heroFrame.ratioStyle : undefined}
                  >
                    {hero.resolvedSrc ? (
                      <img
                        ref={heroFrame.imgRef}
                        src={hero.resolvedSrc}
                        style={heroFrame.imgStyle}
                        alt=""
                        loading="eager"
                        decoding="async"
                        fetchPriority="high"
                        draggable={false}
                        onLoad={heroFrame.onLoad}
                        onError={hero.onError}
                      />
                    ) : hero.allFailed ? (
                      <HeroImageFallback gameId={selected.id} />
                    ) : (
                      <div className="poster-empty">NO SIGNAL</div>
                    )}
                    <div className="corner tl" />
                    <div className="corner tr" />
                    <div className="corner bl" />
                    <div className="corner br" />
                    <div className="loaded">NOW LOADED</div>
                  </div>
                </div>
                <div className="game-info">
                  <div className="g-id">
                    STAGE {String(stageNo).padStart(3, "0")} . {selected.developer || "UNKNOWN"} . {selected.releaseDate || "----"}
                  </div>
                  <h1>
                    {displayTitleOf(selected)}
                    <span className="blink">_</span>
                  </h1>
                  <div className="rpg">
                    <div>
                      <span>TIME</span>
                      <b style={{ "--p": `${timePercent}%` } as CSSProperties & Record<"--p", string>} />
                      <i>{formatPlayTime(selectedSeconds)}</i>
                    </div>
                    <div>
                      <span>RUNS</span>
                      <b style={{ "--p": `${runsPercent}%` } as CSSProperties & Record<"--p", string>} />
                      <i>{selectedRuns}</i>
                    </div>
                    <div>
                      <span>DATA</span>
                      <b style={{ "--p": `${dataCompleteness}%` } as CSSProperties & Record<"--p", string>} />
                      <i>{selected.status || "未开始"} · {dataCompleteness}%</i>
                    </div>
                  </div>
                  <p className="blurb">&gt; {selected.description || "NO DESCRIPTION DATA. PRESS A TO EDIT ENTRY."}</p>

                  <div className="action-row">
                    <button className="coin" title="添加游戏" onClick={addGame}>
                      <b>+</b>
                      <span>
                        INSERT
                        <br />
                        COIN
                      </span>
                    </button>
                    <button className="ab info" title="资料" onClick={() => setIsInfoOpen(true)}>
                      <b>A</b>
                      <span>INFO</span>
                    </button>
                    <div className="start-wrap">
                      <button
                        className="start"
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
                        <span className="ring" />
                        <span className="tri">&#9654;</span>
                        <span className="st">
                          {selected.archived ? "INFO" : isVirtualWishlistGame(selected) ? "BIND" : "START"}
                        </span>
                        <span className="ss">
                          {selected.archived ? "已封存 · 查看" : isVirtualWishlistGame(selected) ? "绑定启动文件" : "PRESS TO PLAY"}
                        </span>
                      </button>
                      <div className="start-cap">
                        &#9650; {selected.archived ? "查 看 封 存" : isVirtualWishlistGame(selected) ? "绑 定 文 件" : "启 动 游 戏"} &#9650;
                      </div>
                    </div>
                  </div>
                </div>
              </div>
            ) : (
              <div className="game-view empty">
                <div className="game-info">
                  <h1>
                    INSERT GAME<span className="blink">_</span>
                  </h1>
                  <p className="blurb">&gt; 卡带槽是空的，投币收录第一部作品。</p>
                  <div className="action-row">
                    <button className="coin" title="添加游戏" onClick={addGame}>
                      <b>+</b>
                      <span>
                        INSERT
                        <br />
                        COIN
                      </span>
                    </button>
                  </div>
                </div>
              </div>
            )}

            {recentGames.length > 0 && (
              <div className="channels">
                <span className="ch-l">RESUME</span>
                {recentGames.map((g) => (
                  <button
                    key={g.id}
                    className={`ch ${g.id === selected?.id ? "on" : ""}`}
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
          </section>
        </div>

        <div className="cartridge-bay">
          <div className="bay-label">&#9642; SELECT CARTRIDGE</div>
          <div
            className="cart-rail"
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
                  className={`cart ${game.id === selected?.id ? "on" : ""}`}
                  data-game-id={game.id} data-nsfw={isGameNsfw(game) ? "true" : undefined} data-manual-nsfw={game.nsfw === true ? "true" : undefined}
                  onClick={() => {
                    if (viewMode === "collection") openCollectionGame(game.id);
                    else setSelectedId(game.id);
                  }}
                  onContextMenu={(e) => openContextMenu(e, game)}
                >
                  <div className="cart-cv" style={poster ? { backgroundImage: `url("${poster}")` } : undefined} />
                  <span>{String(i + 1).padStart(3, "0")}</span>
                </button>
              );
            })}
            {list.length === 0 && <span className="cart-empty">NO CARTRIDGE</span>}
          </div>
        </div>
      </div>
    </div>
  );
}
