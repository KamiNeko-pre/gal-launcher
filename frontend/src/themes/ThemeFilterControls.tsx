import { ArrowDownUp } from "lucide-react";
import { COLLECTION_SORT_OPTIONS } from "../domain/collectionOrder";
import {
  GAME_STATUSES,
  type CollectionSort,
  type CollectionSortDirection,
  type GameStatus
} from "../domain/types";

export interface ThemeFilterControlsProps {
  statusFilter: GameStatus | "全部";
  onStatusFilterChange: (status: GameStatus | "全部") => void;
  collectionSort: CollectionSort;
  onCollectionSortChange: (sort: CollectionSort) => void;
  collectionSortDirection: CollectionSortDirection;
  onToggleSortDirection: () => void;
  className?: string;
}

/** Shared status-filter and sort controls used across all 6 theme collection views and CategoriesOverlay. */
export function ThemeFilterControls({
  statusFilter,
  onStatusFilterChange,
  collectionSort,
  onCollectionSortChange,
  collectionSortDirection,
  onToggleSortDirection,
  className
}: ThemeFilterControlsProps) {
  return (
    <div className={className ? `theme-filter-controls ${className}` : "theme-filter-controls"}>
      <select
        className="collection-sort theme-status-select"
        aria-label="状态筛选"
        value={statusFilter}
        onChange={(event) => onStatusFilterChange(event.target.value as GameStatus | "全部")}
      >
        <option value="全部">全部状态</option>
        {GAME_STATUSES.map((status) => (
          <option key={status} value={status}>
            {status}
          </option>
        ))}
      </select>
      <select
        className="collection-sort"
        aria-label="书架排序"
        value={collectionSort}
        onChange={(event) => onCollectionSortChange(event.target.value as CollectionSort)}
      >
        {COLLECTION_SORT_OPTIONS.map((option) => (
          <option key={option.value} value={option.value}>
            {option.label}
          </option>
        ))}
      </select>
      <button
        type="button"
        className="collection-sort-direction"
        aria-label="切换排序方向"
        onClick={onToggleSortDirection}
      >
        <ArrowDownUp size={14} aria-hidden="true" />
        {collectionSortDirection === "asc" ? "升序" : "降序"}
      </button>
    </div>
  );
}
