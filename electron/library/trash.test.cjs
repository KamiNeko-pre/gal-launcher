const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");

const {
  RETENTION_MS,
  normalizeTrashDocument,
  softDeleteGames,
  restoreGames,
  listRecentlyRemoved,
  purgeExpiredTrash,
  createTrashRepository
} = require("./trash.cjs");

function game(id, extra = {}) {
  return {
    id,
    title: `游戏 ${id}`,
    installPath: `D:\\Games\\${id}`,
    executablePath: `D:\\Games\\${id}\\${id}.exe`,
    coverPath: `D:\\covers\\${id}.jpg`,
    tags: ["视觉小说"],
    playCount: 2,
    totalPlaySeconds: 120,
    sessions: [{ sessionId: `s-${id}`, startedAt: "2026-09-01T00:00:00.000Z", endedAt: "2026-09-01T00:02:00.000Z", durationSeconds: 120 }],
    ...extra
  };
}

test('corrupt, future and invalid trash cannot be replaced by the next removal', () => {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'gal-trash-corrupt-'));
  try {
    for (const raw of ['{broken', 'null', '{}', JSON.stringify({version:99,entries:[]}), JSON.stringify({version:1,entries:[{game:{id:'a'},removedAt:'invalid'}]})]) {
      const repo = createTrashRepository({ getUserDataPath: () => root });
      fs.writeFileSync(repo.filePath(), raw);
      assert.throws(() => repo.read());
      assert.throws(() => repo.write({version:1,entries:[]}));
      assert.equal(fs.readFileSync(repo.filePath(), 'utf8'), raw);
    }
  } finally { assert.equal(path.dirname(path.resolve(root)),path.resolve(os.tmpdir())); fs.rmSync(root, { recursive: true, force: true }); }
});

test('trash recognizes a missing file by ENOENT and preserves unreadable failures', () => {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'gal-trash-fresh-'));
  try {
    const repo = createTrashRepository({getUserDataPath:()=>root});
    assert.deepEqual(repo.read(),{version:1,entries:[]});
    repo.write({version:1,entries:[]});
    assert.deepEqual(repo.read(),{version:1,entries:[]});
    const denied = createTrashRepository({getUserDataPath:()=>root,fsImpl:{mkdirSync(){},readFileSync(){throw Object.assign(new Error('missing path denied'),{code:'EACCES'})}}});
    assert.throws(()=>denied.read());
  } finally { assert.equal(path.dirname(path.resolve(root)),path.resolve(os.tmpdir())); fs.rmSync(root, { recursive: true, force: true }); }
});

test('a truncated staged tombstone write preserves the previous recovery snapshot', () => {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'gal-trash-torn-'));
  try {
    const repo = createTrashRepository({getUserDataPath:()=>root});
    repo.write({version:1,entries:[]});
    const previous = fs.readFileSync(repo.filePath(), 'utf8');
    const broken = createTrashRepository({getUserDataPath:()=>root,fsImpl:{...fs,writeFileSync(file, contents, encoding){fs.writeFileSync(file,String(contents).slice(0,5),encoding)}}});
    assert.throws(()=>broken.write({version:1,entries:[]}));
    assert.equal(fs.readFileSync(repo.filePath(),'utf8'),previous);
  } finally {
    assert.equal(path.dirname(path.resolve(root)),path.resolve(os.tmpdir()));
    fs.rmSync(root, {recursive:true,force:true});
  }
});

test("soft delete moves selected records into a 30-day tombstone without touching disk files", () => {
  const now = new Date("2026-09-16T12:00:00.000Z");
  const games = [game("a"), game("b")];
  const result = softDeleteGames(games, ["a"], { now });

  assert.deepEqual(result.games.map(item => item.id), ["b"]);
  assert.deepEqual(result.removed.map(item => item.game.id), ["a"]);
  assert.equal(result.removed[0].removedAt, now.toISOString());
  assert.equal(result.removed[0].expiresAt, new Date(now.getTime() + RETENTION_MS).toISOString());
  assert.deepEqual(result.trash.entries[0].game, games[0]);
  assert.deepEqual(games.map(item => item.id), ["a", "b"]);
  assert.deepEqual(result.skipped, []);
});

test("soft delete skips running entries and continues removing independent entries", () => {
  const games = [game("running"), game("stopped")];
  const result = softDeleteGames(games, ["running", "stopped"], {
    now: new Date("2026-09-16T12:00:00.000Z"),
    isRunning: item => item.id === "running"
  });

  assert.deepEqual(result.games.map(item => item.id), ["running"]);
  assert.deepEqual(result.removed.map(item => item.game.id), ["stopped"]);
  assert.deepEqual(result.skipped, [{ id: "running", reason: "running" }]);
});

test("soft delete does not treat the user progress status as a running process", () => {
  const result = softDeleteGames([game("finished", { status: "进行中" })], ["finished"], {
    now: new Date("2026-09-16T12:00:00.000Z")
  });

  assert.deepEqual(result.games, []);
  assert.deepEqual(result.removed.map(item => item.game.id), ["finished"]);
});

test("restores unexpired snapshots and preserves the complete game record", () => {
  const now = new Date("2026-09-16T12:00:00.000Z");
  const original = game("a", { bookshelfIds: ["shelf-1"], runAsAdministrator: true });
  const removed = softDeleteGames([original], ["a"], { now });
  const result = restoreGames([], removed.trash, ["a"], { now: new Date(now.getTime() + 1000) });

  assert.deepEqual(result.games, [original]);
  assert.deepEqual(result.restored.map(item => item.id), ["a"]);
  assert.deepEqual(result.trash.entries, []);
  assert.deepEqual(result.unavailable, []);
});

test("restore reports an active id conflict and leaves both records unchanged", () => {
  const now = new Date("2026-09-16T12:00:00.000Z");
  const removed = softDeleteGames([game("a", { title: "旧资料" })], ["a"], { now });
  const active = game("a", { title: "新资料" });
  const result = restoreGames([active], removed.trash, ["a"], { now });

  assert.deepEqual(result.games, [active]);
  assert.deepEqual(result.trash.entries.map(entry => entry.game.title), ["旧资料"]);
  assert.deepEqual(result.conflicts, [{ id: "a", reason: "already-active" }]);
});

test("expired entries are hidden from recent removals and purged at the retention boundary", () => {
  const removedAt = new Date("2026-08-17T12:00:00.000Z");
  const trash = softDeleteGames([game("a")], ["a"], { now: removedAt }).trash;
  const expiresAt = new Date(removedAt.getTime() + RETENTION_MS);
  const beforeExpiry = listRecentlyRemoved(trash, { now: new Date(expiresAt.getTime() - 1) });
  const atExpiry = listRecentlyRemoved(trash, { now: expiresAt });
  const purged = purgeExpiredTrash(trash, { now: expiresAt });

  assert.deepEqual(beforeExpiry.map(entry => entry.game.id), ["a"]);
  assert.deepEqual(atExpiry, []);
  assert.deepEqual(purged.purged.map(entry => entry.game.id), ["a"]);
  assert.deepEqual(purged.trash.entries, []);
});

test("restoring an expired entry reports expiration instead of resurrecting it", () => {
  const removedAt = new Date("2026-08-17T12:00:00.000Z");
  const trash = softDeleteGames([game("a")], ["a"], { now: removedAt }).trash;
  const result = restoreGames([], trash, ["a"], { now: new Date(removedAt.getTime() + RETENTION_MS) });

  assert.deepEqual(result.games, []);
  assert.deepEqual(result.restored, []);
  assert.deepEqual(result.expired, [{ id: "a", reason: "expired" }]);
  assert.deepEqual(result.trash.entries, []);
});

test("normalization drops malformed tombstones but keeps game snapshots and metadata fields intact", () => {
  const source = {
    version: 99,
    entries: [
      { id: "ok", game: game("a", { runAsAdministrator: true }), removedAt: "2026-09-16T00:00:00.000Z", expiresAt: "2026-10-16T00:00:00.000Z" },
      { id: "bad" },
      { id: "bad-date", game: game("b"), removedAt: "not-a-date", expiresAt: "2026-10-16T00:00:00.000Z" }
    ]
  };
  const normalized = normalizeTrashDocument(source);

  assert.equal(normalized.version, 1);
  assert.equal(normalized.entries.length, 1);
  assert.equal(normalized.entries[0].game.runAsAdministrator, true);
  assert.equal(normalized.entries[0].game.id, "a");
});

test("trash repository persists versioned tombstones under launcher library storage", () => {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), "gal-launcher-trash-test-"));
  try {
    const repository = createTrashRepository({ getUserDataPath: () => root });
    const value = repository.write({ entries: [{ id: "a", game: game("a"), removedAt: "2026-09-16T00:00:00.000Z", expiresAt: "2026-10-16T00:00:00.000Z" }] });

    assert.match(repository.filePath(), /library[\\/]recently-removed\.json$/);
    assert.equal(value.version, 1);
    assert.deepEqual(repository.read().entries.map(entry => entry.game.id), ["a"]);
  } finally {
    fs.rmSync(root, { recursive: true, force: true });
  }
});
