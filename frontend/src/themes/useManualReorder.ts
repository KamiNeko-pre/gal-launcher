import type React from "react";
import { useCallback, useEffect, useState } from "react";
import { moveInOrder } from "../domain/collectionOrder";
import {
  isCollectionReorderDrag,
  readCollectionReorderPayload,
  setCollectionReorderPayload
} from "../domain/dragProtocol";

export function useManualReorder<T extends { id: string }>({
  games,
  disabled = false,
  itemAttribute = "data-game-id",
  reorder
}: {
  games: readonly T[];
  sort?: string;
  disabled?: boolean;
  itemAttribute?: "data-game-id" | "data-shelf-id";
  reorder: (visibleIdsAfter: string[]) => void;
}) {
  const reorderable = !disabled;
  const [draggingId, setDraggingId] = useState<string | null>(null);
  const [dropTargetId, setDropTargetId] = useState<string | null>(null);
  const [pendingFocusId, setPendingFocusId] = useState<string | null>(null);

  useEffect(() => {
    if (!pendingFocusId) return;
    const card = document.querySelector<HTMLElement>(
      `[${itemAttribute}="${CSS.escape(pendingFocusId)}"]`
    );
    card?.focus();
    setPendingFocusId(null);
  }, [pendingFocusId, games, itemAttribute]);

  const move = useCallback(
    (sourceId: string, targetId: string) => {
      if (!sourceId || sourceId === targetId) return;
      const ids = games.map((game) => game.id);
      if (!ids.includes(sourceId) || !ids.includes(targetId)) return;
      const next = moveInOrder(ids, sourceId, targetId);
      reorder(next);
    },
    [games, reorder]
  );

  const cardProps = (gameId: string) => ({
    draggable: reorderable || undefined,
    onDragStart: reorderable
      ? (event: React.DragEvent) => {
          setDraggingId(gameId);
          setCollectionReorderPayload(event.dataTransfer, gameId);
        }
      : undefined,
    onDragOver: reorderable
      ? (event: React.DragEvent) => {
          if (!isCollectionReorderDrag(event.dataTransfer)) return;
          event.preventDefault();
          event.dataTransfer.dropEffect = "move";
          setDropTargetId(gameId);
        }
      : undefined,
    onDragLeave: reorderable
      ? () => setDropTargetId((current) => (current === gameId ? null : current))
      : undefined,
    onDrop: reorderable
      ? (event: React.DragEvent) => {
          if (!isCollectionReorderDrag(event.dataTransfer)) return;
          event.preventDefault();
          const sourceId = readCollectionReorderPayload(event.dataTransfer) || draggingId;
          setDraggingId(null);
          setDropTargetId(null);
          if (sourceId) move(sourceId, gameId);
        }
      : undefined,
    onDragEnd: reorderable
      ? () => {
          setDraggingId(null);
          setDropTargetId(null);
        }
      : undefined,
    onKeyDown: reorderable
      ? (event: React.KeyboardEvent) => {
          if (event.key !== "ArrowLeft" && event.key !== "ArrowRight") return;
          const ids = games.map((item) => item.id);
          const from = ids.indexOf(gameId);
          const to = from + (event.key === "ArrowLeft" ? -1 : 1);
          if (from < 0 || to < 0 || to >= ids.length) return;
          event.preventDefault();
          reorder(moveInOrder(ids, gameId, ids[to]));
          setPendingFocusId(gameId);
        }
      : undefined
  });

  const classNameFor = (gameId: string, base: string) =>
    [base, draggingId === gameId ? "dragging" : "", dropTargetId === gameId ? "drop-target" : ""]
      .filter(Boolean)
      .join(" ");

  return { reorderable, cardProps, classNameFor };
}
