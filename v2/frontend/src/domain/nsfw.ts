import type { Game, NsfwMode, PrivacySettings } from "./types";

export const DEFAULT_PRIVACY_SETTINGS: PrivacySettings = {
  nsfwMode: "off",
  hoverReveal: true
};

export function normalizePrivacySettings(input?: Partial<PrivacySettings> | null): PrivacySettings {
  const rawMode = String(input?.nsfwMode || "").trim();
  const nsfwMode: NsfwMode =
    rawMode === "blur-r18" || rawMode === "blur-all" || rawMode === "hide-r18" ? rawMode : "off";
  const hoverReveal = typeof input?.hoverReveal === "boolean" ? input.hoverReveal : true;
  return { nsfwMode, hoverReveal };
}

const NSFW_TAG_PATTERN =
  /^(?:r-?18|18\+|18禁|成人向?|抜作|拔作|官能|黄油|里番|h-?game|nsfw|eroge|adult|sexual\s*content|explicit|hentai|エロゲ|アダルト|工口|拔|纯拔|重口|凌辱|ntr|催眠)$/i;

const NSFW_TAG_SUBSTRING_PATTERN = /(?:r-?18|18禁|18\+|成人|拔作|抜作|eroge|nsfw|hentai|エロゲ|アダルト)/i;

/**
 * Resolves whether a game is classified as R18/NSFW:
 * - Explicit user/provider `game.nsfw === true` -> true
 * - Explicit user `game.nsfw === false` -> false (SFW exemption)
 * - Otherwise auto-detected from metadata source (`dlsite`) or adult tags.
 */
export function isGameNsfw(
  game: Pick<Game, "nsfw" | "tags" | "metadataSource"> | null | undefined
): boolean {
  if (!game) return false;
  if (game.nsfw === true) return true;
  if (game.nsfw === false) return false;
  if (String(game.metadataSource || "").trim().toLowerCase() === "dlsite") {
    return true;
  }
  const tags = Array.isArray(game.tags) ? game.tags : [];
  for (const raw of tags) {
    const t = String(raw || "").trim();
    if (!t) continue;
    if (NSFW_TAG_PATTERN.test(t) || NSFW_TAG_SUBSTRING_PATTERN.test(t)) {
      return true;
    }
  }
  return false;
}

export function isDiscoverItemNsfw(item: { source?: string; tags?: string[] } | null | undefined): boolean {
  if (!item) return false;
  if (String(item.source || "").trim().toLowerCase() === "dlsite") return true;
  const tags = Array.isArray(item.tags) ? item.tags : [];
  return tags.some((t) => NSFW_TAG_PATTERN.test(String(t || "").trim()) || NSFW_TAG_SUBSTRING_PATTERN.test(String(t || "").trim()));
}

export function isGameManuallyBlurred(game: Pick<Game, "nsfw"> | null | undefined): boolean {
  return game?.nsfw === true;
}

export function isGameEffectivelyBlurred(
  game: Pick<Game, "nsfw" | "tags" | "metadataSource"> | null | undefined,
  privacy: PrivacySettings,
  bossPrivacyActive: boolean
): boolean {
  if (!game) return false;
  const mode = resolveEffectiveNsfwMode(privacy, bossPrivacyActive);
  if (mode === "blur-all") return true;
  if (game.nsfw === true) return true;
  if (mode === "blur-r18" || mode === "hide-r18") {
    return isGameNsfw(game);
  }
  return false;
}

export function resolveEffectiveNsfwMode(privacy: PrivacySettings, bossPrivacyActive: boolean): NsfwMode {
  if (bossPrivacyActive) return "blur-all";
  return privacy.nsfwMode;
}

export function resolveEffectiveHoverReveal(privacy: PrivacySettings, bossPrivacyActive: boolean): boolean {
  // Panic / boss-key shield disables hover reveal so mouse movement never accidentally exposes art.
  if (bossPrivacyActive) return false;
  return privacy.hoverReveal;
}

export function syncNsfwDocumentAttributes(privacy: PrivacySettings, bossPrivacyActive: boolean): void {
  if (typeof document === "undefined" || !document.documentElement) return;
  const mode = resolveEffectiveNsfwMode(privacy, bossPrivacyActive);
  const hover = resolveEffectiveHoverReveal(privacy, bossPrivacyActive);
  document.documentElement.dataset.nsfwMode = mode;
  document.documentElement.dataset.nsfwHover = hover ? "true" : "false";
}
