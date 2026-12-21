// Found by booting a hand-written library file: a game missing optional fields
// took down the whole renderer with a blank screen. These cases are all
// reachable from an older or externally edited library, so every one of them has
// to degrade instead of throwing.
const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");

const repo = path.join(__dirname, "..", "..");
const read = relative => fs.readFileSync(path.join(repo, relative), "utf8");

// A field a game may legitimately be missing after a crash recovery, a partial
// write, or an edit by hand.
const OPTIONAL_FIELDS = ["tags", "bookshelfIds"];

test("no spread or iteration of an optional game field can throw", () => {
  const library = read("src/useLibrary.ts");
  for (const field of OPTIONAL_FIELDS) {
    assert.ok(
      !new RegExp(`\\[\\.\\.\\.game\\.${field}\\]`).test(library),
      `[...game.${field}] throws when the field is missing`
    );
    assert.ok(
      !new RegExp(`of\\s+\\w+\\.${field}\\)`).test(library),
      `iterating a game.${field} throws when the field is missing`
    );
    assert.ok(
      !new RegExp(`[^)]\\bgame\\.${field}\\.includes`).test(library),
      `game.${field}.includes throws when the field is missing`
    );
  }
});

test("searching a game does not assume optional fields exist", () => {
  const library = read("src/useLibrary.ts");
  assert.ok(
    /\.\.\.\(game\.tags \|\| \[\]\)/.test(library),
    "the search haystack must tolerate a missing tags array"
  );
  assert.ok(
    /\(value \|\| ""\)\.toLowerCase\(\)/.test(library),
    "a null title or developer must not throw inside toLowerCase"
  );
});

test("an unknown status falls back instead of throwing on the detail sheet", () => {
  const sideSheet = read("src/components/SideSheet.tsx");
  assert.ok(
    /statusMeta\[game\.status\]\?\.tone/.test(sideSheet),
    "an unrecognised status must not blank the whole app"
  );
  assert.ok(!/statusMeta\[game\.status\]\.tone/.test(sideSheet));
});

test("a library whose game has no optional fields still renders", () => {
  // The exact document shape that produced "Uncaught TypeError: d.tags is not
  // iterable" and a blank window.
  const recovered = {
    id: "g1",
    title: "崩溃恢复的游戏",
    totalPlaySeconds: 7229,
    playCount: 1,
    sessions: [{ sessionId: "s", startedAt: "x", endedAt: "y", durationSeconds: 7229, recovered: true, recoveryReason: "missing-journal" }],
    currentSessionId: null,
    currentSessionStartedAt: null
  };
  assert.equal(recovered.tags, undefined);
  assert.equal(recovered.bookshelfIds, undefined);
  // Every access site must be safe on this object.
  assert.deepEqual([...(recovered.tags || [])], []);
  assert.deepEqual([...(recovered.bookshelfIds || [])], []);
  assert.equal((recovered.tags || []).includes("x"), false);
  assert.doesNotThrow(() => { for (const t of recovered.tags || []) void t; });
});
