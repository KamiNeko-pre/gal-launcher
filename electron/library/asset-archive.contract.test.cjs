const test = require("node:test");
const assert = require("node:assert/strict");
const { archiveGameImages } = require("./asset-archive.cjs");

const game = (id, extra = {}) => ({ id, coverPath: "", backgroundPath: "", ...extra });

// Regression guard for a real data-loss bug. `archiveGameImages` maps over a
// GAMES ARRAY. Two save handlers passed it a whole library DOCUMENT instead, so
// `Array.isArray` failed, it returned [], and writeDocument([]) persisted an
// empty library -- every time the app saved. The test below pins the array
// contract, and main.cjs routes both handlers through withArchivedImages.
test("archiveGameImages takes and returns a games array", () => {
  const games = [game("a"), game("b")];
  const out = archiveGameImages(games, "C:\\somewhere");
  assert.ok(Array.isArray(out), "must return an array, not a document");
  assert.equal(out.length, 2);
  assert.equal(out[0].id, "a");
  assert.equal(out[1].id, "b");
});

test("a document handed in by mistake collapses to an empty array", () => {
  // This is the failure mode, documented so nobody reintroduces the call shape.
  const out = archiveGameImages({ version: 3, games: [game("a")] }, "C:\\somewhere");
  assert.deepEqual(out, []);
});

test("an empty games array stays empty instead of throwing", () => {
  assert.deepEqual(archiveGameImages([], "C:\\somewhere"), []);
  assert.deepEqual(archiveGameImages(undefined, "C:\\somewhere"), []);
});

test("managed library paths are left untouched", () => {
  const games = [game("a", {
    coverPath: "C:\\data\\library\\covers\\a.jpg",
    backgroundPath: "C:\\data\\library\\backgrounds\\a.jpg"
  })];
  const out = archiveGameImages(games, "C:\\data");
  assert.equal(out[0].coverPath, "C:\\data\\library\\covers\\a.jpg");
  assert.equal(out[0].backgroundPath, "C:\\data\\library\\backgrounds\\a.jpg");
});

// The bug lived in main.cjs, so pin the call shape there too. A source
// assertion is the only way to catch a handler passing the wrong argument,
// because unit tests never execute the IPC handlers.
test("no save handler passes a document to archiveGameImages", () => {
  const fs = require("node:fs");
  const path = require("node:path");
  const source = fs.readFileSync(path.join(__dirname, "..", "main.cjs"), "utf8");
  const offenders = source
    .split("\n")
    .map((line, index) => ({ line: line.trim(), number: index + 1 }))
    // A correct call is `games: archiveGameImages(...)`; a wrong one is
    // `writeDocument(archiveGameImages(` with no `games:` in front of it.
    .filter(entry => /^archiveGameImages\(/.test(entry.line));
  assert.deepEqual(offenders, [], "archiveGameImages must be called via withArchivedImages");
});

test("withArchivedImages keeps every game on the document", () => {
  const fs = require("node:fs");
  const path = require("node:path");
  const source = fs.readFileSync(path.join(__dirname, "..", "main.cjs"), "utf8");
  assert.ok(
    /function withArchivedImages\(document\)[\s\S]{0,220}games: archiveGameImages\(games,/.test(source),
    "withArchivedImages must pass document.games (the array) and put the array back"
  );
});
