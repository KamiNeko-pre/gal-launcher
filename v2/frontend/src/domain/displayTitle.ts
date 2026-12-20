import type { DisplayTitlePreference, Game } from "./types";

/**
 * Script detected from characters present in a title string.
 * Pure Han ideographs are classified as "cjk" rather than "chinese" so
 * Japanese kanji-only titles (e.g. "銀色", "謎研究") are never misclassified
 * as Chinese without an explicit provider language field.
 */
export type DetectedTitleScript = "chinese" | "japanese" | "korean" | "latin" | "cjk" | "unknown";

export interface TitleCandidate {
  title: string;
  language: DetectedTitleScript;
  explicit: boolean;
}

export type TitleSource =
  | Pick<
      Game,
      | "title"
      | "originalTitle"
      | "titleAliases"
      | "localizedTitles"
      | "metadataManualFields"
      | "preferProviderName"
    >
  | {
      title?: string | null;
      originalTitle?: string | null;
      titleAliases?: Game["titleAliases"] | null;
      localizedTitles?: Game["localizedTitles"];
      metadataManualFields?: string[] | null;
      preferProviderName?: boolean;
    };

const KANA = /[\u3040-\u30ff]/;
const HANGUL = /[\uac00-\ud7af\uffa0-\uffd7]/;
const HAN = /[\u3400-\u9fff]/;
const LATIN = /[A-Za-z]/;

const EXPLICIT_LANGUAGE_MAP: Record<string, DetectedTitleScript> = {
  zh: "chinese",
  "zh-cn": "chinese",
  "zh-hans": "chinese",
  "zh-tw": "chinese",
  "zh-hant": "chinese",
  chinese: "chinese",
  ja: "japanese",
  jp: "japanese",
  japanese: "japanese",
  ko: "korean",
  kr: "korean",
  korean: "korean",
  en: "latin",
  english: "latin",
  latin: "latin"
};

function clean(value: string | null | undefined): string {
  return typeof value === "string" ? value.trim() : "";
}

/**
 * Classifies a title by its script. Kana settles Japanese; Hangul settles Korean;
 * Han ideographs without kana stay ambiguous ("cjk") instead of claiming Chinese.
 */
export function titleLanguage(value: string | null | undefined): DetectedTitleScript {
  const text = clean(value);
  if (!text) return "unknown";
  if (KANA.test(text)) return "japanese";
  if (HANGUL.test(text)) return "korean";
  if (HAN.test(text)) return "cjk";
  if (LATIN.test(text)) return "latin";
  return "unknown";
}

function normalizeExplicitLanguage(language?: string): DetectedTitleScript | null {
  const key = clean(language).toLowerCase();
  return key ? EXPLICIT_LANGUAGE_MAP[key] ?? null : null;
}

/**
 * Collects every candidate name for a game, preserving explicit provider language
 * tags (`localizedTitles`, `titleAliases[].language`) and upgrading untagged
 * duplicates when an explicit provider language field matches the same text.
 */
export function titleCandidates(game: TitleSource | null | undefined): TitleCandidate[] {
  if (!game) return [];
  const out: TitleCandidate[] = [];
  const byKey = new Map<string, TitleCandidate>();

  const push = (value: string | null | undefined, explicitLanguage?: string) => {
    const text = clean(value);
    if (!text) return;
    const dedupeKey = text.toLowerCase();
    const mapped = normalizeExplicitLanguage(explicitLanguage);
    const existing = byKey.get(dedupeKey);
    if (existing) {
      if (mapped && !existing.explicit) {
        existing.language = mapped;
        existing.explicit = true;
      }
      return;
    }
    const candidate: TitleCandidate = {
      title: text,
      language: mapped ?? titleLanguage(text),
      explicit: mapped !== null
    };
    byKey.set(dedupeKey, candidate);
    out.push(candidate);
  };

  push(game.title);
  push(game.originalTitle);
  push(game.localizedTitles?.zh, "zh");
  push(game.localizedTitles?.ja, "ja");
  push(game.localizedTitles?.en, "en");

  for (const alias of game.titleAliases ?? []) {
    if (typeof alias === "string") {
      push(alias);
    } else if (alias && typeof alias === "object") {
      push(alias.title, alias.language);
    }
  }
  return out;
}

/**
 * Resolves the display title according to preference, respecting manual user edits
 * and explicit provider language fields without ever mutating stored fields.
 */
export function resolveDisplayTitle(
  game: TitleSource | null | undefined,
  preference: DisplayTitlePreference = "chinese"
): string {
  const candidates = titleCandidates(game);
  if (!candidates.length || !game) return "";

  const userRenamed =
    Array.isArray(game.metadataManualFields) && game.metadataManualFields.includes("title");
  if (userRenamed && !game.preferProviderName) {
    return clean(game.title) || candidates[0].title;
  }

  const pick = (predicate: (candidate: TitleCandidate) => boolean): string => {
    const found = candidates.find(predicate);
    return found ? found.title : "";
  };

  if (preference === "original") {
    return (
      clean(game.originalTitle) ||
      clean(game.localizedTitles?.ja) ||
      pick((c) => c.language === "japanese" || c.language === "korean") ||
      pick((c) => c.language === "chinese") ||
      pick((c) => c.language === "cjk") ||
      pick((c) => c.language === "latin") ||
      candidates[0].title
    );
  }

  if (preference === "english") {
    return (
      clean(game.localizedTitles?.en) ||
      pick((c) => c.explicit && c.language === "latin") ||
      pick((c) => c.language === "latin") ||
      pick((c) => c.language === "chinese") ||
      pick((c) => c.language === "cjk") ||
      pick((c) => c.language === "japanese" || c.language === "korean") ||
      candidates[0].title
    );
  }

  if (preference === "chinese") {
    const primaryTitle = clean(game.title);
    const primaryScript = titleLanguage(primaryTitle);
    const primaryIsNonOriginalCjk =
      Boolean(primaryTitle) &&
      primaryTitle !== clean(game.originalTitle) &&
      (primaryScript === "cjk" || primaryScript === "chinese");

    return (
      clean(game.localizedTitles?.zh) ||
      pick((c) => c.explicit && c.language === "chinese") ||
      (primaryIsNonOriginalCjk ? primaryTitle : "") ||
      pick((c) => c.language === "chinese") ||
      pick((c) => c.language === "japanese" || c.language === "korean") ||
      pick((c) => c.language === "latin") ||
      candidates[0].title
    );
  }

  return clean(game.title) || candidates[0].title;
}

/** Sort key synchronized with the rendered display title. */
export function displaySortKey(
  game: TitleSource | null | undefined,
  preference: DisplayTitlePreference = "chinese"
): string {
  return resolveDisplayTitle(game, preference).toLocaleLowerCase();
}

/** Every candidate title lowercased for alias-inclusive search. */
export function searchTitleHaystack(game: TitleSource | null | undefined): string[] {
  return titleCandidates(game).map((candidate) => candidate.title.toLocaleLowerCase());
}

const titleInitialCollator = new Intl.Collator("zh-Hans-CN-u-co-pinyin", {
  numeric: true,
  sensitivity: "base"
});

const PINYIN_INITIAL_ANCHORS = [
  ["A", "阿"], ["B", "八"], ["C", "擦"], ["D", "大"], ["E", "额"], ["F", "发"],
  ["G", "嘎"], ["H", "哈"], ["J", "家"], ["K", "卡"], ["L", "拉"], ["M", "妈"],
  ["N", "那"], ["O", "欧"], ["P", "怕"], ["Q", "七"], ["R", "然"], ["S", "撒"],
  ["T", "他"], ["W", "哇"], ["X", "西"], ["Y", "亚"], ["Z", "杂"]
] as const;

/** Index bucket initial (0-9, A-Z, or #) for catalog cards. */
export function titleInitial(value: string | null | undefined): string {
  const first = [...clean(value)].find((character) => /[\p{L}\p{N}]/u.test(character)) || "";
  if (!first) return "#";
  if (/\d/u.test(first)) return "0-9";
  if (/^[A-Za-z]$/u.test(first)) return first.toUpperCase();
  if (/^[\u3400-\u9fff]$/u.test(first)) {
    let current = "#";
    for (const [initial, anchor] of PINYIN_INITIAL_ANCHORS) {
      if (titleInitialCollator.compare(first, anchor) >= 0) current = initial;
      else break;
    }
    return current;
  }
  return "#";
}
