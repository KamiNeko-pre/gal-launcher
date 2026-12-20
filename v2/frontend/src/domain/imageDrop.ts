import { isCollectionReorderDrag } from "../domain/dragProtocol";

const IMAGE_EXT_RE = /\.(png|jpe?g|webp|bmp|gif|ico|avif)$/i;

/**
 * Extracts a dropped local image path from HTML5 DragEvent DataTransfer while
 * ignoring internal collection-reorder drags.
 */
export function extractDroppedImagePath(dataTransfer: DataTransfer | null | undefined): string | null {
  if (!dataTransfer || isCollectionReorderDrag(dataTransfer)) return null;

  const files = Array.from(dataTransfer.files || []);
  for (const file of files) {
    const filePath = (file as File & { path?: unknown }).path;
    if (typeof filePath === "string" && filePath.trim() && (IMAGE_EXT_RE.test(filePath) || file.type.startsWith("image/"))) {
      return filePath.trim();
    }
  }

  const uriList = dataTransfer.getData("text/uri-list") || "";
  for (const line of uriList.split(/\r?\n/)) {
    const trimmed = line.trim();
    if (!trimmed || trimmed.startsWith("#")) continue;
    if (trimmed.startsWith("file:///")) {
      const decoded = decodeURIComponent(trimmed.slice(8)).replaceAll("/", "\\");
      if (IMAGE_EXT_RE.test(decoded)) return decoded;
    }
  }

  return null;
}

/**
 * Returns true when a DataTransfer carries external files or file URIs
 * (used to surface clear feedback when a dropped item is not a supported image).
 */
export function hasExternalDropPayload(dataTransfer: DataTransfer | null | undefined): boolean {
  if (!dataTransfer || isCollectionReorderDrag(dataTransfer)) return false;
  if (dataTransfer.files && dataTransfer.files.length > 0) return true;
  const uriList = dataTransfer.getData?.("text/uri-list") || "";
  return uriList.split(/\r?\n/).some((line) => {
    const trimmed = line.trim();
    return Boolean(trimmed && !trimmed.startsWith("#"));
  });
}
