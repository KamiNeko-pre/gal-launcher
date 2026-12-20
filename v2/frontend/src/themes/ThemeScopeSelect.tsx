import type { Bookshelf, CollectionScope } from "../domain/types";

export interface ThemeScopeSelectProps {
  collectionScope: CollectionScope;
  collectionBookshelfId: string;
  bookshelves: readonly Bookshelf[];
  gamesCount: number;
  wishlistCount?: number;
  unfiledCount: number;
  shelfCounts: Readonly<Record<string, number>>;
  onSelectScope: (scope: CollectionScope, bookshelfId?: string) => void;
}

export function ThemeScopeSelect({
  collectionScope,
  collectionBookshelfId,
  bookshelves,
  gamesCount,
  wishlistCount = 0,
  unfiledCount,
  shelfCounts,
  onSelectScope
}: ThemeScopeSelectProps) {
  const value = collectionScope === "shelf" ? `shelf:${collectionBookshelfId}` : collectionScope;
  return (
    <select
      className="collection-scope-select"
      aria-label="当前游戏分类"
      value={value}
      onChange={(event) => {
        const next = event.target.value;
        if (next.startsWith("shelf:")) onSelectScope("shelf", next.slice(6));
        else if (next === "wishlist") onSelectScope("wishlist");
        else if (next === "unfiled") onSelectScope("unfiled");
        else onSelectScope("all");
      }}
    >
      <option value="all">全部游戏 · {gamesCount}</option>
      {wishlistCount > 0 && <option value="wishlist">想玩清单 · {wishlistCount}</option>}
      {unfiledCount > 0 && <option value="unfiled">未分类 · {unfiledCount}</option>}
      {bookshelves.map((shelf) => (
        <option key={shelf.id} value={`shelf:${shelf.id}`}>
          {shelf.name} · {shelfCounts[shelf.id] ?? 0}
        </option>
      ))}
    </select>
  );
}
