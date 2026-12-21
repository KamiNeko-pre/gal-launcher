const test = require("node:test");
const assert = require("node:assert/strict");
const { mergeLibraryDocumentForSave } = require("./document-merge.cjs");

function game(id, extra = {}) {
  return {
    id,
    title: `游戏 ${id}`,
    playCount: 0,
    totalPlaySeconds: 0,
    updatedAt: "2026-09-16T00:00:00.000Z",
    ...extra
  };
}

test("a stale renderer snapshot cannot overwrite newer metadata", () => {
  const persisted = { version: 2, bookshelves: [], games: [game("a", { title: "补全标题", coverPath: "cover.jpg", updatedAt: "2026-09-16T00:00:02.000Z", playCount: 4 })] };
  const incoming = { version: 2, bookshelves: [], games: [game("a", { title: "旧标题", coverPath: "", updatedAt: "2026-09-16T00:00:01.000Z", playCount: 0 })] };

  const result = mergeLibraryDocumentForSave(incoming, persisted, { tombstonedIds: [] });

  assert.equal(result.games[0].title, "补全标题");
  assert.equal(result.games[0].coverPath, "cover.jpg");
  assert.equal(result.games[0].playCount, 4);
});

test("a newer user edit wins while authoritative play state stays persisted", () => {
  const persisted = { version: 2, bookshelves: [], games: [game("a", { title: "旧标题", updatedAt: "2026-09-16T00:00:01.000Z", playCount: 4, totalPlaySeconds: 120 })] };
  const incoming = { version: 2, bookshelves: [], games: [game("a", { title: "用户标题", updatedAt: "2026-09-16T00:00:02.000Z", playCount: 0, totalPlaySeconds: 0 })] };

  const result = mergeLibraryDocumentForSave(incoming, persisted, { tombstonedIds: [] });

  assert.equal(result.games[0].title, "用户标题");
  assert.equal(result.games[0].playCount, 4);
  assert.equal(result.games[0].totalPlaySeconds, 120);
});

test("a stale snapshot cannot resurrect a removed id and cannot drop a concurrent game", () => {
  const persisted = { version: 2, bookshelves: [], games: [game("newer", { title: "并发新增" })] };
  const incoming = { version: 2, bookshelves: [], games: [game("removed", { title: "已移除" })] };

  const result = mergeLibraryDocumentForSave(incoming, persisted, { tombstonedIds: ["removed"] });

  assert.deepEqual(result.games.map(item => item.id), ["newer"]);
});

