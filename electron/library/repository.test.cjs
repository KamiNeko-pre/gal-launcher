const test = require("node:test");
const assert = require("node:assert/strict");
const { createLibraryRepository } = require("./repository.cjs");
const { CURRENT_VERSION } = require("./bookshelves.cjs");

function memoryFs() {
  const files = new Map();
  return {
    files,
    mkdirSync() {},
    readFileSync(file) { if (!files.has(file)) throw Object.assign(new Error("missing"), { code: "ENOENT" }); return files.get(file); },
    writeFileSync(file, value) { files.set(file, value); },
    // The real repository writes atomically through a temp file and a rename.
    // Without these the tests would take a different code path than production.
    renameSync(from, to) { files.set(to, files.get(from)); files.delete(from); },
    unlinkSync(file) { files.delete(file); }
  };
}

test('only ENOENT means a missing library; message text never authorizes replacement', () => {
  for (const code of ['EACCES', 'EIO', undefined]) {
    const fsImpl = memoryFs();
    fsImpl.readFileSync = () => { throw Object.assign(new Error('cannot read missing-library/games.json'), { code }); };
    const repo = createLibraryRepository({ getUserDataPath: () => 'C:/missing-library', fsImpl });
    assert.throws(() => repo.readDocument(), error => error.code === 'LIBRARY_UNREADABLE');
    assert.throws(() => repo.writeDocument({ games: [] }));
    assert.equal(fsImpl.files.size, 0);
  }
  const fsImpl = memoryFs();
  fsImpl.readFileSync = () => { throw Object.assign(new Error('找不到文件'), { code: 'ENOENT' }); };
  assert.deepEqual(createLibraryRepository({ getUserDataPath: () => 'C:/fresh', fsImpl }).readDocument().games, []);
});

test("direct writes refuse unreadable existing libraries even before the first read", () => {
  for (const contents of ['{broken', JSON.stringify({ version: 3, games: {} }), JSON.stringify({ version: 99, games: [] })]) {
    const fsImpl = memoryFs();
    const repo = createLibraryRepository({ getUserDataPath: () => 'C:\\direct-write', fsImpl });
    fsImpl.files.set(repo.dataPath(), contents);
    assert.throws(() => repo.writeDocument({ version: 3, games: [] }));
    assert.equal(fsImpl.files.get(repo.dataPath()), contents);
    repo.restoreFromBackup({ version: 3, games: [{ id: 'restored' }] });
    assert.equal(repo.readDocument().games[0].id, 'restored');
  }
});

test("future input cannot be silently downgraded by write or explicit restore", () => {
  const fsImpl = memoryFs();
  const repo = createLibraryRepository({ getUserDataPath: () => 'C:\\future-input', fsImpl });
  for (const write of [value => repo.writeDocument(value), value => repo.restoreFromBackup(value)]) {
    assert.throws(() => write({ version: 99, games: [] }), error => error.kind === 'future-version');
  }
  repo.writeDocument({ version: 3, games: [{ id: 'valid' }] });
  assert.equal(repo.readLibrary()[0].id, 'valid');
});

test("repository round-trips library data and keeps backup envelope", () => {
  const fsImpl = memoryFs();
  const repo = createLibraryRepository({ getUserDataPath: () => "C:\\perf-user", fsImpl });
  const games = [{ id: "1", title: "Test" }];
  assert.deepEqual(repo.writeLibrary(games), games);
  assert.deepEqual(repo.readLibrary(), games.map(game => ({ ...game, bookshelfIds: [] })));
  const backup = repo.backupPayload();
  assert.equal(backup.app, "Gal Launcher");
  assert.deepEqual(backup.games, games.map(game => ({ ...game, bookshelfIds: [] })));
});

// SAFE-01: a corrupt library must surface as an error, not as an empty one.
test("a corrupt library file raises a recoverable error instead of an empty library", () => {
  const fsImpl = memoryFs();
  const repo = createLibraryRepository({ getUserDataPath: () => "C:\\corrupt-user", fsImpl });
  fsImpl.files.set(repo.dataPath(), "not-json");

  assert.throws(() => repo.readLibrary(), error => {
    assert.equal(error.name, "LibraryReadError");
    assert.equal(error.code, "LIBRARY_UNREADABLE");
    assert.equal(error.kind, "corrupt");
    assert.equal(error.libraryPath, repo.dataPath());
    return true;
  });
});

test("writes stay blocked after a failed read so the file cannot be overwritten", () => {
  const fsImpl = memoryFs();
  const repo = createLibraryRepository({ getUserDataPath: () => "C:\\blocked-user", fsImpl });
  fsImpl.files.set(repo.dataPath(), "{ broken");
  assert.throws(() => repo.readDocument(), /已损坏/);

  assert.throws(() => repo.writeDocument({ version: 2, games: [], bookshelves: [] }), /已损坏/);
  assert.equal(fsImpl.files.get(repo.dataPath()), "{ broken");
});

// SAFE-02: a read that fails for a reason other than "missing" is not first run.
test("a denied read is reported as blocked rather than as a first run", () => {
  const fsImpl = memoryFs();
  fsImpl.readFileSync = () => { const error = new Error("EACCES: permission denied"); error.code = "EACCES"; throw error; };
  const repo = createLibraryRepository({ getUserDataPath: () => "C:\\denied-user", fsImpl });

  assert.throws(() => repo.readDocument(), error => error.kind === "unreadable" && /permission denied/.test(error.message));
  assert.throws(() => repo.writeLibrary([]), /无法读取游戏库/);
});

// SAFE-03: a genuine first run is still an empty library, with no error.
test("a genuinely absent library is an empty first run", () => {
  const fsImpl = memoryFs();
  const repo = createLibraryRepository({ getUserDataPath: () => "C:\\firstrun-user", fsImpl });

  assert.deepEqual(repo.readLibrary(), []);
  assert.equal(repo.libraryStatus().state, "empty");
  repo.writeLibrary([{ id: "a", title: "首次添加" }]);
  assert.equal(repo.readLibrary().length, 1);
  assert.equal(repo.libraryStatus().state, "ok");
});

// SAFE-04: a future schema is refused rather than downgraded.
test("a future document version is refused without downgrading", () => {
  const fsImpl = memoryFs();
  const repo = createLibraryRepository({ getUserDataPath: () => "C:\\future-user", fsImpl });
  fsImpl.files.set(repo.dataPath(), JSON.stringify({ version: 99, games: [{ id: "a" }], bookshelves: [] }));

  assert.throws(() => repo.readDocument(), error => error.kind === "future-version" && error.libraryVersion === 99);
  assert.equal(fsImpl.files.get(repo.dataPath()), JSON.stringify({ version: 99, games: [{ id: "a" }], bookshelves: [] }));
});

// Plan T01: a write must be verified before it becomes the only copy.
function verifyingFs(options = {}) {
  const files = new Map();
  const state = { renames: [], unlinks: [] };
  const fsImpl = {
    files,
    state,
    mkdirSync() {},
    readFileSync(file) {
      if (options.readError) throw options.readError(file);
      if (!files.has(file)) throw Object.assign(new Error("missing"), { code: "ENOENT" });
      return files.get(file);
    },
    writeFileSync(file, value) {
      if (options.writeError) throw options.writeError(file);
      files.set(file, options.truncateWrite ? value.slice(0, Math.max(1, value.length - 40))
        : options.alteredWrite ? value.replace('"second"', '"tampered"')
        : value);
    },
    renameSync(from, to) {
      state.renames.push([from, to]);
      if (options.renameError) {
        const error = options.renameError(from, to);
        if (error) throw error;
      }
      files.set(to, files.get(from));
      files.delete(from);
    },
    unlinkSync(file) { state.unlinks.push(file); files.delete(file); }
  };
  return fsImpl;
}

test("a truncated staged write never replaces the library", () => {
  const fsImpl = verifyingFs({ truncateWrite: true });
  const repo = createLibraryRepository({ getUserDataPath: () => "C:\\verify-user", fsImpl });
  const original = JSON.stringify({ version: 2, games: [{ id: "keep" }], bookshelves: [] });
  fsImpl.files.set(repo.dataPath(), original);

  assert.throws(() => repo.writeDocument({ version: 2, games: [{ id: "new" }], bookshelves: [] }), error => {
    assert.equal(error.name, "LibraryWriteError");
    assert.equal(error.kind, "verify-unparseable");
    return true;
  });
  assert.equal(fsImpl.files.get(repo.dataPath()), original);
  assert.equal(fsImpl.state.renames.length, 0);
  assert.equal(fsImpl.state.unlinks.some(file => file.endsWith(".tmp")), true);
});

test("a staged write that parses but differs from what we meant to save is rejected", () => {
  const fsImpl = verifyingFs({ alteredWrite: true });
  const repo = createLibraryRepository({ getUserDataPath: () => "C:\\alter-user", fsImpl });
  const original = JSON.stringify({ version: 2, games: [{ id: "keep" }], bookshelves: [] });
  fsImpl.files.set(repo.dataPath(), original);

  assert.throws(() => repo.writeDocument({ version: 2, games: [{ id: "second" }], bookshelves: [] }),
    error => error.kind === "verify-mismatch");
  assert.equal(fsImpl.files.get(repo.dataPath()), original);
});

test("a staged write that is not parseable never replaces the library", () => {
  const files = new Map();
  const fsImpl = {
    files,
    mkdirSync() {},
    readFileSync(file) { if (!files.has(file)) throw Object.assign(new Error("missing"), { code: "ENOENT" }); return files.get(file); },
    // Silently swap in garbage that is still "readable" but not JSON.
    writeFileSync(file, value) { files.set(file, file.endsWith(".tmp") ? "{ not json" : value); },
    renameSync(from, to) { files.set(to, files.get(from)); files.delete(from); },
    unlinkSync(file) { files.delete(file); }
  };
  const repo = createLibraryRepository({ getUserDataPath: () => "C:\\garbage-user", fsImpl });
  const original = JSON.stringify({ version: 2, games: [{ id: "keep" }], bookshelves: [] });
  files.set(repo.dataPath(), original);

  assert.throws(() => repo.writeDocument({ version: 2, games: [{ id: "new" }], bookshelves: [] }),
    error => error.kind === "verify-unparseable");
  assert.equal(files.get(repo.dataPath()), original);
});

test("a failed write reports a classified error and keeps the previous file", () => {
  const fsImpl = verifyingFs({ writeError: () => Object.assign(new Error("ENOSPC: no space left on device"), { code: "ENOSPC" }) });
  const repo = createLibraryRepository({ getUserDataPath: () => "C:\\full-user", fsImpl });
  const original = JSON.stringify({ version: 2, games: [{ id: "keep" }], bookshelves: [] });
  fsImpl.files.set(repo.dataPath(), original);

  assert.throws(() => repo.writeDocument({ version: 2, games: [{ id: "new" }], bookshelves: [] }), error => {
    assert.equal(error.code, "LIBRARY_WRITE_FAILED");
    assert.equal(error.kind, "write-failed");
    assert.match(error.message, /no space left/);
    return true;
  });
  assert.equal(fsImpl.files.get(repo.dataPath()), original);
});

test("a failed replace keeps the previous file and reports the reason", () => {
  const fsImpl = verifyingFs({ renameError: (_from, to) => to.endsWith('games.json') ? Object.assign(new Error("EPERM: operation not permitted"), { code: "EPERM" }) : null });
  const repo = createLibraryRepository({ getUserDataPath: () => "C:\\locked-user", fsImpl });
  const original = JSON.stringify({ version: 2, games: [{ id: "keep" }], bookshelves: [] });
  fsImpl.files.set(repo.dataPath(), original);

  assert.throws(() => repo.writeDocument({ version: 2, games: [{ id: "new" }], bookshelves: [] }),
    error => error.kind === "replace-failed" && /原文件已保留/.test(error.message));
  assert.equal(fsImpl.files.get(repo.dataPath()), original);
});

test("a write refuses to start when the current file cannot be read", () => {
  const fsImpl = verifyingFs({ readError: () => Object.assign(new Error("EACCES"), { code: "EACCES" }) });
  const repo = createLibraryRepository({ getUserDataPath: () => "C:\\denied-write", fsImpl });

  assert.throws(() => repo.writeDocument({ version: 2, games: [], bookshelves: [] }),
    error => error.kind === "unreadable");
  assert.equal(fsImpl.state.renames.length, 0);
});

test("a plain write is still refused after a failed read", () => {
  const fsImpl = memoryFs();
  const repo = createLibraryRepository({ getUserDataPath: () => "C:\\still-blocked", fsImpl });
  fsImpl.files.set(repo.dataPath(), "{ corrupt");
  assert.throws(() => repo.readDocument());
  // The escape hatch is restoreFromBackup only; writeDocument stays guarded.
  assert.throws(() => repo.writeDocument({ version: CURRENT_VERSION, games: [], bookshelves: [] }), /已损坏/);
  assert.equal(fsImpl.files.get(repo.dataPath()), "{ corrupt");
});

test("a successful write keeps the previous contents as a .bak alongside", () => {
  const fsImpl = verifyingFs();
  const repo = createLibraryRepository({ getUserDataPath: () => "C:\\backup-user", fsImpl });
  repo.writeDocument({ version: 2, games: [{ id: "first" }], bookshelves: [] });
  repo.writeDocument({ version: 2, games: [{ id: "second" }], bookshelves: [] });

  const backup = fsImpl.files.get(`${repo.dataPath()}.bak`);
  assert.ok(backup, "a .bak copy of the previous file should exist");
  assert.equal(JSON.parse(backup).games[0].id, "first");
  assert.equal(repo.readLibrary()[0].id, "second");
  assert.equal(fsImpl.state.renames.filter(([, target]) => target === repo.dataPath()).length, 2);
  assert.ok(fsImpl.state.renames.findIndex(([, target]) => target.endsWith('.bak')) < fsImpl.state.renames.length - 1);
});

// A blocked library must still be recoverable, otherwise the recovery panel's
// "restore from backup" button cannot possibly work.
test("an explicit restore replaces a blocked library and unblocks it", () => {
  const fsImpl = memoryFs();
  const repo = createLibraryRepository({ getUserDataPath: () => "C:\\restore-user", fsImpl });
  fsImpl.files.set(repo.dataPath(), "{ corrupt");
  assert.throws(() => repo.readDocument(), /已损坏/);

  const restored = repo.restoreFromBackup({
    version: CURRENT_VERSION,
    games: [{ id: "g1", title: "恢复的游戏" }],
    bookshelves: []
  });
  assert.equal(restored.games.length, 1);
  assert.equal(repo.blockedError, null);
  assert.equal(repo.libraryStatus().state, "ok");
  assert.deepEqual(repo.readLibrary().map(game => game.id), ["g1"]);

  // Normal writes work again once the file is readable.
  repo.writeLibrary([{ id: "g2", title: "恢复后可继续编辑" }]);
  assert.deepEqual(repo.readLibrary().map(game => game.id), ["g2"]);
});

test("a plain write is still refused after a failed read", () => {
  const fsImpl = memoryFs();
  const repo = createLibraryRepository({ getUserDataPath: () => "C:\\still-blocked", fsImpl });
  fsImpl.files.set(repo.dataPath(), "{ corrupt");
  assert.throws(() => repo.readDocument());
  // The escape hatch is restoreFromBackup only; writeDocument stays guarded.
  assert.throws(() => repo.writeDocument({ version: CURRENT_VERSION, games: [], bookshelves: [] }), /已损坏/);
  assert.equal(fsImpl.files.get(repo.dataPath()), "{ corrupt");
});

test("libraryStatus distinguishes empty, ok and blocked without throwing", () => {
  const fsImpl = memoryFs();
  const empty = createLibraryRepository({ getUserDataPath: () => "C:\\status-empty", fsImpl });
  assert.equal(empty.libraryStatus().state, "empty");
  empty.writeLibrary([{ id: "a" }]);
  assert.equal(empty.libraryStatus().state, "ok");

  const broken = createLibraryRepository({ getUserDataPath: () => "C:\\status-broken", fsImpl });
  fsImpl.files.set(broken.dataPath(), "nope");
  assert.equal(broken.libraryStatus().state, "blocked");
  assert.equal(broken.libraryStatus().kind, "corrupt");
});

test("repository migrates old arrays and persists bookshelf documents", () => {
  const fsImpl = memoryFs();
  const repo = createLibraryRepository({ getUserDataPath: () => "C:\\perf-user", fsImpl });
  fsImpl.files.set(repo.dataPath(), JSON.stringify([{ id: "a", title: "旧游戏" }]));
  const migrated = repo.readDocument();
  assert.equal(migrated.version, CURRENT_VERSION);
  assert.deepEqual(migrated.games[0].bookshelfIds, []);
  repo.writeDocument({ ...migrated, bookshelves: [{ id: "rain", name: "雨天" }], games: [{ ...migrated.games[0], bookshelfIds: ["rain"] }] });
  assert.deepEqual(repo.readDocument().games[0].bookshelfIds, ["rain"]);
});

test("repository stages document writes before replacing the target", () => {
  const files = new Map();
  const renames = [];
  const fsImpl = {
    mkdirSync() {},
    readFileSync(file) { if (!files.has(file)) throw Object.assign(new Error("missing"), { code: "ENOENT" }); return files.get(file); },
    writeFileSync(file, value) { files.set(file, value); },
    renameSync(from, to) { renames.push([from, to]); files.set(to, files.get(from)); files.delete(from); },
    unlinkSync(file) { files.delete(file); }
  };
  const repo = createLibraryRepository({ getUserDataPath: () => "C:\\atomic-user", fsImpl });

  repo.writeDocument({ version: 2, games: [{ id: "a", title: "Test" }], bookshelves: [] });

  assert.equal(renames.length, 1);
  assert.equal(renames[0][1], repo.dataPath());
  assert.equal([...files.keys()].some(file => file.endsWith(".tmp")), false);
});

test("backup payload preserves user-created bookshelves and collection order", () => {
  const fsImpl = memoryFs();
  const repo = createLibraryRepository({ getUserDataPath: () => "C:\\perf-user", fsImpl });
  const document = {
    version: 3,
    revision: 4,
    bookshelves: [{ id: "mood-rain", name: "雨天", createdAt: "2026-09-09T00:00:00.000Z" }],
    games: [{ id: "1", title: "Test", bookshelfIds: ["mood-rain"] }, { id: "2", title: "Other", bookshelfIds: [] }],
    collectionPreferences: { "shelf:mood-rain": { sort: "manual", direction: "asc", gameOrderIds: ["1"] } }
  };
  const backup = repo.backupPayload(document);
  assert.equal(backup.version, 3);
  assert.deepEqual(backup.bookshelves, document.bookshelves);
  assert.equal(backup.games.length, 2);
  assert.deepEqual(backup.collectionPreferences["shelf:mood-rain"].gameOrderIds, ["1"]);
});

test("a backup taken from a legacy library still reports the current version", () => {
  const fsImpl = memoryFs();
  const repo = createLibraryRepository({ getUserDataPath: () => "C:\\legacy-backup", fsImpl });
  fsImpl.files.set(repo.dataPath(), JSON.stringify([{ id: "a", title: "旧" }]));
  const backup = repo.backupPayload();
  assert.equal(backup.version, CURRENT_VERSION);
  assert.equal(backup.games.length, 1);
  assert.ok(backup.collectionPreferences, "a backup must carry collection preferences");
});
