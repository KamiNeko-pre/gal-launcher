const test = require("node:test");
const assert = require("node:assert/strict");

const {
  deriveInstallationStatus,
  inspectLaunchTarget,
  stripTransientInstallationState,
  stripTransientInstallationStates,
} = require("./launch-target.cjs");

test("stored missing status is removed without checking the disk", () => {
  const original = {
    id: "deleted-game",
    title: "已通关后删除的游戏",
    executablePath: "D:\\removed\\game.exe",
    installationStatus: "missing",
    totalPlaySeconds: 7200,
    playCount: 3,
  };

  const result = stripTransientInstallationState(original);

  assert.equal("installationStatus" in result.game, false);
  assert.equal(result.changed, true);
  assert.equal(result.game.totalPlaySeconds, 7200);
  assert.equal(result.game.playCount, 3);
  assert.equal(original.installationStatus, "missing");
});

test("stored available status is also removed so startup state never drives the UI", () => {
  const result = stripTransientInstallationState({
    id: "moved-game",
    executablePath: "E:\\old-location\\start.exe",
    installationStatus: "available",
  });

  assert.equal("installationStatus" in result.game, false);
  assert.equal(result.changed, true);
});

test("ordinary records remain unchanged when they have no transient installation state", () => {
  const original = { id: "collection-only", title: "收藏", executablePath: "" };
  const result = stripTransientInstallationState(original);

  assert.deepEqual(result.game, original);
  assert.equal(result.changed, false);
});

test("launch-time inspection distinguishes deleted, disconnected, and available targets", () => {
  const existing = new Set(["D:\\", "E:\\", "E:\\games\\ready.exe", "E:\\games"]);
  const existsSync = (targetPath) => existing.has(targetPath);

  assert.deepEqual(
    inspectLaunchTarget({ executablePath: "D:\\deleted\\game.exe" }, { existsSync }),
    { available: false, reason: "missing-executable" }
  );
  assert.deepEqual(
    inspectLaunchTarget({ executablePath: "Z:\\disconnected\\game.exe" }, { existsSync }),
    { available: false, reason: "location-unavailable" }
  );
  assert.deepEqual(
    inspectLaunchTarget({ executablePath: "E:\\games\\ready.exe" }, { existsSync }),
    { available: true, executablePath: "E:\\games\\ready.exe" }
  );
});

test("library status distinguishes a deleted launch file from an unavailable location", () => {
  const existing = new Set(["D:\\", "E:\\"]);
  const fsImpl = { existsSync: targetPath => existing.has(targetPath) };

  assert.equal(deriveInstallationStatus({ executablePath: "D:\\games\\gone.exe" }, { fsImpl }), "missing-executable");
  assert.equal(deriveInstallationStatus({ executablePath: "Z:\\games\\offline.exe" }, { fsImpl }), "location-unavailable");
  assert.equal(deriveInstallationStatus({ executablePath: "" }, { fsImpl }), undefined);
});

test("ISO records derive availability from the ISO source, not an unmounted internal path", () => {
  const existing = new Set(["D:\\", "D:\\images\\game.iso"]);
  const status = deriveInstallationStatus({
    isoPath: "D:\\images\\game.iso",
    executablePath: "Q:\\game\\start.exe",
    isoInternalPath: "game/start.exe"
  }, { fsImpl: { existsSync: targetPath => existing.has(targetPath) } });

  assert.equal(status, "available");
});

test("shortcut status follows the shortcut's current target", () => {
  const existing = new Set(["D:\\", "D:\\games\\start.lnk"]);
  const status = deriveInstallationStatus({
    executablePath: "D:\\games\\start.lnk",
    launchTargetPath: "D:\\old\\start.exe"
  }, {
    fsImpl: { existsSync: targetPath => existing.has(targetPath) },
    readShortcutLink: () => ({ target: "D:\\games\\moved-away.exe" })
  });

  assert.equal(status, "missing-executable");
});

test("runtime-derived statuses are removed from every persisted library entry", () => {
  const games = [
    { id: "missing", installationStatus: "missing-executable", title: "保留记录" },
    { id: "available", installationStatus: "available", title: "正常游戏" }
  ];

  const result = stripTransientInstallationStates(games);

  assert.equal(result.changed, true);
  assert.deepEqual(result.games, [
    { id: "missing", title: "保留记录" },
    { id: "available", title: "正常游戏" }
  ]);
  assert.equal(games[0].installationStatus, "missing-executable");
});

test("library load derives status after removing stale stored status", () => {
  const source = require("node:fs").readFileSync(require("node:path").join(__dirname, "..", "main.cjs"), "utf8");
  assert.match(source, /const stored = stripTransientInstallationState\(game\)/);
  // normalizeLibraryForRuntime now also reports reconstructed sessions, so the
  // derive step lives in a local `resolved` before the return.
  assert.match(source, /const resolved = normalized\.map\(game => \{[\s\S]*deriveInstallationStatus\(game/);
  assert.match(source, /stripTransientInstallationStates\(incoming\.games\)/);
});
