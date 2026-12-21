/**
 * Plan T14 / LANG-01..04: which title the launcher shows.
 *
 * The rules, in the order they matter:
 *  - A title the user typed by hand wins. It is theirs, not the provider's.
 *  - Otherwise the global display-language preference picks among the saved
 *    titles and aliases, falling back when the preferred one is missing.
 *  - Choosing "show the provider's name" must never overwrite what is stored.
 *
 * Missing values are the normal case, not an error: a lot of titles exist in
 * only one language.
 */

export type DisplayTitlePreference = "chinese" | "original" | "english";

/** A title's detected script, which is not the same as the display preference. */
export type DetectedTitleLanguage = "chinese" | "japanese" | "korean" | "latin" | "unknown";

export interface TitleCandidate {
  title: string;
  language: DetectedTitleLanguage;
  /** Set when the user typed this themselves. Wins over everything else. */
  manual?: boolean;
}

export interface TitleSource {
  title?: string | null;
  originalTitle?: string | null;
  titleAliases?: Array<string | { title: string; language?: string }> | null;
  localizedTitles?: { zh?: string; ja?: string; en?: string };
  /** Field names the user has edited by hand; see metadataManualFields. */
  metadataManualFields?: string[] | null;
  /** True when the provider's own name should be shown even if the user renamed it. */
  preferProviderName?: boolean;
}

// Kana first: Japanese titles are written with kanji, and kanji sit in the same
// Unicode block as Chinese, so testing for CJK ideographs first would classify
// "雨港の謎" as Chinese. Kana only appear in Japanese, so they settle it.
const KANA = /[\u3040-\u30ff]/;
const HANGUL = /[\uac00-\ud7af\uffa0-\uffd7]/;
const HAN = /[\u3400-\u9fff]/;
const LATIN = /[A-Za-z]/;

export function titleLanguage(value: string | null | undefined): DetectedTitleLanguage {
  const text = typeof value === "string" ? value.trim() : "";
  if (!text) return "unknown";
  if (KANA.test(text)) return "japanese";
  if (HANGUL.test(text)) return "korean";
  if (HAN.test(text)) return "chinese";
  if (LATIN.test(text)) return "latin";
  return "unknown";
}

function clean(value: string | null | undefined): string {
  return typeof value === "string" ? value.trim() : "";
}

/**
 * Every name that could be shown or searched, tagged with its language.
 * Aliases are included so search and the list can cover them (LANG-03).
 */
export function titleCandidates(game: TitleSource): TitleCandidate[] {
  const out: TitleCandidate[] = [];
  const seen = new Set<string>();
  const push = (value: string | null | undefined, language?: string) => {
    const text = clean(value);
    if (!text || seen.has(text.toLowerCase())) return;
    seen.add(text.toLowerCase());
    const known: Record<string, DetectedTitleLanguage> = { zh: 'chinese', ja: 'japanese', en: 'latin', chinese: 'chinese', japanese: 'japanese', korean: 'korean', english: 'latin', latin: 'latin' };
    out.push({ title: text, language: known[language || ''] || 'unknown' });
  };

  push(game.title);
  push(game.originalTitle);
  push(game.localizedTitles?.zh, 'zh');
  push(game.localizedTitles?.ja, 'ja');
  push(game.localizedTitles?.en, 'en');
  for (const alias of game.titleAliases || []) {
    if (typeof alias === 'string') push(alias);
    else push(alias?.title, alias?.language);
  }
  return out;
}

/** The name to show, following the plan's ordering. */
export function resolveDisplayTitle(game: TitleSource, preference: DisplayTitlePreference = "chinese"): string {
  const candidates = titleCandidates(game);
  if (!candidates.length) return "";

  // A renamed title is the user's, so it wins unless they explicitly asked for
  // the provider's name. Even then the stored value must stay untouched.
  const userRenamed = (game.metadataManualFields || []).includes("title");
  if (userRenamed && !game.preferProviderName) return candidates[0].title;

  const pick = (predicate: (candidate: TitleCandidate) => boolean) => {
    // Later candidates come from aliases, so prefer the earliest match to keep
    // the main title winning over a stray alias.
    const found = candidates.filter(predicate);
    return found.length ? found[0].title : "";
  };

  if (preference === "original") {
    return clean(game.originalTitle)
      || clean(game.localizedTitles?.ja)
      || pick(c => c.language === "japanese" || c.language === "korean")
      || pick(c => c.language === "chinese")
      || pick(c => c.language === "latin")
      || candidates[0].title;
  }
  if (preference === "english") {
    return clean(game.localizedTitles?.en)
      || pick(c => c.language === "latin")
      || pick(c => c.language === "chinese")
      || pick(c => c.language === "japanese" || c.language === "korean")
      || candidates[0].title;
  }
  if (preference === "chinese") {
    return clean(game.localizedTitles?.zh)
      || pick(c => c.language === "chinese")
      || pick(c => c.language === "japanese" || c.language === "korean")
      || pick(c => c.language === "latin")
      || candidates[0].title;
  }
  // An unknown preference must not silently reorder the library; showing the
  // title as stored is the least surprising thing to do.
  return candidates[0].title;
}

/**
 * What a sort key should use. LANG-03 requires sorting to follow the same name
 * the list shows, otherwise the order looks random next to the labels.
 */
export function displaySortKey(game: TitleSource, preference: DisplayTitlePreference = "chinese"): string {
  return resolveDisplayTitle(game, preference).toLocaleLowerCase();
}

/** Every name that should match a search, regardless of display language. */
export function searchTitleHaystack(game: TitleSource): string[] {
  return titleCandidates(game).map(candidate => candidate.title.toLocaleLowerCase());
}
