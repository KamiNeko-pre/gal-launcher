const test = require("node:test");
const assert = require("node:assert/strict");
const {
  mergeIntoRevision,
  normalizeRevision,
  preserveCollectionPreferences,
  withNextRevision
} = require("./revision-guard.cjs");

const game = (id, extra = {}) => ({ id, title: `游戏 ${id}`, ...extra });

test("revision normalises to a non-negative integer", () => {
  assert.equal(normalizeRevision(undefined), 0);
  assert.equal(normalizeRevision(null), 0);
  assert.equal(normalizeRevision(-5), 0);
  assert.equal(normalizeRevision(7), 7);
  assert.equal(normalizeRevision(7.9), 7);
  assert.equal(normalizeRevision("12"), 0);
});

test("every commit stamps the next revision", () => {
  assert.equal(withNextRevision({ revision: 3 }).revision, 4);
  assert.equal(withNextRevision({}).revision, 1);
  assert.equal(withNextRevision(null).revision, 1);
});

// Plan DATA-08: a metadata result arriving while the user edits must not
// overwrite authoritative play state with a stale snapshot.
test("a stale snapshot cannot roll back play time, sessions or launch count", () => {
  const stored = {
    games: [game("a", {
      playCount: 9,
      totalPlaySeconds: 7200,
      lastPlayedAt: "2026-09-11T03:28:37.788Z",
      sessions: [{ sessionId: "s1", durationSeconds: 60 }],
      currentSessionId: null,
      currentSessionStartedAt: null
    })]
  };
  // The renderer still holds the pre-session values.
  const incoming = { games: [game("a", { playCount: 3, totalPlaySeconds: 0, lastPlayedAt: null, sessions: [] })] };

  const merged = mergeIntoRevision(incoming, stored);
  const restored = merged.games[0];
  assert.equal(restored.playCount, 9);
  assert.equal(restored.totalPlaySeconds, 7200);
  assert.equal(restored.sessions.length, 1);
  assert.equal(restored.lastPlayedAt, "2026-09-11T03:28:37.788Z");
});

test("a stale snapshot cannot clear a running session", () => {
  const stored = {
    games: [game("a", {
      playCount: 1,
      totalPlaySeconds: 60,
      currentSessionId: "live-session",
      currentSessionStartedAt: "2026-09-29T12:00:00.000Z"
    })]
  };
  const incoming = { games: [game("a", { playCount: 0, totalPlaySeconds: 0, currentSessionId: null, currentSessionStartedAt: null })] };
  const restored = mergeIntoRevision(incoming, stored).games[0];
  assert.equal(restored.currentSessionId, "live-session");
  assert.equal(restored.currentSessionStartedAt, "2026-09-29T12:00:00.000Z");
});

// Launch settings are per-game choices the main process also owns.
test("admin, ISO and enhancement settings survive a stale save", () => {
  const stored = {
    games: [game("a", {
      playCount: 2,
      totalPlaySeconds: 100,
      runAsAdministrator: true,
      isoPath: "D:\\disk\\game.iso",
      isoInternalPath: "setup.exe",
      localeEmulator: { enabled: true, executablePath: "D:\\LE\\LEProc.exe" },
      magpieEnabled: true
    })]
  };
  const incoming = { games: [game("a", { playCount: 0, totalPlaySeconds: 0 })] };
  const restored = mergeIntoRevision(incoming, stored).games[0];
  assert.equal(restored.runAsAdministrator, true);
  assert.equal(restored.isoPath, "D:\\disk\\game.iso");
  assert.equal(restored.isoInternalPath, "setup.exe");
  assert.equal(restored.localeEmulator.enabled, true);
  assert.equal(restored.magpieEnabled, true);
});

test("display state from the renderer is kept", () => {
  const stored = { games: [game("a", { title: "旧标题", playCount: 1, totalPlaySeconds: 10 })] };
  const incoming = { games: [game("a", { title: "用户改过的标题", coverPath: "D:\\new.jpg", rating: 9, tags: ["悬疑"] })] };
  const merged = mergeIntoRevision(incoming, stored).games[0];
  assert.equal(merged.title, "用户改过的标题", "the user's own edit must survive");
  assert.equal(merged.coverPath, "D:\\new.jpg");
  assert.equal(merged.rating, 9);
  assert.deepEqual(merged.tags, ["悬疑"]);
});

test("a game the main process does not know is added rather than dropped", () => {
  const stored = { games: [game("a", { playCount: 1, totalPlaySeconds: 10 })] };
  const incoming = { games: [game("a"), game("b", { title: "新游戏" })] };
  const merged = mergeIntoRevision(incoming, stored);
  assert.equal(merged.games.length, 2);
  assert.equal(merged.games[1].id, "b");
});

test("a removed game is not resurrected by the guard", () => {
  const stored = { games: [game("a", { playCount: 1, totalPlaySeconds: 10 })] };
  // The renderer no longer has "a" because the user removed it.
  const incoming = { games: [] };
  assert.deepEqual(mergeIntoRevision(incoming, stored).games, []);
});

test("collection preferences are preserved when a save does not carry them", () => {
  const stored = { collectionPreferences: { all: { sort: "manual", direction: "asc", gameOrderIds: ["b", "a"] } } };
  const next = preserveCollectionPreferences({ games: [] }, stored);
  assert.deepEqual(next.collectionPreferences.all.gameOrderIds, ["b", "a"]);
});

test("preferences the renderer did send are not overwritten", () => {
  const stored = { collectionPreferences: { all: { sort: "title", direction: "asc", gameOrderIds: [] } } };
  const incoming = { games: [], collectionPreferences: { all: { sort: "manual", direction: "desc", gameOrderIds: ["a"] } } };
  const next = preserveCollectionPreferences(incoming, stored);
  assert.equal(next.collectionPreferences.all.sort, "manual");
});

test("a document with no stored preferences is left alone", () => {
  const next = preserveCollectionPreferences({ games: [] }, { games: [] });
  assert.equal(next.collectionPreferences, undefined);
});

test("the merged document always advances the revision", () => {
  const stored = { games: [], revision: 41 };
  const merged = mergeIntoRevision({ games: [] }, stored);
  assert.equal(merged.revision, 42);
});
