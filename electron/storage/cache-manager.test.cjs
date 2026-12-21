const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
let cacheManagerApi = {};
try {
  cacheManagerApi = require("./cache-manager.cjs");
} catch (error) {
  if (error.code !== "MODULE_NOT_FOUND") throw error;
}
const { createCacheManager, planCacheMigration } = cacheManagerApi;

function assertManagerExport() {
  assert.equal(typeof createCacheManager, "function", "cache manager API is not implemented yet");
}

test("requires an explicit cache root instead of defaulting to a working-directory folder", () => {
  assertManagerExport();
  assert.throws(() => createCacheManager({}), /userDataPath or cacheRoot/i);
});

function makeTempDir() {
  return fs.mkdtempSync(path.join(os.tmpdir(), "gal-cache-manager-"));
}

function write(root, relativePath, contents) {
  const filePath = path.join(root, relativePath);
  fs.mkdirSync(path.dirname(filePath), { recursive: true });
  fs.writeFileSync(filePath, contents);
  return filePath;
}

test("stats only the two regenerable cache trees and leaves saved assets untouched", (t) => {
  assertManagerExport();
  const userDataPath = makeTempDir();
  t.after(() => fs.rmSync(userDataPath, { recursive: true, force: true }));
  const libraryRoot = path.join(userDataPath, "library");
  write(libraryRoot, "cover-candidate-cache/a.json", "1234");
  write(libraryRoot, "cover-candidates/a.jpg", "123456");
  write(libraryRoot, "assets/cover.jpg", "saved-cover");
  write(libraryRoot, "games.json", "library-record");
  write(libraryRoot, "save-backups/game/save.dat", "save-data");

  const manager = createCacheManager({ userDataPath });
  const stats = manager.getStats();

  assert.equal(stats.totalBytes, 10);
  assert.deepEqual(stats.directories.map(({ name, fileCount, bytes }) => ({ name, fileCount, bytes })), [
    { name: "cover-candidate-cache", fileCount: 1, bytes: 4 },
    { name: "cover-candidates", fileCount: 1, bytes: 6 }
  ]);
  assert.equal(fs.readFileSync(path.join(libraryRoot, "assets/cover.jpg"), "utf8"), "saved-cover");
  assert.equal(fs.readFileSync(path.join(libraryRoot, "games.json"), "utf8"), "library-record");
  assert.equal(fs.readFileSync(path.join(libraryRoot, "save-backups/game/save.dat"), "utf8"), "save-data");
});

test("cleans least recently used cache files to the configured byte limit and skips in-use items", (t) => {
  assertManagerExport();
  const userDataPath = makeTempDir();
  t.after(() => fs.rmSync(userDataPath, { recursive: true, force: true }));
  const libraryRoot = path.join(userDataPath, "library");
  const oldest = write(libraryRoot, "cover-candidates/old.jpg", "old");
  const newest = write(libraryRoot, "cover-candidate-cache/new.json", "newer");
  const saved = write(libraryRoot, "assets/cover.jpg", "saved");
  const oldTime = new Date("2020-01-01T00:00:00Z");
  const newTime = new Date("2025-01-01T00:00:00Z");
  fs.utimesSync(oldest, oldTime, oldTime);
  fs.utimesSync(newest, newTime, newTime);

  const manager = createCacheManager({ userDataPath, isFileInUse: (filePath) => filePath === oldest });
  const result = manager.cleanToLimit(5);

  assert.equal(result.beforeBytes, 8);
  assert.equal(result.afterBytes, 3);
  assert.deepEqual(result.deleted, [newest]);
  assert.deepEqual(result.skipped, [oldest]);
  assert.deepEqual(result.skipReasons, [{ path: oldest, reason: "in-use" }]);
  assert.equal(fs.existsSync(oldest), true);
  assert.equal(fs.existsSync(saved), true);
});

test("plans migration without touching either source or destination", (t) => {
  assert.equal(typeof planCacheMigration, "function", "pure migration planner is not implemented yet");
  const userDataPath = makeTempDir();
  t.after(() => fs.rmSync(userDataPath, { recursive: true, force: true }));
  const sourceRoot = path.join(userDataPath, "library");
  const targetRoot = path.join(userDataPath, "chosen-cache-location");
  write(sourceRoot, "cover-candidate-cache/a.json", "cache");

  const plan = planCacheMigration(sourceRoot, targetRoot);

  assert.deepEqual(plan.directories.map(({ name, from, to }) => ({ name, from, to })), [
    {
      name: "cover-candidate-cache",
      from: path.join(sourceRoot, "cover-candidate-cache"),
      to: path.join(targetRoot, "cover-candidate-cache")
    },
    {
      name: "cover-candidates",
      from: path.join(sourceRoot, "cover-candidates"),
      to: path.join(targetRoot, "cover-candidates")
    }
  ]);
  assert.equal(fs.existsSync(targetRoot), false);
  assert.equal(fs.readFileSync(path.join(sourceRoot, "cover-candidate-cache/a.json"), "utf8"), "cache");
});

test("migration copies and verifies caches before switching, then supports rollback without deleting preexisting files", async (t) => {
  assertManagerExport();
  const userDataPath = makeTempDir();
  t.after(() => fs.rmSync(userDataPath, { recursive: true, force: true }));
  const sourceRoot = path.join(userDataPath, "library");
  const targetRoot = path.join(userDataPath, "chosen-cache-location");
  const sourceCache = write(sourceRoot, "cover-candidate-cache/a.json", "source-cache");
  const targetPreexisting = write(targetRoot, "cover-candidates/keep.jpg", "existing");
  let activeRoot = sourceRoot;
  const manager = createCacheManager({ cacheRoot: sourceRoot });

  const transaction = await manager.prepareMigration(targetRoot);
  assert.equal(activeRoot, sourceRoot);
  assert.equal(fs.readFileSync(path.join(targetRoot, "cover-candidate-cache/a.json"), "utf8"), "source-cache");
  assert.equal(fs.readFileSync(targetPreexisting, "utf8"), "existing");
  await transaction.commit(async (nextRoot) => { activeRoot = nextRoot; });
  assert.equal(activeRoot, targetRoot);
  assert.equal(fs.existsSync(sourceCache), true);

  await transaction.rollback(async (previousRoot) => { activeRoot = previousRoot; });
  assert.equal(activeRoot, sourceRoot);
  assert.equal(fs.existsSync(path.join(targetRoot, "cover-candidate-cache/a.json")), false);
  assert.equal(fs.readFileSync(targetPreexisting, "utf8"), "existing");
  assert.equal(fs.readFileSync(sourceCache, "utf8"), "source-cache");
});

test("migration refuses conflicting destination data and leaves both locations intact", async (t) => {
  assertManagerExport();
  const userDataPath = makeTempDir();
  t.after(() => fs.rmSync(userDataPath, { recursive: true, force: true }));
  const sourceRoot = path.join(userDataPath, "library");
  const targetRoot = path.join(userDataPath, "chosen-cache-location");
  const source = write(sourceRoot, "cover-candidate-cache/a.json", "source");
  const target = write(targetRoot, "cover-candidate-cache/a.json", "different");
  const manager = createCacheManager({ cacheRoot: sourceRoot });

  await assert.rejects(manager.prepareMigration(targetRoot), /conflict/i);
  assert.equal(fs.readFileSync(source, "utf8"), "source");
  assert.equal(fs.readFileSync(target, "utf8"), "different");
});

test("keeps copied caches available when configuration rollback fails, then allows a later rollback", async (t) => {
  assertManagerExport();
  const userDataPath = makeTempDir();
  t.after(() => fs.rmSync(userDataPath, { recursive: true, force: true }));
  const sourceRoot = path.join(userDataPath, "library");
  const targetRoot = path.join(userDataPath, "chosen-cache-location");
  write(sourceRoot, "cover-candidate-cache/a.json", "source-cache");
  const manager = createCacheManager({ cacheRoot: sourceRoot });
  const transaction = await manager.prepareMigration(targetRoot);
  let activeRoot = sourceRoot;
  let setterCalls = 0;
  const setActiveRoot = async (nextRoot) => {
    setterCalls += 1;
    if (setterCalls < 3) {
      if (nextRoot === targetRoot) activeRoot = targetRoot;
      throw new Error("configuration store unavailable");
    }
    activeRoot = nextRoot;
  };

  await assert.rejects(transaction.commit(setActiveRoot), /configuration store unavailable/);
  assert.equal(activeRoot, targetRoot);
  assert.equal(fs.readFileSync(path.join(targetRoot, "cover-candidate-cache/a.json"), "utf8"), "source-cache");
  await transaction.rollback(setActiveRoot);
  assert.equal(activeRoot, sourceRoot);
  assert.equal(fs.existsSync(path.join(targetRoot, "cover-candidate-cache/a.json")), false);
});

test("finalizes a committed migration by clearing only the two old cache trees", async (t) => {
  assertManagerExport();
  const userDataPath = makeTempDir();
  t.after(() => fs.rmSync(userDataPath, { recursive: true, force: true }));
  const sourceRoot = path.join(userDataPath, "library");
  const targetRoot = path.join(userDataPath, "chosen-cache-location");
  const sourceCandidate = write(sourceRoot, "cover-candidates/a.jpg", "temporary");
  const sourceMetadata = write(sourceRoot, "cover-candidate-cache/a.json", "temporary metadata");
  const savedCover = write(sourceRoot, "assets/cover.jpg", "saved cover");
  const manager = createCacheManager({ cacheRoot: sourceRoot });
  const transaction = await manager.prepareMigration(targetRoot);
  let activeRoot = sourceRoot;
  await transaction.commit(async (nextRoot) => { activeRoot = nextRoot; });

  assert.equal(fs.existsSync(sourceCandidate), true);
  assert.equal(typeof transaction.finalize, "function", "cache migration finalization is not implemented yet");
  const result = await transaction.finalize();

  assert.equal(activeRoot, targetRoot);
  assert.deepEqual(result.deleted.sort(), [sourceCandidate, sourceMetadata].sort());
  assert.equal(fs.existsSync(sourceCandidate), false);
  assert.equal(fs.existsSync(sourceMetadata), false);
  assert.equal(fs.readFileSync(savedCover, "utf8"), "saved cover");
  assert.equal(fs.readFileSync(path.join(targetRoot, "cover-candidates/a.jpg"), "utf8"), "temporary");
  await assert.rejects(transaction.rollback(async (previousRoot) => { activeRoot = previousRoot; }), /finalized/i);
});
