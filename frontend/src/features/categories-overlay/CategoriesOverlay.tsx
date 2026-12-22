import React, { useEffect, useMemo, useState } from "react";
import { BookOpen, Check, Gamepad2, Library, Pencil, Plus, Search, Trash2, X } from "lucide-react";
import { normalizeApiError } from "../../api/client";
import { directionAfterSortChange, pruneOrder, seedManualOrder } from "../../domain/collectionOrder";
import { resolveDisplayTitle } from "../../domain/displayTitle";
import { selectGameThumbUrl } from "../../domain/mediaUrl";
import { isGameNsfw, resolveEffectiveNsfwMode } from "../../domain/nsfw";
import type { CollectionScope, CollectionSort } from "../../domain/types";
import {
  resolveActiveCollectionPreference,
  selectCollectionGames,
  selectFullCollectionOrderIds,
  useFilterStore
} from "../../stores/filterStore";
import { useLibraryStore } from "../../stores/libraryStore";
import { useUiStore } from "../../stores/uiStore";
import { ThemeFilterControls } from "../../themes/ThemeFilterControls";
import { useManualReorder } from "../../themes/useManualReorder";
import "./BookshelfCollectionOverlay.css";
import { BatchActionBar } from "./BatchActionBar";
import { CategoryDirectorySidebar } from "./CategoryDirectorySidebar";

export function CategoriesOverlay() {
  const isOpen = useUiStore((s) => s.isCategoriesOpen);
  const setIsCategoriesOpen = useUiStore((s) => s.setIsCategoriesOpen);
  const openContextMenu = useUiStore((s) => s.openContextMenu);
  const pushErrorNotice = useUiStore((s) => s.pushErrorNotice);
  const showToast = useUiStore((s) => s.showToast);
  const privacy = useUiStore((s) => s.privacy);
  const bossPrivacyActive = useUiStore((s) => s.bossPrivacyActive);

  const rawGames = useLibraryStore((s) => s.games);
  const hideNsfw = resolveEffectiveNsfwMode(privacy, bossPrivacyActive) === "hide-r18";
  const games = useMemo(
    () => (hideNsfw ? rawGames.filter((g) => !isGameNsfw(g)) : rawGames),
    [rawGames, hideNsfw]
  );
  const bookshelves = useLibraryStore((s) => s.bookshelves);
  const hydrated = useLibraryStore((s) => s.hydrated);
  const collectionPreferences = useLibraryStore((s) => s.collectionPreferences);
  const setCollectionPreference = useLibraryStore((s) => s.setCollectionPreference);
  const reorderVisibleGames = useLibraryStore((s) => s.reorderVisibleGames);
  const createBookshelf = useLibraryStore((s) => s.createBookshelf);
  const renameBookshelf = useLibraryStore((s) => s.renameBookshelf);
  const reorderBookshelves = useLibraryStore((s) => s.reorderBookshelves);
  const deleteBookshelf = useLibraryStore((s) => s.deleteBookshelf);
  const assignBookshelves = useLibraryStore((s) => s.assignBookshelves);
  const removeGamesFromBookshelf = useLibraryStore((s) => s.removeGamesFromBookshelf);
  const patchGame = useLibraryStore((s) => s.patchGame);
  const softDeleteGames = useLibraryStore((s) => s.softDeleteGames);

  const collectionScope = useFilterStore((s) => s.collectionScope);
  const collectionBookshelfId = useFilterStore((s) => s.collectionBookshelfId);
  const query = useFilterStore((s) => s.query);
  const statusFilter = useFilterStore((s) => s.statusFilter);
  const tagFilters = useFilterStore((s) => s.tagFilters);
  const displayTitlePreference = useFilterStore((s) => s.displayTitlePreference);
  const selectCollectionScope = useFilterStore((s) => s.selectCollectionScope);
  const setQuery = useFilterStore((s) => s.setQuery);
  const setStatusFilter = useFilterStore((s) => s.setStatusFilter);
  const setTagFilter = useFilterStore((s) => s.setTagFilter);
  const clearCollectionFilters = useFilterStore((s) => s.clearCollectionFilters);
  const openCollectionGame = useFilterStore((s) => s.openCollectionGame);

  const [newName, setNewName] = useState("");
  const [creating, setCreating] = useState(false);
  const [error, setError] = useState("");
  const [organizing, setOrganizing] = useState(false);
  const [selectedIds, setSelectedIds] = useState<string[]>([]);
  const [destination, setDestination] = useState("");
  const [addingTo, setAddingTo] = useState("");
  const [renamingShelfId, setRenamingShelfId] = useState<string | null>(null);
  const [renameDraft, setRenameDraft] = useState("");
  const [confirmDeleteShelfId, setConfirmDeleteShelfId] = useState<string | null>(null);

  const collectionGames = useMemo(
    () => selectCollectionGames(games, { collectionScope, collectionBookshelfId, query, statusFilter, tagFilters, displayTitlePreference }, collectionPreferences),
    [games, collectionScope, collectionBookshelfId, query, statusFilter, tagFilters, displayTitlePreference, collectionPreferences]
  );

  const activePref = resolveActiveCollectionPreference(collectionPreferences, collectionScope, collectionBookshelfId);
  const shelf = bookshelves.find((item) => item.id === collectionBookshelfId);
  const targetShelf = bookshelves.find((item) => item.id === addingTo);
  const displayed = collectionGames.filter((game) => !addingTo || !game.bookshelfIds?.includes(addingTo));

  const reorder = useManualReorder({
    games: displayed,
    sort: activePref.sort,
    disabled: organizing || Boolean(addingTo),
    reorder: (visibleIdsAfter) => {
      const fullIds = selectFullCollectionOrderIds(games, collectionScope, collectionBookshelfId, collectionPreferences, displayTitlePreference);
      const visibleBefore = displayed.map((g) => g.id);
      void reorderVisibleGames(collectionScope, collectionBookshelfId, visibleBefore, visibleIdsAfter, fullIds).catch((err) => {
        pushErrorNotice({
          severity: "modal",
          title: "排序未能保存",
          guidance: "已恢复原有顺序，请稍后重试。",
          details: normalizeApiError(err).message,
          actions: [
            {
              label: "重试保存排序",
              variant: "primary",
              run: () => reorderVisibleGames(collectionScope, collectionBookshelfId, visibleBefore, visibleIdsAfter, fullIds)
            }
          ]
        });
      });
    }
  });

  const topics = useMemo(() => {
    const counts = new Map<string, number>();
    for (const game of games) for (const tag of game.tags ?? []) if (tag.trim()) counts.set(tag, (counts.get(tag) || 0) + 1);
    return Array.from(counts.entries()).sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0], "zh-CN"));
  }, [games]);

  useEffect(() => {
    setSelectedIds((cur) => cur.filter((id) => collectionGames.some((g) => g.id === id)));
  }, [collectionGames]);

  useEffect(() => {
    setRenamingShelfId(null);
    setConfirmDeleteShelfId(null);
  }, [collectionBookshelfId, collectionScope, isOpen]);

  useEffect(() => {
    if (
      hydrated &&
      collectionScope === "shelf" &&
      collectionBookshelfId &&
      !bookshelves.some((b) => b.id === collectionBookshelfId)
    ) {
      selectCollectionScope("all");
    }
  }, [hydrated, collectionScope, collectionBookshelfId, bookshelves, selectCollectionScope]);

  if (!isOpen) return null;

  const activeTopic = tagFilters[0] || "";
  const enter = (scope: CollectionScope, id = "") => {
    selectCollectionScope(scope, id);
    setOrganizing(false);
    setSelectedIds([]);
    setAddingTo("");
  };

  const enterTopic = (topic: string) => {
    clearCollectionFilters();
    selectCollectionScope("all");
    setTagFilter(topic || null);
    setOrganizing(false);
    setSelectedIds([]);
    setAddingTo("");
  };

  const startAdding = (id: string) => {
    clearCollectionFilters();
    selectCollectionScope("all");
    setAddingTo(id);
    setDestination(id);
    setOrganizing(true);
    setSelectedIds([]);
  };

  async function submitCreate(event: React.FormEvent) {
    event.preventDefault();
    try {
      const created = await createBookshelf(newName);
      setNewName("");
      setCreating(false);
      setError("");
      startAdding(created.id);
    } catch (reason) {
      setError("分类未能创建。请填写名称；如果已有同名分类，请换一个名称再创建。");
      pushErrorNotice({ title: "分类未能创建", guidance: "请更换不重复的名称再试。", details: normalizeApiError(reason).message });
    }
  }

  async function submitRename(shelfId: string) {
    const trimmed = renameDraft.trim();
    if (!trimmed) return;
    try {
      await renameBookshelf(shelfId, trimmed);
      setRenamingShelfId(null);
      setError("");
      showToast(`已重命名分类为「${trimmed}」`);
    } catch (err) {
      setError("名称未能修改，请填写一个不重复的分类名称。");
      pushErrorNotice({ title: "分类名称未能修改", guidance: "请更换名称后重试。", details: normalizeApiError(err).message });
    }
  }

  async function confirmDeleteShelf(shelfId: string, shelfName: string) {
    try {
      await deleteBookshelf(shelfId);
      setConfirmDeleteShelfId(null);
      if (destination === shelfId) setDestination("");
      enter("all");
      showToast(`已删除分类「${shelfName}」（游戏和记录已保留）`);
    } catch (err) {
      pushErrorNotice({
        severity: "modal",
        title: "删除分类失败",
        guidance: "请稍后重试。",
        details: normalizeApiError(err).message,
        actions: [{ label: "重试删除", variant: "primary", run: () => confirmDeleteShelf(shelfId, shelfName) }]
      });
    }
  }

  async function handleAssignShelf() {
    const target = addingTo || destination;
    if (!target || !selectedIds.length) return;
    try {
      await assignBookshelves(selectedIds, [target]);
      showToast(`已将 ${selectedIds.length} 部游戏加入分类`);
      enter("shelf", target);
    } catch (reason) {
      pushErrorNotice({
        severity: "modal",
        title: "加入分类失败",
        guidance: "请稍后重试。",
        details: normalizeApiError(reason).message,
        actions: [{ label: "重试加入", variant: "primary", run: () => handleAssignShelf() }]
      });
    }
  }

  const currentName = addingTo
    ? `为「${targetShelf?.name || "分类"}」添加游戏`
    : activeTopic
      ? `题材 · ${activeTopic}`
      : collectionScope === "wishlist"
        ? "想玩清单"
        : collectionScope === "unfiled"
          ? "未分类"
          : shelf?.name || "全部游戏";
  const prefKey = collectionScope === "shelf" ? `shelf:${collectionBookshelfId}` : collectionScope;

  function handleSortChange(nextSort: CollectionSort) {
    let gameOrderIds = activePref.gameOrderIds;
    if (nextSort === "manual") {
      const fullIds = selectFullCollectionOrderIds(games, collectionScope, collectionBookshelfId, collectionPreferences, displayTitlePreference);
      gameOrderIds = pruneOrder(seedManualOrder(activePref, fullIds).gameOrderIds, fullIds);
    }
    void setCollectionPreference(prefKey, {
      ...activePref,
      sort: nextSort,
      direction: directionAfterSortChange(activePref, nextSort),
      gameOrderIds
    }).catch((err) =>
      pushErrorNotice({
        severity: "modal",
        title: "排序偏好未能保存",
        guidance: "已恢复原有排序设置，请重试。",
        details: normalizeApiError(err).message,
        actions: [{ label: "重试", variant: "primary", run: () => handleSortChange(nextSort) }]
      })
    );
  }

  return (
    <div className="bookshelf-collection-overlay category-workspace" role="dialog" aria-modal="true" aria-label="分类">
      <header className="category-header">
        <div><Library size={22} /><strong>我的分类</strong><span>给收藏的故事分个位置</span></div>
        <button type="button" onClick={() => setIsCategoriesOpen(false)}><X size={17} /> 返回书架</button>
      </header>
      <div className="category-body">
        <CategoryDirectorySidebar
          games={games}
          bookshelves={bookshelves}
          collectionScope={collectionScope}
          collectionBookshelfId={collectionBookshelfId}
          addingTo={addingTo}
          activeTopic={activeTopic}
          topics={topics}
          creating={creating}
          newName={newName}
          error={error}
          onEnter={enter}
          onEnterTopic={enterTopic}
          onStartOrganizing={() => setOrganizing(true)}
          onSetCreating={setCreating}
          onNewNameChange={setNewName}
          onSubmitCreate={(e) => void submitCreate(e)}
          onReorderBookshelves={(orderedIds) =>
            void reorderBookshelves(orderedIds).catch((err) =>
              pushErrorNotice({
                severity: "modal",
                title: "分类顺序未能保存",
                guidance: "请稍后重试。",
                details: normalizeApiError(err).message,
                actions: [{ label: "重试", variant: "primary", run: () => reorderBookshelves(orderedIds) }]
              })
            )
          }
        />
        <section className="category-content">
          <div className="category-content-heading">
            <div><h1>{currentName}<small>{displayed.length} 部</small></h1><p>{addingTo ? "勾选作品，然后点击加入分类。" : "点击封面浏览；需要整理时使用批量归类。"}</p></div>
            <div className="category-heading-actions">
              {shelf && !addingTo && (
                <>
                  <button type="button" onClick={() => startAdding(shelf.id)}><Plus size={16} /> 添加游戏</button>
                  <button
                    type="button"
                    aria-label="重命名分类"
                    onClick={() => {
                      setConfirmDeleteShelfId(null);
                      setRenamingShelfId(shelf.id);
                      setRenameDraft(shelf.name);
                    }}
                  >
                    <Pencil size={16} />
                  </button>
                  <button
                    type="button"
                    aria-label="删除分类"
                    onClick={() => {
                      setRenamingShelfId(null);
                      setConfirmDeleteShelfId(shelf.id);
                    }}
                  >
                    <Trash2 size={16} />
                  </button>
                </>
              )}
              {!addingTo && <button type="button" className={organizing ? "active" : ""} onClick={() => { setOrganizing((v) => !v); setSelectedIds([]); }}>{organizing ? "完成整理" : "批量管理"}</button>}
            </div>
          </div>

          {shelf && renamingShelfId === shelf.id && (
            <form
              className="category-inline-bar"
              onSubmit={(e) => {
                e.preventDefault();
                void submitRename(shelf.id);
              }}
            >
              <label htmlFor="rename-shelf-input">重命名分类</label>
              <input
                id="rename-shelf-input"
                autoFocus
                value={renameDraft}
                onChange={(e) => setRenameDraft(e.target.value)}
                maxLength={36}
              />
              <button type="submit" disabled={!renameDraft.trim()}>保存名称</button>
              <button type="button" onClick={() => setRenamingShelfId(null)}>取消</button>
            </form>
          )}

          {shelf && confirmDeleteShelfId === shelf.id && (
            <div className="category-inline-bar danger" role="region" aria-label="确认删除分类">
              <span>删除分类「{shelf.name}」？游戏和游玩记录都会保留。</span>
              <button type="button" onClick={() => setConfirmDeleteShelfId(null)}>取消</button>
              <button type="button" className="category-batch-danger" onClick={() => void confirmDeleteShelf(shelf.id, shelf.name)}>
                确认删除
              </button>
            </div>
          )}

          <div className="category-controls">
            <label>
              <Search size={17} />
              <input
                data-search-input="true"
                aria-label="搜索游戏"
                placeholder="搜索游戏名称、制作组…"
                value={query}
                onChange={(e) => setQuery(e.target.value)}
              />
            </label>
            <ThemeFilterControls
              statusFilter={statusFilter}
              onStatusFilterChange={setStatusFilter}
              collectionSort={activePref.sort}
              onCollectionSortChange={handleSortChange}
              collectionSortDirection={activePref.direction}
              onToggleSortDirection={() => {
                const nextPref = {
                  ...activePref,
                  direction: activePref.direction === "asc" ? "desc" as const : "asc" as const
                };
                void setCollectionPreference(prefKey, nextPref).catch((err) =>
                  pushErrorNotice({
                    severity: "modal",
                    title: "排序方向未能保存",
                    guidance: "已恢复原有方向，请重试。",
                    details: normalizeApiError(err).message,
                    actions: [{ label: "重试", variant: "primary", run: () => setCollectionPreference(prefKey, nextPref) }]
                  })
                );
              }}
            />
            {topics.length > 0 && <select aria-label="游戏题材" value={activeTopic} onChange={(e) => enterTopic(e.target.value)}><option value="">全部题材</option>{topics.map(([topic, count]) => <option key={topic} value={topic}>{topic}（{count}）</option>)}</select>}
            {(query || statusFilter !== "全部" || tagFilters.length > 0) && <button type="button" onClick={clearCollectionFilters}>清除筛选</button>}
          </div>

          <div className="collection-wall category-book-wall" data-game-grid>
            {displayed.map((game) => {
              const image = selectGameThumbUrl(game);
              const selected = selectedIds.includes(game.id);
              const shownTitle = resolveDisplayTitle(game, displayTitlePreference);
              return (
                <button key={game.id} type="button" className={reorder.classNameFor(game.id, `collection-poster-card ${selected ? "selected" : ""}`)} data-game-id={game.id} data-nsfw={isGameNsfw(game) ? "true" : undefined} data-manual-nsfw={game.nsfw === true ? "true" : undefined} aria-label={shownTitle} aria-pressed={organizing ? selected : undefined} {...reorder.cardProps(game.id)} onContextMenu={(e) => { e.preventDefault(); openContextMenu(game.id, e.clientX, e.clientY); }} onClick={() => { if (organizing) setSelectedIds((cur) => (cur.includes(game.id) ? cur.filter((id) => id !== game.id) : [...cur, game.id])); else { setIsCategoriesOpen(false); openCollectionGame(game.id, collectionGames.map((g) => g.id)); } }}>
                  <div className="collection-poster-art">{image ? <img src={image} alt="" draggable={false} /> : <Gamepad2 size={28} />}{organizing && <span className="collection-select-mark">{selected ? <Check size={16} /> : ""}</span>}</div>
                  <div className="collection-poster-title"><strong>{shownTitle}</strong><span>{game.developer || game.status || "未开始"}</span></div>
                </button>
              );
            })}
            {!displayed.length && (
              <div className="category-empty"><BookOpen size={36} /><h2>{query || tagFilters.length || statusFilter !== "全部" ? "当前筛选没有找到游戏" : "这个分类还没有作品"}</h2>{(query || tagFilters.length > 0 || statusFilter !== "全部") && <button type="button" onClick={clearCollectionFilters}>清除全部筛选</button>}</div>
            )}
          </div>

          {organizing && (
            <BatchActionBar
              selectedIds={selectedIds}
              games={games}
              bookshelves={bookshelves}
              currentShelf={shelf}
              addingTo={addingTo}
              destination={destination}
              onDestinationChange={setDestination}
              onSelectAll={() => setSelectedIds(displayed.map((g) => g.id))}
              onClearSelection={() => setSelectedIds([])}
              onAssignShelf={handleAssignShelf}
              onRemoveFromShelf={async () => {
                if (!shelf) return;
                const idsSnapshot = selectedIds.slice();
                try {
                  await removeGamesFromBookshelf(idsSnapshot, shelf.id);
                  setSelectedIds([]);
                  showToast(`已将 ${idsSnapshot.length} 部游戏移出分类`);
                } catch (err) {
                  pushErrorNotice({
                    severity: "modal",
                    title: "移出分类失败",
                    guidance: "所选作品仍在当前分类中，请稍后重试。",
                    details: normalizeApiError(err).message,
                    actions: [
                      {
                        label: "重试移出",
                        variant: "primary",
                        run: async () => {
                          await removeGamesFromBookshelf(idsSnapshot, shelf.id);
                          setSelectedIds([]);
                          showToast(`已将 ${idsSnapshot.length} 部游戏移出分类`);
                        }
                      }
                    ]
                  });
                }
              }}
              onPatchGame={patchGame}
              onSoftDelete={softDeleteGames}
              onExit={() => (addingTo ? enter("shelf", addingTo) : (setOrganizing(false), setSelectedIds([])))}
              onToast={showToast}
              onError={(title, guidance, details, onRetry) =>
                pushErrorNotice({
                  severity: "modal",
                  title,
                  guidance,
                  details,
                  actions: onRetry ? [{ label: "重试", variant: "primary", run: onRetry }] : undefined
                })
              }
            />
          )}
        </section>
      </div>
    </div>
  );
}
