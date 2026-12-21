import type { ResolvedBookmarkURL } from "./serviceTypes";

const SEARCH_QUERY_PARAM_KEYS = [
  "q",
  "query",
  "keyword",
  "keywords",
  "kw",
  "search",
  "search_query",
  "searchquery",
  "term",
  "text",
  "wd",
  "word",
  "s",
  "sq",
  "title",
  "name",
  "key",
  "k",
  "find"
];

const PAGINATION_PARAM_KEYS = new Set(["page", "p", "pg", "offset", "start", "pn", "cursor"]);
const BOOKMARK_PLACEHOLDER_TOKEN = "GAL_BOOKMARK_QUERY_PLACEHOLDER_TOKEN";

const KNOWN_SITE_RULES: readonly { domains: readonly string[]; name: string; urlTemplate: string }[] = [
  { domains: ["vndb.org"], name: "VNDB", urlTemplate: "https://vndb.org/v?sq={originalTitle}" },
  { domains: ["bgm.tv", "bangumi.tv", "chii.in"], name: "Bangumi", urlTemplate: "https://bgm.tv/subject_search/{title}?cat=4" },
  { domains: ["ymgal.games"], name: "月幕 Galgame", urlTemplate: "https://www.ymgal.games/search?type=ga&keyword={title}" },
  { domains: ["store.steampowered.com", "steampowered.com"], name: "Steam", urlTemplate: "https://store.steampowered.com/search/?term={title}" },
  { domains: ["getchu.com"], name: "Getchu", urlTemplate: "https://www.getchu.com/php/search.phtml?search_keyword={originalTitle}" },
  {
    domains: ["erogamescape.dyndns.org", "erogamescape.org"],
    name: "ErogameScape",
    urlTemplate:
      "https://erogamescape.dyndns.org/~ap2/ero/toukei_kaiseki/kensaku.php?category=game&word_category=name&word={originalTitle}&mode=normal"
  },
  { domains: ["moegirl.org.cn"], name: "萌娘百科", urlTemplate: "https://zh.moegirl.org.cn/index.php?search={title}" },
  { domains: ["itch.io"], name: "itch.io", urlTemplate: "https://itch.io/search?q={originalTitle}" },
  { domains: ["github.com"], name: "GitHub", urlTemplate: "https://github.com/search?q={originalTitle}&type=repositories" }
];

function hostHasDomain(host: string, suffix: string): boolean {
  const h = host.toLowerCase();
  return h === suffix || h.endsWith(`.${suffix}`);
}

function preferChinesePlaceholder(host: string): boolean {
  return (
    hostHasDomain(host, "bgm.tv") ||
    hostHasDomain(host, "bangumi.tv") ||
    hostHasDomain(host, "ymgal.games") ||
    hostHasDomain(host, "moegirl.org.cn")
  );
}

function deriveSiteName(url: URL): string {
  if (hostHasDomain(url.hostname, "dlsite.com")) return "DLsite";
  if (hostHasDomain(url.hostname, "wikipedia.org")) return "Wikipedia";
  for (const rule of KNOWN_SITE_RULES) {
    if (rule.domains.some((dom) => hostHasDomain(url.hostname, dom))) {
      return rule.name;
    }
  }
  const host = url.hostname.toLowerCase().replace(/^www\./, "");
  const base = host.split(".")[0] || host;
  return base ? base.charAt(0).toUpperCase() + base.slice(1) : "自定义书签";
}

function normalizeHttpUrl(raw: string): URL {
  const trimmed = raw.trim();
  if (!trimmed) {
    throw new Error("请输入要解析的网址");
  }
  const withScheme = trimmed.includes("://") ? trimmed : `https://${trimmed}`;
  const parsed = new URL(withScheme);
  if (parsed.protocol !== "http:" && parsed.protocol !== "https:") {
    throw new Error("仅支持 http:// 或 https:// 网址");
  }
  if (!parsed.hostname) {
    throw new Error("网址缺少有效域名");
  }
  return parsed;
}

/**
 * Offline/local URL-to-search-template parser mirroring backend bookmark_resolver.go
 * (covers already-templated URLs, search query parameters, search path segments, and known sites).
 */
export function resolveBookmarkUrlOffline(rawUrl: string): ResolvedBookmarkURL {
  const parsed = normalizeHttpUrl(rawUrl);
  const placeholder = preferChinesePlaceholder(parsed.hostname) ? "{title}" : "{originalTitle}";

  if (/\{(title|originalTitle|developer|query|keyword)\}/.test(rawUrl)) {
    const template = rawUrl.trim().includes("://") ? rawUrl.trim() : `https://${rawUrl.trim()}`;
    return {
      name: deriveSiteName(parsed),
      urlTemplate: template,
      sourceKind: "template",
      note: "已保留网址中的搜索词占位符"
    };
  }

  // Query parameters
  const keys = Array.from(parsed.searchParams.keys());
  const lowerToOrig = new Map<string, string>();
  for (const key of keys) {
    if (!lowerToOrig.has(key.toLowerCase())) lowerToOrig.set(key.toLowerCase(), key);
  }
  for (const cand of SEARCH_QUERY_PARAM_KEYS) {
    const origKey = lowerToOrig.get(cand);
    if (origKey && parsed.searchParams.get(origKey)?.trim()) {
      const clone = new URL(parsed.toString());
      clone.hash = "";
      for (const k of Array.from(clone.searchParams.keys())) {
        if (PAGINATION_PARAM_KEYS.has(k.toLowerCase()) && k.toLowerCase() !== cand) {
          clone.searchParams.delete(k);
        }
      }
      clone.searchParams.set(origKey, BOOKMARK_PLACEHOLDER_TOKEN);
      return {
        name: deriveSiteName(clone),
        urlTemplate: clone.toString().replace(BOOKMARK_PLACEHOLDER_TOKEN, placeholder),
        sourceKind: "query_param",
        note: "已从网址搜索参数自动替换关键词"
      };
    }
  }

  // Search path segments
  const segments = parsed.pathname.replace(/^\/+|\/+$/g, "").split("/").filter(Boolean);
  for (let i = 0; i < segments.length - 1; i++) {
    const segLower = segments[i].toLowerCase();
    const nextVal = segments[i + 1]?.trim();
    if (!nextVal) continue;
    const isKeywordSegment = segLower === "subject_search" || segLower === "keyword" || segLower === "keywords";
    const isTailSearchSegment = (segLower === "search" || segLower === "find" || segLower === "s") && i === segments.length - 2;
    if (isKeywordSegment || isTailSearchSegment) {
      const clone = new URL(parsed.toString());
      clone.hash = "";
      const nextSegments = segments.slice();
      nextSegments[i + 1] = BOOKMARK_PLACEHOLDER_TOKEN;
      clone.pathname = `/${nextSegments.join("/")}`;
      for (const k of Array.from(clone.searchParams.keys())) {
        if (PAGINATION_PARAM_KEYS.has(k.toLowerCase())) clone.searchParams.delete(k);
      }
      return {
        name: deriveSiteName(clone),
        urlTemplate: clone.toString().replace(BOOKMARK_PLACEHOLDER_TOKEN, placeholder),
        sourceKind: "search_path",
        note: "已从搜索路径自动替换关键词"
      };
    }
  }

  // Known sites (game pages -> search URLs)
  if (hostHasDomain(parsed.hostname, "dlsite.com")) {
    const channels = new Set(["pro", "maniax", "home", "books", "girls", "bl"]);
    const foundChannel = segments.find((s) => channels.has(s.toLowerCase()))?.toLowerCase() || "pro";
    return {
      name: "DLsite",
      urlTemplate: `https://www.dlsite.com/${foundChannel}/fsr/=/language/jp/keyword/{originalTitle}`,
      sourceKind: "known_site",
      note: "已按该站点官方检索入口生成搜索模板"
    };
  }
  if (hostHasDomain(parsed.hostname, "wikipedia.org")) {
    return {
      name: "Wikipedia",
      urlTemplate: `${parsed.origin}/w/index.php?search={originalTitle}`,
      sourceKind: "known_site",
      note: "已按维基百科站内搜索入口生成模板"
    };
  }
  for (const rule of KNOWN_SITE_RULES) {
    if (rule.domains.some((dom) => hostHasDomain(parsed.hostname, dom))) {
      return {
        name: rule.name,
        urlTemplate: rule.urlTemplate,
        sourceKind: "known_site",
        note: "已按该站点官方检索入口生成搜索模板"
      };
    }
  }

  throw new Error("未能从该网址直接识别搜索格式，请在桌面端连接网页自动探测，或在该网站搜一次任意词后复制搜索页链接。");
}
