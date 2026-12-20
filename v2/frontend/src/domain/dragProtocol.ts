export const COLLECTION_REORDER_TYPE = "application/x-gal-launcher-collection-reorder";

export function isCollectionReorderDrag(data: Pick<DataTransfer, "types"> | null | undefined): boolean {
  if (!data?.types) return false;
  return Array.from(data.types).includes(COLLECTION_REORDER_TYPE);
}

/**
 * Returns true only for external OS file drops. Internal card/cover drags carry
 * `COLLECTION_REORDER_TYPE` (and browsers may also include `Files` when dragging
 * an image element), so they must never trigger the global OS file-import overlay.
 */
export function isExternalFileDrag(data: Pick<DataTransfer, "types"> | null | undefined): boolean {
  if (!data?.types) return false;
  const types = Array.from(data.types);
  return types.includes("Files") && !types.includes(COLLECTION_REORDER_TYPE);
}

export function setCollectionReorderPayload(dataTransfer: DataTransfer, itemId: string): void {
  dataTransfer.effectAllowed = "move";
  dataTransfer.setData("text/plain", itemId);
  dataTransfer.setData(COLLECTION_REORDER_TYPE, itemId);
}

export function readCollectionReorderPayload(dataTransfer: DataTransfer): string {
  return (
    dataTransfer.getData(COLLECTION_REORDER_TYPE) ||
    dataTransfer.getData("text/plain") ||
    ""
  );
}
