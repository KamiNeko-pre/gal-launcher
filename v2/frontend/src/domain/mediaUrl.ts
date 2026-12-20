export const MEDIA_THUMB_WIDTH = 480;
export const MEDIA_HERO_WIDTH = 1600;

export type MediaVariant = "thumb" | "hero" | "raw";

const DIRECT_URL_RE = /^(?:https?:|data:|blob:)/i;
const SHA256_HASH_RE = /^(?:sha256:)?([a-f0-9]{64})(?:\.[a-z0-9]+)?$/i;

function normalizeLocalPath(source: string): string {
  return source.trim();
}

function buildVariantPath(variant: MediaVariant, source: string, width?: number): string {
  const trimmed = normalizeLocalPath(source);
  if (!trimmed) return "";
  if (DIRECT_URL_RE.test(trimmed)) return trimmed;
  if (trimmed.startsWith("/media/")) return trimmed;

  const hashMatch = SHA256_HASH_RE.exec(trimmed);
  if (hashMatch) {
    const hash = hashMatch[1].toLowerCase();
    if (variant === "raw") return `/media/raw/${hash}`;
    const targetWidth = width ?? (variant === "hero" ? MEDIA_HERO_WIDTH : MEDIA_THUMB_WIDTH);
    return `/media/${variant}/${hash}?w=${targetWidth}`;
  }

  const params = new URLSearchParams({ path: trimmed });
  if (variant !== "raw") {
    params.set("w", String(width ?? (variant === "hero" ? MEDIA_HERO_WIDTH : MEDIA_THUMB_WIDTH)));
  }
  return `/media/${variant}?${params.toString()}`;
}

export function thumbMediaUrl(source: string | null | undefined, width = MEDIA_THUMB_WIDTH): string {
  return source ? buildVariantPath("thumb", source, width) : "";
}

export function heroMediaUrl(source: string | null | undefined, width = MEDIA_HERO_WIDTH): string {
  return source ? buildVariantPath("hero", source, width) : "";
}

export function rawMediaUrl(source: string | null | undefined): string {
  return source ? buildVariantPath("raw", source) : "";
}

export function selectGameThumbUrl(game: { coverPath?: string; backgroundPath?: string } | null | undefined): string {
  if (!game) return "";
  return thumbMediaUrl(game.coverPath || game.backgroundPath || "");
}

export function selectGameHeroUrl(game: { coverPath?: string; backgroundPath?: string } | null | undefined): string {
  if (!game) return "";
  return heroMediaUrl(game.backgroundPath || game.coverPath || "");
}
