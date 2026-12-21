import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import ts from "typescript";

function loadOrderHelpers() {
  const source = readFileSync(new URL("./collection-order.ts", import.meta.url), "utf8");
  const js = ts.transpileModule(source, {
    compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 }
  }).outputText;
  const module = { exports: {} };
  new Function("exports", "module", js)(module.exports, module);
  return module.exports;
}

const games = (...ids) => ids.map(id => ({ id }));
test('legacy values replace migration defaults but never overwrite already persisted v3 choices',()=>{
  const {mergeLegacyPreferences}=loadOrderHelpers();
  const legacy={all:{sort:'title',direction:'asc',gameOrderIds:[]}};
  const defaults={all:{sort:'lastPlayed',direction:'desc',gameOrderIds:[]}};
  assert.equal(mergeLegacyPreferences(defaults,legacy,true).all.sort,'title');
  assert.equal(mergeLegacyPreferences(defaults,legacy).all.sort,'lastPlayed');
});

// ORD-02: the case the plan spells out verbatim.
test("reordering a filtered view only rewrites the slots the visible ids occupy", () => {
  const { mergeVisibleOrder } = loadOrderHelpers();
  assert.deepEqual(
    mergeVisibleOrder(["a", "b", "c", "d"], ["b", "d"], ["d", "b"]),
    ["a", "d", "c", "b"]
  );
});

test("a full-collection reorder is a straight replacement", () => {
  const { mergeVisibleOrder } = loadOrderHelpers();
  assert.deepEqual(
    mergeVisibleOrder(["a", "b", "c", "d"], ["a", "b", "c", "d"], ["d", "c", "b", "a"]),
    ["d", "c", "b", "a"]
  );
});

test("a single visible id that does not move changes nothing", () => {
  const { mergeVisibleOrder } = loadOrderHelpers();
  assert.deepEqual(mergeVisibleOrder(["a", "b", "c"], ["b"], ["b"]), ["a", "b", "c"]);
});

test("reordering an empty or unknown view is a no-op", () => {
  const { mergeVisibleOrder } = loadOrderHelpers();
  assert.deepEqual(mergeVisibleOrder(["a", "b"], [], ["a"]), ["a", "b"]);
  assert.deepEqual(mergeVisibleOrder(["a", "b"], ["a"], []), ["a", "b"]);
});

test("a newly added visible id joins the end and does not drop the others", () => {
  const { mergeVisibleOrder } = loadOrderHelpers();
  // "new" was never in the stored order, so it has to claim a slot.
  assert.deepEqual(
    mergeVisibleOrder(["a", "b"], ["a", "b"], ["a", "b", "new"]),
    ["a", "b", "new"]
  );
});

test("a visible id replaced in a filtered view keeps its slot and the hidden ones stay put", () => {
  const { mergeVisibleOrder } = loadOrderHelpers();
  // Visible was [b,d]; the new visible sequence is [e,b]. Two visible slots are
  // rewritten in place, so d's slot takes e and a/c never move.
  const result = mergeVisibleOrder(["a", "b", "c", "d"], ["b", "d"], ["e", "b"]);
  assert.deepEqual(result, ["a", "e", "c", "b"]);
});

test("every hidden id survives a filtered reorder", () => {
  const { mergeVisibleOrder } = loadOrderHelpers();
  const result = mergeVisibleOrder(["a", "b", "c", "d", "f"], ["b", "d"], ["d", "b"]);
  assert.deepEqual(result, ["a", "d", "c", "b", "f"]);
  for (const id of ["a", "b", "c", "d", "f"]) assert.ok(result.includes(id), `${id} must survive`);
});

// ORD-01: the first successful manual reorder seeds from the current order.
test("the first reorder of an auto-sorted collection seeds the manual order", () => {
  const { seedManualOrder } = loadOrderHelpers();
  const seeded = seedManualOrder({ sort: "lastPlayed", direction: "desc", gameOrderIds: [] }, ["c", "a", "b"]);
  assert.equal(seeded.sort, "manual");
  assert.deepEqual(seeded.gameOrderIds, ["c", "a", "b"]);
});

test("reordering again does not reseed or reorder the stored ids", () => {
  const { seedManualOrder } = loadOrderHelpers();
  const manual = { sort: "manual", direction: "asc", gameOrderIds: ["a", "b", "c"] };
  const again = seedManualOrder(manual, ["c", "b", "a"]);
  assert.equal(again, manual);
});

test("an auto-sorted collection with an empty manual order does seed", () => {
  const { seedManualOrder } = loadOrderHelpers();
  const seeded = seedManualOrder({ sort: "title", direction: "asc", gameOrderIds: [] }, ["b", "a"]);
  assert.equal(seeded.sort, "manual");
  assert.deepEqual(seeded.gameOrderIds, ["b", "a"]);
});

test("applying a manual order puts unknown ids last and keeps the rest stable", () => {
  const { applyManualOrder } = loadOrderHelpers();
  const ordered = applyManualOrder(games("x", "a", "y", "b", "c"), ["c", "b", "a"]);
  assert.deepEqual(ordered.map(g => g.id), ["c", "b", "a", "x", "y"]);
});

test("an empty manual order leaves the incoming order untouched", () => {
  const { applyManualOrder } = loadOrderHelpers();
  assert.deepEqual(applyManualOrder(games("a", "b"), []).map(g => g.id), ["a", "b"]);
});

// ORD-04: membership changes.
test("pruning drops removed ids and appends ids seen for the first time", () => {
  const { pruneOrder } = loadOrderHelpers();
  assert.deepEqual(pruneOrder(["a", "b", "c"], ["a", "c", "d"]), ["a", "c", "d"]);
  assert.deepEqual(pruneOrder(["b", "a"], ["a", "b"]), ["b", "a"]);
});

test("collection keys distinguish all, unfiled and each shelf", () => {
  const { collectionKey } = loadOrderHelpers();
  assert.equal(collectionKey("all"), "all");
  assert.equal(collectionKey("unfiled"), "unfiled");
  assert.equal(collectionKey("shelf", "rain"), "shelf:rain");
  // The same shelf reached from two views must produce the same key.
  assert.equal(collectionKey("shelf", "rain"), collectionKey("shelf", "rain"));
});

// Found by probing the real UI: selecting 手动排序 exposed no way to actually
// reorder. Drag and the arrow keys both go through reorderVisibleGames, so the
// slot-rewriting rule is the whole contract.
test("a drag only rewrites the slots of the ids being dragged", () => {
  const { mergeVisibleOrder } = loadOrderHelpers();
  assert.deepEqual(
    mergeVisibleOrder(["a", "b", "c", "d"], ["a", "b", "c", "d"], ["d", "a", "b", "c"]),
    ["d", "a", "b", "c"]
  );
});

test("arrow-key moves are one slot at a time", () => {
  const { mergeVisibleOrder } = loadOrderHelpers();
  const order = ["a", "b", "c", "d"];
  // Move "a" right one slot.
  assert.deepEqual(mergeVisibleOrder(order, order, ["b", "a", "c", "d"]), ["b", "a", "c", "d"]);
  // Move "d" left one slot.
  assert.deepEqual(mergeVisibleOrder(order, order, ["a", "b", "d", "c"]), ["a", "b", "d", "c"]);
});

test("a reorder while a filter is on leaves hidden games where they were", () => {
  const { mergeVisibleOrder } = loadOrderHelpers();
  // Order is a,b,c,d but only b,d are visible; swapping them must not move a/c.
  assert.deepEqual(mergeVisibleOrder(["a", "b", "c", "d"], ["b", "d"], ["d", "b"]), ["a", "d", "c", "b"]);
});

test("reordering is a no-op when nothing is visible or nothing moved", () => {
  const { mergeVisibleOrder } = loadOrderHelpers();
  assert.deepEqual(mergeVisibleOrder(["a", "b"], [], ["a"]), ["a", "b"]);
  assert.deepEqual(mergeVisibleOrder(["a", "b"], ["a", "b"], []), ["a", "b"]);
});

// Plan A4: a crash-recovered session must be explainable, not a number that
// simply appears. These assertions pin the chain from the main process to a
// message the user actually sees.
test("reconstructed sessions are typed and reported to the user", () => {
  const types = readFileSync(new URL("../types.ts", import.meta.url), "utf8");
  assert.ok(types.includes("recoveredSessions?: RecoveredSession[]"),
    "LibraryDocument must carry recoveredSessions");
  assert.ok(types.includes("export interface RecoveredSession"));

  const library = readFileSync(new URL("../useLibrary.ts", import.meta.url), "utf8");
  assert.ok(library.includes("loaded.recoveredSessions"),
    "the renderer must read recoveredSessions off the loaded document");
  assert.ok(library.includes("setNotice("),
    "a reconstructed session has to produce a visible notice");
  assert.ok(library.includes("会话中断") && library.includes("未自动补记"),
    "the notice must explain that unobserved time was not invented");
});

test("the main process attaches reconstructed sessions to the loaded document", () => {
  const main = readFileSync(
    new URL("../../electron/main.cjs", import.meta.url), "utf8");
  assert.ok(main.includes("recoveredSessions: normalized.recovered"),
    "library:loadDocument must forward the reconstructed sessions");
  assert.ok(main.includes("return { games, recoveredSessions: recovered }"),
    "library:load must forward them too");
  assert.ok(main.includes('needsReview: true'),
    "a session with missing evidence must be marked for review");
});

// Plan T13 / ADJ-01..05 wiring. These assertions pin the seams between the
// renderer, the bridge, the main process and the display, because a correction
// that is computed on the wrong side is silently wrong rather than loudly broken.
test("the correction is computed in the main process, never in the renderer", () => {
  const bridge = readFileSync(new URL("../../electron/preload.cjs", import.meta.url), "utf8");
  assert.ok(bridge.includes('"library:applyPlayTimeAdjustment"'),
    "the correction must go through a dedicated IPC channel");

  const main = readFileSync(new URL("../../electron/main.cjs", import.meta.url), "utf8");
  assert.ok(main.includes('ipcMain.handle("library:applyPlayTimeAdjustment"'));
  assert.ok(main.includes("applyPlayTimeAdjustment(games, gameId"),
    "the main process computes the difference");

  // The renderer only sends a target; it must not compute an offset itself.
  const library = readFileSync(new URL("../useLibrary.ts", import.meta.url), "utf8");
  assert.ok(library.includes("applyPlayTimeAdjustment?.({ gameId, targetSeconds })"),
    "the renderer sends a target total");
  assert.ok(!/playTimeAdjustmentSeconds\s*[:=]\s*[^;]*-\s*/.test(library),
    "the renderer must not compute a difference");
});

test("every surface reads the same total", () => {
  const utils = readFileSync(new URL("../utils.ts", import.meta.url), "utf8");
  assert.ok(/export function getTotalPlaySeconds[\s\S]{0,120}displayPlaySeconds/.test(utils),
    "getTotalPlaySeconds must delegate to the shared display rule");

  // ADJ-05: sorting by play time has to use the visible total too.
  const library = readFileSync(new URL("../useLibrary.ts", import.meta.url), "utf8");
  assert.ok(/sort === "playTime" \? getTotalPlaySeconds\(left\)/.test(library),
    "play-time sorting must use the visible total, not the raw automatic total");
  assert.ok(!/sort === "playTime" \? Number\(left\.totalPlaySeconds/.test(library));

  // ADJ-05: recent two weeks stays real-play only.
  assert.ok(/ADJ-05[\s\S]{0,400}getRecentTwoWeeksSeconds/.test(utils),
    "recent two weeks must be documented as excluding corrections");
});

test("the correction field is separate from the automatic total", () => {
  const types = readFileSync(new URL("../types.ts", import.meta.url), "utf8");
  assert.ok(types.includes("playTimeAdjustmentSeconds?: number"));
  assert.ok(types.includes("playTimeAdjustmentUpdatedAt?: string | null"));
  // A new game starts with no correction rather than an undefined one.
  const utils = readFileSync(new URL("../utils.ts", import.meta.url), "utf8");
  assert.ok(utils.includes("playTimeAdjustmentSeconds: 0"),
    "a new game must start with an explicit zero correction");
});

test("the detail sheet offers the correction and says when one is applied", () => {
  const sheet = readFileSync(new URL("../components/SideSheet.tsx", import.meta.url), "utf8");
  assert.ok(sheet.includes("hasPlayTimeAdjustment"), "the sheet must know a correction exists");
  assert.ok(sheet.includes("含手动修正"), "a corrected total must be visibly marked");
  assert.ok(sheet.includes("parseTargetSeconds"), "the form must use the shared parser");
  // ADJ-02: the form is not offered while a session is live.
  assert.ok(/isRunning[\s\S]{0,200}showPlayTimeEditor/.test(sheet));
});

test("collection views share reordering without adding ordinal cover badges", () => {
  // Plan T07: the sort dropdown lives in more than one view, which is how
  // 手动排序 became selectable in one place and a dead end in another. The drag
  // handlers therefore live in one hook that every view must use.
  const hook = readFileSync(new URL("./useManualReorder.ts", import.meta.url), "utf8");
  assert.ok(hook.includes('const reorderable = !disabled'), "automatic sorts must allow a completed drag to switch to manual");
  assert.ok(hook.includes("onDragStart") && hook.includes("onDrop"), "drag handlers are required");
  assert.ok(hook.includes("ArrowLeft") && hook.includes("ArrowRight"),
    "the keyboard equivalent is required");

  // Both views that render a collection wall must go through the hook.
  for (const view of [
    "../components/BookshelfCollectionOverlay.tsx",
    "../layouts/CinemaLayout.tsx"
  ]) {
    const source = readFileSync(new URL(view, import.meta.url), "utf8");
    assert.ok(source.includes("useManualReorder"), `${view} must use the shared reorder hook`);
    assert.ok(source.includes("reorder.cardProps"), `${view} must spread the reorder card props`);
    assert.ok(!source.includes("collection-order-badge"), `${view} must not add ordinal cover badges`);
    // A private copy of the handlers is exactly the bug this guards against.
    assert.ok(!source.includes("onDragStart"), `${view} must not define its own drag handlers`);
  }

  const controller = readFileSync(new URL("../useLibrary.ts", import.meta.url), "utf8");
  assert.ok(controller.includes("reorderVisibleGames"), "the shared action must exist on the controller");
  assert.ok(controller.includes("mergeVisibleOrder"),
    "the reorder action must go through the slot-rewriting merge");
});

test("title sorts ascend by default and everything else descends", () => {
  const { defaultDirectionFor } = loadOrderHelpers();
  assert.equal(defaultDirectionFor("title"), "asc");
  assert.equal(defaultDirectionFor("manual"), "desc");
  assert.equal(defaultDirectionFor("lastPlayed"), "desc");
  assert.equal(defaultDirectionFor("playTime"), "desc");
});

// Found by running the real UI: picking "标题 A–Z" from a descending sort
// rendered Z–A, because the previous direction was carried over.
test("switching sort adopts the new sort's direction, re-picking keeps the flip", () => {
  const { directionAfterSortChange } = loadOrderHelpers();
  assert.equal(directionAfterSortChange({ sort: "lastPlayed", direction: "desc" }, "title"), "asc");
  assert.equal(directionAfterSortChange({ sort: "title", direction: "asc" }, "playTime"), "desc");
  assert.equal(directionAfterSortChange({ sort: "rating", direction: "desc" }, "manual"), "desc");
  // Re-choosing the same sort must not undo a deliberate flip.
  assert.equal(directionAfterSortChange({ sort: "title", direction: "desc" }, "title"), "desc");
  assert.equal(directionAfterSortChange({ sort: "playTime", direction: "asc" }, "playTime"), "asc");
});

// Plan T02: upgrading must not reset the per-collection sort a user already set.
test("legacy localStorage sort and direction are migrated onto v3 keys", () => {
  const { readLegacyPreferences } = loadOrderHelpers();
  const legacy = readLegacyPreferences({
    getItem: (key) => ({
      "gal-launcher-collection-sorts": JSON.stringify({ all: "title", unfiled: "added", rain: "playTime" }),
      "gal-launcher-collection-sort-directions": JSON.stringify({ all: "desc", unfiled: "asc" })
    })[key] ?? null
  }, ["rain"]);

  assert.equal(legacy.all.sort, "title");
  assert.equal(legacy.all.direction, "desc");
  assert.equal(legacy.unfiled.sort, "added");
  assert.equal(legacy.unfiled.direction, "asc");
  // A legacy shelf scope is a bare id and becomes "shelf:<id>".
  assert.equal(legacy["shelf:rain"].sort, "playTime");
});

test("a missing direction falls back to the sort's default, not to 'desc' blindly", () => {
  const { readLegacyPreferences } = loadOrderHelpers();
  const legacy = readLegacyPreferences({
    getItem: (key) => (key === "gal-launcher-collection-sorts"
      ? JSON.stringify({ all: "title", rain: "title", other: "playTime" })
      : null)
  }, ["rain"]);
  assert.equal(legacy.all.direction, "asc");
  assert.equal(legacy["shelf:rain"].direction, "asc");
  // An unknown scope is a shelf that no longer exists, so it is dropped.
  assert.equal(legacy.other, undefined);
});

test("legacy data for a shelf that no longer exists is dropped, not misapplied", () => {
  const { readLegacyPreferences } = loadOrderHelpers();
  const legacy = readLegacyPreferences({
    getItem: (key) => (key === "gal-launcher-collection-sorts"
      ? JSON.stringify({ all: "title", gone: "rating" })
      : null)
  }, ["rain"]);
  assert.equal(legacy.all.sort, "title");
  assert.equal(legacy.gone, undefined);
  assert.equal(legacy["shelf:gone"], undefined);
});

test("unreadable or malformed legacy storage is ignored rather than fatal", () => {
  const { readLegacyPreferences } = loadOrderHelpers();
  assert.deepEqual(readLegacyPreferences({ getItem: () => "{ broken" }, []), {});
  assert.deepEqual(readLegacyPreferences({ getItem: () => null }, []), {});
  assert.deepEqual(readLegacyPreferences({ getItem: () => "[1,2]" }, []), {});
  assert.deepEqual(readLegacyPreferences({ getItem: () => { throw new Error("denied"); } }, []), {});
});

test("migration never overwrites a preference the user already set in the new build", () => {
  const { mergeLegacyPreferences } = loadOrderHelpers();
  const persisted = { all: { sort: "playTime", direction: "asc", gameOrderIds: ["b", "a"] } };
  const legacy = {
    all: { sort: "title", direction: "desc", gameOrderIds: [] },
    unfiled: { sort: "added", direction: "asc", gameOrderIds: [] }
  };
  const merged = mergeLegacyPreferences(persisted, legacy);
  assert.equal(merged.all.sort, "playTime", "persisted sort must win");
  assert.deepEqual(merged.all.gameOrderIds, ["b", "a"], "persisted order must survive");
  assert.equal(merged.unfiled.sort, "added", "a missing key is filled in from legacy");
});

test("the legacy keys are the ones the previous build actually used", () => {
  const { LEGACY_PREFERENCE_KEYS } = loadOrderHelpers();
  assert.deepEqual(
    [...LEGACY_PREFERENCE_KEYS],
    ["gal-launcher-collection-sorts", "gal-launcher-collection-sort-directions"]
  );
});

test("the shared module is not duplicated in the layouts", () => {
  const source = readFileSync(new URL("./collection-order.ts", import.meta.url), "utf8");
  assert.match(source, /export function mergeVisibleOrder/);
  assert.match(source, /export function seedManualOrder/);
  // The migration helper takes storage as a parameter, so the module itself
  // never touches a browser global and stays usable from tests and main.
  assert.doesNotMatch(source, /document\.|localStorage\./);
  assert.match(source, /storage: \{ getItem/);
});
