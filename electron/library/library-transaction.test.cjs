const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { commitSoftDelete } = require("./library-transaction.cjs");

test("soft-delete commits the recoverable tombstone before removing the library record", () => {
  const calls = [];
  commitSoftDelete({ removed: [{ id: "a" }], games: [], trash: { entries: [{ id: "a" }] } }, {
    writeTrash: () => calls.push("trash"),
    writeGames: () => calls.push("games")
  });
  assert.deepEqual(calls, ["trash", "games"]);
});

test("if removing the library record fails, the tombstone remains committed", () => {
  let tombstoneWritten = false;
  assert.throws(() => commitSoftDelete({ removed: [{ id: "a" }], games: [], trash: { entries: [{ id: "a" }] } }, {
    writeTrash: () => { tombstoneWritten = true; },
    writeGames: () => { throw new Error("disk full"); }
  }), /disk full/);
  assert.equal(tombstoneWritten, true);
});

test("main-process removal uses the recoverable commit and accepts the renderer snapshot", () => {
  const source = fs.readFileSync(path.join(__dirname, "..", "main.cjs"), "utf8");
  assert.match(source, /ipcMain\.handle\("library:removeGames", \(_event, payload\)/);
  assert.match(source, /commitSoftDelete\(result, \{[\s\S]*writeTrash:[\s\S]*writeGames:/);
});
