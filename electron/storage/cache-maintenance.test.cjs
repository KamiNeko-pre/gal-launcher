const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const os = require("node:os");
const { createWriteGate } = require("./write-gate.cjs");
const { createCacheManager } = require("./cache-manager.cjs");

let cleanCacheWithPausedWrites;
let createCacheMaintenance;
try {
  ({ cleanCacheWithPausedWrites, createCacheMaintenance } = require("./cache-maintenance.cjs"));
} catch {
  // Keep the red phase as an assertion failure instead of a module-load error.
}

function makeTempDir() {
  return fs.mkdtempSync(path.join(os.tmpdir(), "gal-cache-maintenance-"));
}

function write(root, relativePath, contents) {
  const filePath = path.join(root, relativePath);
  fs.mkdirSync(path.dirname(filePath), { recursive: true });
  fs.writeFileSync(filePath, contents);
  return filePath;
}

test("cache cleaning drains active writes and blocks new writes until cleanup finishes", async () => {
  assert.equal(typeof cleanCacheWithPausedWrites, "function", "cache maintenance entry point is not implemented");
  const gate = createWriteGate();
  let finishWrite;
  let cleanupStarted = false;
  let markCleanupStarted;
  const cleanupEntered = new Promise(resolve => { markCleanupStarted = resolve; });
  let finishCleanup;
  const activeWrite = gate.withWrite(() => new Promise(resolve => { finishWrite = resolve; }));
  const cleaning = cleanCacheWithPausedWrites({
    writeGate: gate,
    limitBytes: 1024,
    saveLimit: async () => {},
    cleanToLimit: () => {
      cleanupStarted = true;
      markCleanupStarted();
      return new Promise(resolve => { finishCleanup = resolve; });
    }
  });
  const nextWrite = gate.withWrite(async () => "written");

  await Promise.resolve();
  assert.equal(cleanupStarted, false, "cleanup must wait for the active writer to drain");
  finishWrite();
  await activeWrite;
  await cleanupEntered;
  assert.equal(cleanupStarted, true);
  let nextWriteFinished = false;
  void nextWrite.then(() => { nextWriteFinished = true; });
  await Promise.resolve();
  assert.equal(nextWriteFinished, false, "new writes must remain blocked during cleanup");
  finishCleanup({ deleted: 2 });
  assert.deepEqual(await cleaning, { deleted: 2 });
  assert.equal(await nextWrite, "written");
});

test("cache cleaning resumes writes even when cleanup fails", async () => {
  assert.equal(typeof cleanCacheWithPausedWrites, "function", "cache maintenance entry point is not implemented");
  const gate = createWriteGate();
  await assert.rejects(cleanCacheWithPausedWrites({
    writeGate: gate,
    limitBytes: 2048,
    saveLimit: async () => {},
    cleanToLimit: async () => { throw new Error("disk failure"); }
  }), /disk failure/);
  assert.equal(await gate.withWrite(async () => "resumed"), "resumed");
});

test("invalid cache limits never pause writes or mutate settings", async () => {
  assert.equal(typeof cleanCacheWithPausedWrites, "function", "cache maintenance entry point is not implemented");
  const gate = createWriteGate();
  let saveCalled = false;
  await assert.rejects(cleanCacheWithPausedWrites({
    writeGate: gate,
    limitBytes: -1,
    saveLimit: async () => { saveCalled = true; },
    cleanToLimit: async () => ({})
  }), /容量上限无效/);
  assert.equal(saveCalled, false);
  assert.equal(await gate.withWrite(async () => "still writable"), "still writable");
});

test("cover candidate index writes use the same gate as migration", () => {
  const main = fs.readFileSync(path.join(__dirname, "..", "main.cjs"), "utf8");
  const start = main.indexOf("function writeCoverCandidateCache");
  const end = main.indexOf("\nasync function downloadCandidate", start);
  assert.ok(start >= 0 && end > start, "cover candidate cache writer must remain identifiable");
  const writer = main.slice(start, end);
  assert.match(writer, /withCacheWrite/, "cache index writes must trigger limit enforcement after writing");
  assert.match(writer, /coverCachePath\(game\)/, "the active cache root must be resolved inside the write gate");

  for (const [name, endMarker] of [
    ["downloadOnlineImage", "\nasync function enrichOnlineMetadata"],
    ["downloadCandidate", "\nasync function"]
  ]) {
    const writerStart = main.indexOf(`async function ${name}`);
    const writerEnd = name === "downloadCandidate"
      ? main.indexOf(endMarker, writerStart + 20)
      : main.indexOf(endMarker, writerStart + 20);
    assert.ok(writerStart >= 0 && writerEnd > writerStart, `${name} cache writer must remain identifiable`);
    assert.match(main.slice(writerStart, writerEnd), /withCacheWrite/, `${name} must trigger automatic limit enforcement`);
  }

  const limitStart = main.indexOf('ipcMain.handle("cache:setLimit"');
  const limitEnd = main.indexOf('\nipcMain.handle("cache:clean"', limitStart);
  assert.ok(limitStart >= 0 && limitEnd > limitStart, "cache limit handler must remain identifiable");
  assert.match(main.slice(limitStart, limitEnd), /cacheMaintenance\.clean/, "lowering the limit must clean immediately");
});

test("cache maintenance automatically evicts least recently used files after a write exceeds the limit", async (t) => {
  assert.equal(typeof createCacheMaintenance, "function", "serialized cache maintenance is not implemented");
  const root = makeTempDir();
  t.after(() => fs.rmSync(root, { recursive: true, force: true }));
  const oldFile = write(root, "cover-candidates/old.jpg", "old");
  const newestFile = write(root, "cover-candidate-cache/new.json", "newer");
  const savedFile = write(root, "assets/selected-cover.jpg", "saved");
  const oldTime = new Date("2020-01-01T00:00:00Z");
  const newTime = new Date("2025-01-01T00:00:00Z");
  fs.utimesSync(oldFile, oldTime, oldTime);
  fs.utimesSync(newestFile, newTime, newTime);
  let limitBytes = 7;
  const manager = createCacheManager({ cacheRoot: root });
  const gate = createWriteGate();
  const maintenance = createCacheMaintenance({ writeGate: gate });

  const result = await maintenance.enforceAfterWrite({
    getLimitBytes: () => limitBytes,
    getTotalBytes: () => manager.getStats().totalBytes,
    cleanToLimit: value => manager.cleanToLimit(value)
  });

  assert.deepEqual(result.deleted, [oldFile]);
  assert.equal(result.afterBytes, 5);
  assert.equal(fs.existsSync(newestFile), true);
  assert.equal(fs.existsSync(savedFile), true);

  limitBytes = 5;
  assert.equal(await maintenance.enforceAfterWrite({
    getLimitBytes: () => limitBytes,
    getTotalBytes: () => manager.getStats().totalBytes,
    cleanToLimit: value => manager.cleanToLimit(value)
  }), null, "a cache already within its configured limit must not be cleaned");
});

test("lowering the cache limit saves it and immediately applies LRU cleanup", async (t) => {
  assert.equal(typeof createCacheMaintenance, "function", "serialized cache maintenance is not implemented");
  const root = makeTempDir();
  t.after(() => fs.rmSync(root, { recursive: true, force: true }));
  const oldest = write(root, "cover-candidates/old.jpg", "old");
  const newer = write(root, "cover-candidate-cache/new.json", "newer");
  const oldTime = new Date("2020-01-01T00:00:00Z");
  const newTime = new Date("2025-01-01T00:00:00Z");
  fs.utimesSync(oldest, oldTime, oldTime);
  fs.utimesSync(newer, newTime, newTime);
  const manager = createCacheManager({ cacheRoot: root });
  const gate = createWriteGate();
  const maintenance = createCacheMaintenance({ writeGate: gate });
  let savedLimit = 10;

  const result = await maintenance.clean({
    limitBytes: 5,
    saveLimit: value => { savedLimit = value; },
    cleanToLimit: value => manager.cleanToLimit(value)
  });

  assert.equal(savedLimit, 5);
  assert.deepEqual(result.deleted, [oldest]);
  assert.equal(fs.existsSync(newer), true);
  assert.equal(await gate.withWrite(async () => "writes resumed"), "writes resumed");
});

test("concurrent automatic and explicit cleanups serialize instead of colliding on the write gate", async (t) => {
  assert.equal(typeof createCacheMaintenance, "function", "serialized cache maintenance is not implemented");
  const root = makeTempDir();
  t.after(() => fs.rmSync(root, { recursive: true, force: true }));
  write(root, "cover-candidates/a.jpg", "12345678");
  const manager = createCacheManager({ cacheRoot: root });
  const gate = createWriteGate();
  const maintenance = createCacheMaintenance({ writeGate: gate });
  const callbacks = [];

  const automatic = maintenance.enforceAfterWrite({
    getLimitBytes: () => 4,
    getTotalBytes: () => manager.getStats().totalBytes,
    cleanToLimit: value => { callbacks.push("automatic"); return manager.cleanToLimit(value); }
  });
  const explicit = maintenance.clean({
    limitBytes: 2,
    saveLimit: async () => { callbacks.push("save-limit"); },
    cleanToLimit: value => { callbacks.push("explicit"); return manager.cleanToLimit(value); }
  });

  await Promise.all([automatic, explicit]);
  assert.deepEqual(callbacks, ["automatic", "save-limit", "explicit"]);
  assert.equal(manager.getStats().totalBytes, 0);
  assert.equal(await gate.withWrite(async () => "writes resumed"), "writes resumed");
});
