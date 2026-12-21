const test = require("node:test");
const assert = require("node:assert/strict");

const {
  normalizeLibraryDocument,
  createBookshelf,
  setGameBookshelves,
  deleteBookshelf,
  queryBookshelfGames,
  applyCollectionOrder,
  collectionKey,
  CURRENT_VERSION
} = require("./bookshelves.cjs");

test("migrates an old array library into a versioned document without losing games", () => {
  const document = normalizeLibraryDocument([{ id: "a", title: "旧游戏" }]);
  assert.equal(document.version, CURRENT_VERSION);
  assert.deepEqual(document.games.map(game => game.id), ["a"]);
  assert.deepEqual(document.bookshelves, []);
  assert.deepEqual(document.games[0].bookshelfIds, []);
});

// Plan T02 / SAFE-05: a v2 document upgrades in place, keeps every field the
  // user already had, and gains per-collection preferences.
test("upgrades a v2 document to v3 without losing games, shelves or play time", () => {
  const upgraded = normalizeLibraryDocument({
    version: 2,
    games: [
      { id: "a", title: "游戏甲", bookshelfIds: ["rain"], totalPlaySeconds: 3600, rating: 8, sessions: [{ sessionId: "s1", durationSeconds: 60 }], magpieEnabled: true },
      { id: "b", title: "游戏乙", bookshelfIds: [], totalPlaySeconds: 0 }
    ],
    bookshelves: [{ id: "rain", name: "雨天", createdAt: "2026-01-01T00:00:00.000Z" }]
  });

  assert.equal(upgraded.version, 3);
  assert.equal(upgraded.revision, 0);
  assert.equal(upgraded.games.length, 2);
  assert.equal(upgraded.games[0].totalPlaySeconds, 3600);
  assert.equal(upgraded.games[0].rating, 8);
  assert.equal(upgraded.games[0].sessions.length, 1);
  assert.equal(upgraded.games[0].magpieEnabled, true);
  assert.deepEqual(upgraded.games[0].bookshelfIds, ["rain"]);
  assert.deepEqual(upgraded.bookshelves.map(s => s.id), ["rain"]);
  assert.deepEqual(Object.keys(upgraded.collectionPreferences).sort(), ["all", "shelf:rain", "unfiled"]);
});

test("upgrading the same document twice is idempotent", () => {
  const once = normalizeLibraryDocument({ version: 2, games: [{ id: "a" }], bookshelves: [] });
  const twice = normalizeLibraryDocument(once);
  assert.deepEqual(twice, once);
});

test("collection preferences drop ids that are not in the collection and de-duplicate", () => {
  const document = normalizeLibraryDocument({
    version: 3,
    games: [{ id: "a", bookshelfIds: ["rain"] }, { id: "b", bookshelfIds: [] }, { id: "c", bookshelfIds: [] }],
    bookshelves: [{ id: "rain", name: "雨天" }],
    collectionPreferences: {
      all: { sort: "manual", direction: "asc", gameOrderIds: ["a", "a", "ghost"] },
      unfiled: { sort: "title", direction: "sideways", gameOrderIds: ["b", "a"] },
      "shelf:rain": { sort: "bogus", direction: "desc", gameOrderIds: ["a", "b"] },
      "shelf:deleted": { sort: "title", direction: "asc", gameOrderIds: [] }
    }
  });

  assert.deepEqual(document.collectionPreferences.all.gameOrderIds, ["a"]);
  assert.deepEqual(document.collectionPreferences.unfiled.gameOrderIds, ["b"]);
  assert.equal(document.collectionPreferences.unfiled.direction, "asc");
  assert.equal(document.collectionPreferences["shelf:rain"].sort, "lastPlayed");
  assert.equal(document.collectionPreferences["shelf:deleted"], undefined);
});

// ORD-04: a new member joins the end, a removed member frees its slot, and a
// deleted shelf drops its preference without deleting games.
test("applyCollectionOrder appends new members and drops removed ones", () => {
  const base = normalizeLibraryDocument({ version: 3, games: [{ id: "a" }, { id: "b" }], bookshelves: [] });
  const seeded = applyCollectionOrder(base, "all", ["b", "a"]);
  assert.deepEqual(seeded.collectionPreferences.all.gameOrderIds, ["b", "a"]);

  const grown = applyCollectionOrder(seeded, "all", ["b", "a", "c"]);
  assert.deepEqual(grown.collectionPreferences.all.gameOrderIds, ["b", "a", "c"]);

  const shrunk = applyCollectionOrder(grown, "all", ["b", "c"]);
  assert.deepEqual(shrunk.collectionPreferences.all.gameOrderIds, ["b", "c"]);
});

test("deleting a shelf removes its preference but keeps every game", () => {
  let document = normalizeLibraryDocument({ version: 3, games: [{ id: "a", bookshelfIds: ["rain"] }], bookshelves: [{ id: "rain", name: "雨天" }] });
  document = applyCollectionOrder(document, "shelf:rain", ["a"]);
  assert.deepEqual(document.collectionPreferences["shelf:rain"].gameOrderIds, ["a"]);

  document = deleteBookshelf(document, "rain").document;
  assert.equal(document.games.length, 1);
  assert.equal(document.collectionPreferences["shelf:rain"], undefined);
});

test("one game can belong to two shelves and deleting a shelf keeps the game", () => {
  let document = normalizeLibraryDocument({ version: 2, games: [{ id: "a", title: "游戏" }], bookshelves: [] });
  const first = createBookshelf(document, "雨天");
  document = first.document;
  const second = createBookshelf(document, "轻松");
  document = setGameBookshelves(second.document, "a", second.document.bookshelves.map(shelf => shelf.id));
  document = deleteBookshelf(document, first.bookshelf.id).document;
  assert.equal(document.games.length, 1);
  assert.deepEqual(document.games[0].bookshelfIds, [second.bookshelf.id]);
});

test("queries only the active shelf while global scope includes all games", () => {
  const document = normalizeLibraryDocument({
    version: 2,
    bookshelves: [{ id: "rain", name: "雨天", createdAt: "2026-01-01T00:00:00.000Z" }],
    games: [
      { id: "a", title: "雨之歌", bookshelfIds: ["rain"] },
      { id: "b", title: "晴天", bookshelfIds: [] }
    ]
  });
  assert.deepEqual(queryBookshelfGames(document, { bookshelfId: "rain", scope: "shelf", sort: "title" }).map(game => game.id), ["a"]);
  assert.equal(queryBookshelfGames(document, { scope: "all", sort: "title" }).length, 2);
});

test("sorts equal play time by title without mutating original games", () => {
  const document = normalizeLibraryDocument({
    version: 2,
    games: [
      { id: "b", title: "白色", totalPlaySeconds: 60 },
      { id: "a", title: "暗色", totalPlaySeconds: 60 }
    ],
    bookshelves: []
  });
  const before = document.games.map(game => game.id);
  const result = queryBookshelfGames(document, { scope: "all", sort: "playTime" });
  assert.deepEqual(document.games.map(game => game.id), before);
  assert.deepEqual(result.map(game => game.id), ["a", "b"]);
});
