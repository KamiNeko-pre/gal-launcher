import { test } from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import ts from "typescript";
import { fileURLToPath } from "node:url";

// Plan T14 acceptance: LANG-01..04. The preference picks a name to show; it
// must never lose the user's own title and must tolerate missing languages.

function load() {
  const source = fs.readFileSync(fileURLToPath(new URL("./display-language.ts", import.meta.url)), "utf8");
  const js = ts.transpileModule(source, {
    compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 }
  }).outputText;
  const module = { exports: {} };
  new Function("exports", "module", js)(module.exports, module);
  return module.exports;
}

const bilingual = (extra = {}) => ({
  title: "Fate/stay night",
  originalTitle: "Fate/stay night フェイトス タ probative",
  ...extra
});
test('original titles are semantic fields and aliases remain searchable regardless of script',()=>{
 const {resolveDisplayTitle,searchTitleHaystack}=load();
 for(const originalTitle of ['櫻之詩','THE ORIGINAL']) assert.equal(resolveDisplayTitle({title:'中文名',originalTitle},'original'),originalTitle);
 const game={title:'中文名',originalTitle:'櫻之詩',localizedTitles:{en:'Sakura Song'},titleAliases:['別名',{title:'Another Name',language:'en'}]};
 assert.equal(resolveDisplayTitle(game,'english'),'Sakura Song');assert.ok(searchTitleHaystack(game).includes('別名'));
 assert.equal(resolveDisplayTitle({...game,metadataManualFields:['title']},'original'),'中文名');
});

// LANG-01: the preference picks, and a missing language falls back instead of
// showing nothing.
test("each preference picks the matching title and falls back when missing", () => {
  const { resolveDisplayTitle } = load();
  const game = { title: "雨港谜案", originalTitle: "雨港の謎" };
  assert.equal(resolveDisplayTitle(game, "chinese"), "雨港谜案");
  assert.equal(resolveDisplayTitle(game, "original"), "雨港の謎");
  // No English name exists, so it falls back rather than rendering blank.
  assert.equal(resolveDisplayTitle(game, "english"), "雨港谜案");
});

test("a game with only one title resolves to it under every preference", () => {
  const { resolveDisplayTitle } = load();
  const only = { title: "Fate/stay night" };
  for (const preference of ["chinese", "original", "english"]) {
    assert.equal(resolveDisplayTitle(only, preference), "Fate/stay night", preference);
  }
});

test("a game with no usable title resolves to an empty string, not undefined", () => {
  const { resolveDisplayTitle } = load();
  assert.equal(resolveDisplayTitle({}, "chinese"), "");
  assert.equal(resolveDisplayTitle({ title: "   " }, "english"), "");
  assert.equal(resolveDisplayTitle({ title: null, originalTitle: undefined }, "original"), "");
});

// LANG-01: a hand-typed title is the user's, not the provider's.
test("a hand-edited title wins over the language preference", () => {
  const { resolveDisplayTitle } = load();
  const renamed = { title: "我改的名字", originalTitle: "雨港の謎", metadataManualFields: ["title"] };
  for (const preference of ["chinese", "original", "english"]) {
    assert.equal(resolveDisplayTitle(renamed, preference), "我改的名字", preference);
  }
});

test("preferring the provider name shows it without overwriting the stored title", () => {
  const { resolveDisplayTitle } = load();
  const renamed = {
    title: "我改的名字",
    originalTitle: "雨港の謎",
    metadataManualFields: ["title"],
    preferProviderName: true
  };
  // It shows the provider's name...
  assert.equal(resolveDisplayTitle(renamed, "original"), "雨港の謎");
  // ...but the source object is untouched, so turning the option back off
  // restores the user's title.
  assert.equal(renamed.title, "我改的名字");
  assert.equal(resolveDisplayTitle({ ...renamed, preferProviderName: false }, "original"), "我改的名字");
});

test("metadataManualFields marks other fields do not make the title immutable", () => {
  const { resolveDisplayTitle } = load();
  const editedElsewhere = { title: "Fate", originalTitle: "Fate/再現の翼", metadataManualFields: ["developer"] };
  assert.equal(resolveDisplayTitle(editedElsewhere, "original"), "Fate/再現の翼");
});

// LANG-03: search must cover every alias whatever the display language is.
test("search covers all aliases and both titles", () => {
  const { searchTitleHaystack, titleCandidates } = load();
  const game = {
    title: "雨港谜案",
    originalTitle: "雨港の謎",
    titleAliases: [{ title: "Rainport Case" }, { title: "うIndented-port" }]
  };
  const haystack = searchTitleHaystack(game);
  assert.ok(haystack.includes("雨港谜案".toLowerCase()));
  assert.ok(haystack.includes("雨港の謎".toLowerCase()));
  assert.ok(haystack.includes("rainport case"));
  // Aliases are lowercased for matching, so the search is case-insensitive.
  assert.ok(haystack.includes("うindented-port"));
  assert.ok(haystack.includes("indented-port".slice(0, 0) + "うindented-port"));
  // Duplicates collapse.
  const again = { title: "雨港谜案", titleAliases: [{ title: "雨港谜案" }] };
  assert.equal(titleCandidates(again).length, 1);
});

test("sorting follows the displayed name, not a fixed field", () => {
  const { displaySortKey } = load();
  const a = { title: "Fate/stay night", originalTitle: "雨港の謎" };
  const b = { title: "Bahnhof", originalTitle: "駅" };
  // Under the original-name preference the keys are the Japanese titles.
  assert.equal(displaySortKey(a, "original"), "雨港の謎".toLowerCase());
  assert.equal(displaySortKey(b, "original"), "駅".toLowerCase());
  // Under English the same two games key off their Latin titles.
  assert.equal(displaySortKey(a, "english"), "fate/stay night");
  assert.equal(displaySortKey(b, "english"), "bahnhof");
});

// LANG-01: the language of a title is inferred from the scripts present.
// Kana settles Japanese even though kanji share the CJK block with Chinese.
test("titles are classified by the scripts they use", () => {
  const { titleLanguage } = load();
  assert.equal(titleLanguage("雨港谜案"), "chinese");
  assert.equal(titleLanguage("雨港の謎"), "japanese");
  assert.equal(titleLanguage("ミステリー"), "japanese");
  assert.equal(titleLanguage("미스테리"), "korean");
  assert.equal(titleLanguage("Fate/stay night"), "latin");
  assert.equal(titleLanguage(""), "unknown");
  assert.equal(titleLanguage(null), "unknown");
  assert.equal(titleLanguage(undefined), "unknown");
  // Kanji plus latin plus kana is still Japanese, not Chinese.
  assert.equal(titleLanguage("Fate 雨港の謎"), "japanese");
});

// A kanji-only title is genuinely ambiguous: Japanese and Chinese share the
// ideograph block, so without kana or hangul there is nothing to go on.
// The fallback is what matters, and it must not blank the field.
test("a kanji-only title cannot be told apart, so the fallback is used", () => {
  const { titleLanguage, resolveDisplayTitle } = load();
  assert.equal(titleLanguage("謎研究"), "chinese", "ambiguous without kana");
  // The original-name preference has nothing confident to pick, so it falls
  // back rather than showing nothing.
  assert.equal(resolveDisplayTitle({ title: "中文名", originalTitle: "謎研究" }, "original"), "謎研究");
  // A single kana in an otherwise kanji title is enough to settle it.
  assert.equal(titleLanguage("謎の研究"), "japanese");
});

test("kana and hangul do settle the original name", () => {
  const { resolveDisplayTitle } = load();
  assert.equal(resolveDisplayTitle({ title: "中文名", originalTitle: "ミステリー" }, "original"), "ミステリー");
  assert.equal(resolveDisplayTitle({ title: "中文名", originalTitle: "미스테리" }, "original"), "미스테리");
});

// LANG-01 and LANG-03 wiring. A resolver that exists but is never used by the
// views is the same dead end as a missing feature.
test("every view resolves the displayed title through the shared rule", () => {
  const views = [
    "../layouts/CinemaLayout.tsx",
    "../layouts/EditorialLayout.tsx",
    "../layouts/ArcadeLayout.tsx",
    "../layouts/AtelierLayout.tsx",
    "../layouts/MonoLuxLayout.tsx",
    "../layouts/AuroraLayout.tsx"
  ];
  for (const view of views) {
    const source = fs.readFileSync(fileURLToPath(new URL(view, import.meta.url)), "utf8");
    assert.ok(source.includes("lib.displayTitleOf("), `${view} must render the resolved title`);
    // The raw field must not be rendered as visible text any more.
    const visible = [...source.matchAll(/<(?:strong|h1|h2|h3|span|dd)>\s*\{(?:selected|game|item)\.title\s*\}/g)];
    assert.equal(visible.length, 0, `${view} still renders a raw title`);
  }
  const sheet = fs.readFileSync(fileURLToPath(new URL("../components/SideSheet.tsx", import.meta.url)), "utf8");
  assert.ok(sheet.includes("displayTitleOf"), "the detail sheet must accept the resolver");
  assert.ok(sheet.includes("shownTitle"), "the detail sheet must use it");
});

test("sorting and search both go through the shared helpers", () => {
  const library = fs.readFileSync(fileURLToPath(new URL("../useLibrary.ts", import.meta.url)), "utf8");
  // LANG-03: sorting follows the displayed name.
  assert.ok(library.includes("displaySortKey(left, preference)"));
  assert.ok(/compareCollectionGames\(collectionSort, collectionSortDirection, displayTitlePreference\)/.test(library));
  // LANG-03: search covers every alias.
  assert.ok(library.includes("searchTitleHaystack(game)"));
  assert.ok(!/\[game\.title, game\.originalTitle, game\.developer/.test(library),
    "search must no longer be limited to the two stored title fields");
  // The preference is a machine setting, so it must not live in the library file.
  assert.ok(library.includes('"gal-launcher-display-language"'));
  assert.ok(/localStorage\.setItem\("gal-launcher-display-language"/.test(library));
});

test("the settings dialog offers all three preferences", () => {
  const main = fs.readFileSync(fileURLToPath(new URL("../main.tsx", import.meta.url)), "utf8");
  assert.ok(main.includes("标题显示语言"));
  for (const [value, label] of [["chinese", "中文优先"], ["original", "原名优先"], ["english", "英文优先"]]) {
    assert.ok(main.includes(`value="${value}"`), `${value} must be selectable`);
    assert.ok(main.includes(label), `${label} must be labelled`);
  }
  assert.ok(main.includes("不会改写已保存的标题"), "the UI must say the stored titles are untouched");
});

// A junk preference must not blank the list, and an omitted one is the
// documented default (chinese-first).
test("an unknown preference shows the title as stored, and omitting it defaults", () => {
  const { resolveDisplayTitle } = load();
  const game = { title: "Fate", originalTitle: "Fate フェイト" };
  assert.equal(resolveDisplayTitle(game, "klingon"), "Fate");
  // Undefined takes the declared default, which is chinese-first.
  assert.equal(resolveDisplayTitle(game, undefined), "Fate");
  assert.equal(resolveDisplayTitle(game, "chinese"), "Fate");
});
