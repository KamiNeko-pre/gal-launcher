import React from "react";
import { BookOpen, Heart, Library, Plus, Tags } from "lucide-react";
import { isVirtualWishlistGame } from "../../domain/gameUtils";
import type { Bookshelf, CollectionScope, Game } from "../../domain/types";
import { useManualReorder } from "../../themes/useManualReorder";

export function CategoryDirectorySidebar({
  games,
  bookshelves,
  collectionScope,
  collectionBookshelfId,
  addingTo,
  activeTopic,
  topics,
  creating,
  newName,
  error,
  onEnter,
  onEnterTopic,
  onStartOrganizing,
  onSetCreating,
  onNewNameChange,
  onSubmitCreate,
  onReorderBookshelves
}: {
  games: readonly Game[];
  bookshelves: readonly Bookshelf[];
  collectionScope: CollectionScope;
  collectionBookshelfId: string;
  addingTo: string;
  activeTopic: string;
  topics: readonly [string, number][];
  creating: boolean;
  newName: string;
  error: string;
  onEnter: (scope: CollectionScope, id?: string) => void;
  onEnterTopic: (topic: string) => void;
  onStartOrganizing: () => void;
  onSetCreating: (creating: boolean) => void;
  onNewNameChange: (name: string) => void;
  onSubmitCreate: (event: React.FormEvent) => void;
  onReorderBookshelves: (orderedIds: string[]) => void;
}) {
  const folderReorder = useManualReorder({
    games: bookshelves,
    sort: "manual",
    itemAttribute: "data-shelf-id",
    reorder: onReorderBookshelves
  });

  const libraryGames = games.filter((g) => !isVirtualWishlistGame(g));
  const wishlistCount = games.length - libraryGames.length;
  const unfiledLibraryCount = libraryGames.filter((g) => !g.bookshelfIds?.length).length;

  return (
    <aside className="category-directory">
      <button type="button" className={collectionScope === "all" && !addingTo ? "active" : ""} onClick={() => onEnter("all")}>
        <Library size={18} /><span>全部游戏</span><small>{libraryGames.length}</small>
      </button>
      {wishlistCount > 0 && (
        <button type="button" className={collectionScope === "wishlist" ? "active" : ""} onClick={() => onEnter("wishlist")}>
          <Heart size={18} /><span>想玩清单</span><small>{wishlistCount}</small>
        </button>
      )}
      {unfiledLibraryCount > 0 && (
        <button type="button" className={collectionScope === "unfiled" ? "active" : ""} onClick={() => onEnter("unfiled")}>
          <BookOpen size={18} /><span>未分类</span><small>{unfiledLibraryCount}</small>
        </button>
      )}

      <div className="category-directory-label">
        <span>自定义分类</span>
        <button type="button" aria-label="新建分类" onClick={() => onSetCreating(true)}><Plus size={17} /></button>
      </div>
      <nav className="category-folders">
        {bookshelves.map((item) => (
          <button
            key={item.id}
            type="button"
            data-shelf-id={item.id}
            {...folderReorder.cardProps(item.id)}
            className={folderReorder.classNameFor(item.id, collectionBookshelfId === item.id || addingTo === item.id ? "active" : "")}
            onClick={() => onEnter("shelf", item.id)}
          >
            <i /><span>{item.name}</span><small>{games.filter((g) => g.bookshelfIds?.includes(item.id)).length}</small>
          </button>
        ))}
        {!bookshelves.length && <p>可以按题材、系列或心情分类。新建一个，再挑选要放入的游戏。</p>}
      </nav>

      <div className="category-directory-label category-topic-label"><span>按游戏题材</span><Tags size={15} /></div>
      {topics.length > 0 ? (
        <nav className="category-topics" aria-label="常用游戏题材">
          {topics.slice(0, 8).map(([topic, count]) => (
            <button key={topic} type="button" className={activeTopic === topic ? "active" : ""} onClick={() => onEnterTopic(topic)}>
              <span>{topic}</span><small>{count}</small>
            </button>
          ))}
        </nav>
      ) : (
        <div className="category-topic-empty"><p>暂无题材标签，可以一次选择多部游戏后设置。</p></div>
      )}
      <button type="button" className="category-topic-entry" onClick={onStartOrganizing}>设置游戏题材</button>

      {creating ? (
        <form className="category-create-form" onSubmit={onSubmitCreate}>
          <label htmlFor="category-name">分类名称</label>
          <input id="category-name" autoFocus value={newName} onChange={(e) => onNewNameChange(e.target.value)} placeholder="例如：悬疑推理" maxLength={36} />
          <div>
            <button type="submit" disabled={!newName.trim()}>创建并选游戏</button>
            <button type="button" onClick={() => onSetCreating(false)}>取消</button>
          </div>
        </form>
      ) : (
        <button type="button" className="category-new" onClick={() => onSetCreating(true)}><Plus size={17} /> 新建分类</button>
      )}
      {error && <p className="bookshelf-error" role="alert">{error}</p>}
      <p className="category-note">一部游戏可以放进多个分类。删除分类会保留游戏和游玩记录。</p>
    </aside>
  );
}
