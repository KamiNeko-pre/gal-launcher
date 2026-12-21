import { useCallback, useEffect, useState } from "react";
import { COLLECTION_REORDER_TYPE } from './drag-payload';

/**
 * Plan T07: manual reordering for a collection grid, shared by every view that
 * renders one.
 *
 * The sort dropdown lives in more than one place, which is exactly how
 * "手动排序" ended up selectable in one view and unreachable in another. The
 * drag handlers and the keyboard equivalent therefore live here too, so the
 * views cannot disagree about what reordering means.
 *
 * Both paths call the same `reorderVisibleGames`, which rewrites only the slots
 * the visible ids occupy -- reordering inside a filter never disturbs the games
 * that are currently hidden.
 */
export function useManualReorder<T extends { id: string }>({
  games,
  sort,
  disabled = false,
  itemAttribute = 'data-game-id',
  reorder
}: {
  games: T[];
  sort: string;
  disabled?: boolean;
  itemAttribute?: 'data-game-id' | 'data-shelf-id';
  reorder: (visibleIdsAfter: string[]) => void;
}) {
  // A successful reorder switches the controller to manual order. Merely
  // starting or cancelling a drag must leave the current sort untouched.
  const reorderable = !disabled;
  const [draggingId, setDraggingId] = useState<string | null>(null);
  const [dropTargetId, setDropTargetId] = useState<string | null>(null);
  const [pendingFocusId, setPendingFocusId] = useState<string | null>(null);

  // Focus has to be restored after React commits the new order. Doing it in a
  // rAF runs before the commit, so the element found is the one about to be
  // replaced and focus is silently lost -- which stops a held arrow key from
  // moving the same card twice.
  useEffect(() => {
    if (!pendingFocusId) return;
    const card = document.querySelector<HTMLElement>(`[${itemAttribute}="${CSS.escape(pendingFocusId)}"]`);
    card?.focus();
    setPendingFocusId(null);
  }, [pendingFocusId, games, itemAttribute]);

  const move = useCallback((sourceId: string, targetId: string) => {
    if (!sourceId || sourceId === targetId) return;
    const ids = games.map(game => game.id);
    const from = ids.indexOf(sourceId);
    const at = ids.indexOf(targetId);
    if (from < 0 || at < 0) return;
    ids.splice(at, 0, ids.splice(from, 1)[0]);
    reorder(ids);
  }, [games, reorder]);

  const cardProps = (gameId: string) => ({
    draggable: reorderable || undefined,
    onDragStart: reorderable ? (event: React.DragEvent) => {
      setDraggingId(gameId);
      event.dataTransfer.effectAllowed = "move";
      // Chromium and Firefox both refuse to start a drag with no payload.
      event.dataTransfer.setData("text/plain", gameId);
      event.dataTransfer.setData(COLLECTION_REORDER_TYPE, gameId);
    } : undefined,
    onDragOver: reorderable ? (event: React.DragEvent) => {
      if (!event.dataTransfer.types.includes(COLLECTION_REORDER_TYPE)) return;
      event.preventDefault();
      event.dataTransfer.dropEffect = "move";
      setDropTargetId(gameId);
    } : undefined,
    onDragLeave: reorderable ? () => setDropTargetId(current => current === gameId ? null : current) : undefined,
    onDrop: reorderable ? (event: React.DragEvent) => {
      if (!event.dataTransfer.types.includes(COLLECTION_REORDER_TYPE)) return;
      event.preventDefault();
      const sourceId = event.dataTransfer.getData("text/plain") || draggingId;
      setDraggingId(null);
      setDropTargetId(null);
      if (sourceId) move(sourceId, gameId);
    } : undefined,
    onDragEnd: reorderable ? () => { setDraggingId(null); setDropTargetId(null); } : undefined,
    onKeyDown: reorderable ? (event: React.KeyboardEvent) => {
      // Keyboard equivalent of the drag. Only the two reorder keys are
      // intercepted, so Space and Enter still open the game.
      if (event.key !== "ArrowLeft" && event.key !== "ArrowRight") return;
      const ids = games.map(item => item.id);
      const from = ids.indexOf(gameId);
      const to = from + (event.key === "ArrowLeft" ? -1 : 1);
      if (from < 0 || to < 0 || to >= ids.length) return;
      event.preventDefault();
      ids.splice(to, 0, ids.splice(from, 1)[0]);
      reorder(ids);
      setPendingFocusId(gameId);
    } : undefined
  });

  const classNameFor = (gameId: string, base: string) => [
    base,
    draggingId === gameId ? "dragging" : "",
    dropTargetId === gameId ? "drop-target" : ""
  ].filter(Boolean).join(" ");

  return { reorderable, cardProps, classNameFor };
}
