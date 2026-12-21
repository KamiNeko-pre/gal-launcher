const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const {
  dedupeLaunchCandidates,
  classifyLaunchCandidate,
  scanLaunchCandidates,
  scanLaunchCandidatesAsync
} = require("./bulk-import.cjs");

function directory(name) {
  return { name, isDirectory: () => true, isFile: () => false, isSymbolicLink: () => false };
}

function file(name) {
  return { name, isDirectory: () => false, isFile: () => true, isSymbolicLink: () => false };
}

function link(name) {
  return { name, isDirectory: () => false, isFile: () => false, isSymbolicLink: () => true };
}

test("candidate list deduplicates Windows paths case-insensitively", () => {
  const result = dedupeLaunchCandidates([
    { executablePath: "D:\\A\\game.exe" },
    { executablePath: "d:\\a\\GAME.exe" }
  ]);
  assert.equal(result.length, 1);
});

test("classifies generic setup tools for review without relying on game titles", () => {
  assert.equal(classifyLaunchCandidate("D:\\Game\\config.exe").needsReview, true);
  assert.equal(classifyLaunchCandidate("D:\\Game\\UnityCrashHandler64.exe").needsReview, true);
  assert.equal(classifyLaunchCandidate("D:\\Game\\OpenSaveFolder.exe").needsReview, true);
  assert.equal(classifyLaunchCandidate("D:\\Game\\Uninstaller.exe").needsReview, true);
  assert.equal(classifyLaunchCandidate("D:\\Game\\delfile.exe").needsReview, true);
  assert.equal(classifyLaunchCandidate("D:\\Game\\start.exe").recommended, true);
});

test("scans game folders recursively and recommends the unique case-insensitive chs executable", () => {
  const root = path.resolve("D:\\games");
  const gameA = path.join(root, "游戏 A");
  const gameB = path.join(root, "游戏 B");
  const nested = path.join(gameA, "data");
  const directories = new Map([
    [root, [directory("游戏 A"), directory("游戏 B"), file("should-not-import.exe"), link("跳转目录")]],
    [gameA, [file("game.exe"), file("GAME_CHS.exe"), file("config.exe"), directory("data")]],
    [nested, [file("nested-helper.exe")]],
    [gameB, [file("start.exe")]]
  ]);
  const fsImpl = {
    existsSync: value => value === root,
    statSync: () => ({ isDirectory: () => true }),
    readdirSync: value => directories.get(value) || []
  };

  const result = scanLaunchCandidates(root, { fsImpl });

  assert.equal(result.skippedLinks, 1);
  assert.equal(result.candidates.length, 6);
  const chsCandidate = result.candidates.find(item => item.executablePath === path.join(gameA, "GAME_CHS.exe"));
  const nestedCandidate = result.candidates.find(item => item.executablePath === path.join(nested, "nested-helper.exe"));
  const laterGame = result.candidates.find(item => item.executablePath === path.join(gameB, "start.exe"));
  const rootFile = result.candidates.find(item => item.executablePath === path.join(root, "should-not-import.exe"));
  assert.equal(chsCandidate.recommended, true);
  assert.equal(chsCandidate.needsReview, false);
  assert.match(chsCandidate.selectionReason, /优先项/);
  assert.equal(chsCandidate.installPath, gameA);
  assert.equal(nestedCandidate.needsReview, true);
  assert.match(nestedCandidate.selectionReason, /需要确认|未检测到/);
  assert.equal(laterGame.recommended, true);
  assert.equal(rootFile.needsReview, true);
});

test("returns every launch choice for a folder when multiple executables have no chs match", () => {
  const root = path.resolve("D:\\games");
  const game = path.join(root, "作品");
  const directories = new Map([
    [root, [directory("作品")]],
    [game, [file("game.exe"), file("start.exe"), file("readme.exe")]]
  ]);
  const fsImpl = {
    existsSync: value => value === root,
    statSync: () => ({ isDirectory: () => true }),
    readdirSync: value => directories.get(value) || []
  };

  const result = scanLaunchCandidates(root, { fsImpl });

  assert.equal(result.candidates.length, 3);
  assert.deepEqual(result.candidates.map(item => item.executablePath), [path.join(game, "game.exe"), path.join(game, "readme.exe"), path.join(game, "start.exe")]);
  assert.ok(result.candidates.every(item => item.needsReview === true));
  assert.ok(result.candidates.every(item => item.recommended === false));
  assert.ok(result.candidates.every(item => /需要确认/.test(item.selectionReason)));
  assert.ok(result.candidates.every(item => item.installPath === game));
});

test("surfaces backup launchers for review while preferring the unique root chs executable", () => {
  const root = path.resolve("D:\\games");
  const game = path.join(root, "作品");
  const backup = path.join(game, "汉化补丁备份");
  const directories = new Map([
    [root, [directory("作品")]],
    [game, [file("game.exe"), file("GAME_CHS.exe"), directory("汉化补丁备份")]],
    [backup, [file("OLD_CHS.exe")]]
  ]);
  const fsImpl = {
    existsSync: value => value === root,
    statSync: () => ({ isDirectory: () => true }),
    readdirSync: value => directories.get(value) || []
  };

  const result = scanLaunchCandidates(root, { fsImpl });

  const recommended = result.candidates.find(candidate => candidate.recommended);
  const nestedCopy = result.candidates.find(candidate => candidate.executablePath === path.join(backup, "OLD_CHS.exe"));
  assert.equal(recommended.executablePath, path.join(game, "GAME_CHS.exe"));
  assert.equal(recommended.workingDirectory, game);
  assert.equal(recommended.needsReview, false);
  assert.equal(nestedCopy.needsReview, true);
});

test("the file budget applies across the whole root and reports later sibling folders", () => {
  const root = path.resolve("D:\\games");
  const busy = path.join(root, "大型作品");
  const later = path.join(root, "后续作品");
  const directories = new Map([
    [root, [directory("大型作品"), directory("后续作品")]],
    [busy, [file("one.exe"), file("two.exe"), file("busy.exe")]],
    [later, [file("start.exe")]]
  ]);
  const fsImpl = {
    existsSync: value => value === root,
    statSync: () => ({ isDirectory: () => true }),
    readdirSync: value => directories.get(value) || []
  };

  const result = scanLaunchCandidates(root, { fsImpl, maxFiles: 2 });

  assert.equal(result.gameFolderCount, 1);
  assert.equal(result.limitReached, true);
  assert.equal(result.scannedFiles, 2);
  assert.equal(result.candidates.length, 2);
  assert.ok(result.candidates.filter(item => item.installPath === busy).every(item => item.needsReview));
  assert.equal(result.items.find(item => item.path === later).status, "incomplete");
  assert.equal(result.items.find(item => item.path === later).issues[0].code, "file-limit");
});

test("a nested launcher uses its own directory as the working directory", () => {
  const root = path.resolve("D:\\games");
  const game = path.join(root, "作品");
  const runtime = path.join(game, "runtime");
  const directories = new Map([
    [root, [directory("作品")]],
    [game, [directory("runtime")]],
    [runtime, [file("game.exe"), file("UnityCrashHandler64.exe")]]
  ]);
  const fsImpl = {
    existsSync: value => value === root,
    statSync: () => ({ isDirectory: () => true }),
    readdirSync: value => directories.get(value) || []
  };

  const result = scanLaunchCandidates(root, { fsImpl });

  const candidate = result.candidates.find(item => item.executablePath === path.join(runtime, "game.exe"));
  assert.ok(candidate);
  assert.equal(candidate.workingDirectory, runtime);
  assert.equal(candidate.needsReview, false);
  assert.ok(result.candidates.some(item => item.executablePath === path.join(runtime, "UnityCrashHandler64.exe") && item.needsReview));
});

test("continues scanning nested folders when the game folder also contains a setup executable", async () => {
  const root = path.resolve("D:\\games");
  const game = path.join(root, "外层游戏包");
  const nested = path.join(game, "Game", "Windows");
  const directories = new Map([
    [root, [directory("外层游戏包")]],
    [game, [file("setup.exe"), directory("Game")]],
    [path.join(game, "Game"), [directory("Windows")]],
    [nested, [file("start.exe")]]
  ]);
  const fsImpl = {
    existsSync: value => value === root,
    statSync: () => ({ isDirectory: () => true }),
    readdirSync: value => directories.get(value) || [],
    readdir: async value => directories.get(value) || []
  };

  for (const scan of [scanLaunchCandidates, scanLaunchCandidatesAsync]) {
    const result = await scan(root, { fsImpl });
    const nestedCandidate = result.candidates.find(candidate => candidate.executablePath === path.join(nested, "start.exe"));
    const wrapperCandidate = result.candidates.find(candidate => candidate.executablePath === path.join(game, "setup.exe"));
    assert.ok(nestedCandidate);
    assert.ok(wrapperCandidate);
    assert.equal(nestedCandidate.workingDirectory, nested);
    assert.equal(nestedCandidate.recommended, true);
    assert.equal(nestedCandidate.needsReview, false);
    assert.equal(wrapperCandidate.recommended, false);
    assert.equal(wrapperCandidate.needsReview, true);
  }
});

test("reports ISO images as media inputs instead of executable launch choices", async () => {
  const root = path.resolve("D:\\games");
  const game = path.join(root, "需要镜像");
  const directories = new Map([
    [root, [directory("需要镜像"), file("root-disc.iso")]],
    [game, [file("game-disc.iso")]]
  ]);
  const fsImpl = {
    existsSync: value => value === root,
    statSync: () => ({ isDirectory: () => true }),
    readdirSync: value => directories.get(value) || [],
    readdir: async value => directories.get(value) || []
  };

  for (const scan of [scanLaunchCandidates, scanLaunchCandidatesAsync]) {
    const result = await scan(root, { fsImpl });
    assert.deepEqual(result.items.map(item => item.isoPaths), [[path.join(root, "root-disc.iso")], [path.join(game, "game-disc.iso")]]);
    assert.ok(result.items.every(item => item.status === "iso"));
    assert.equal(result.candidates.length, 0);
  }
});

test("resource files do not consume the root-wide EXE quota and overflow folders remain incomplete", async () => {
  const root = path.resolve("D:\\games");
  const directories = new Map([
    [root, [directory("resources"), directory("overflow"), directory("later")]],
    [path.join(root, "resources"), [...Array.from({ length: 7000 }, (_, i) => file(`${i}.dat`)), file("game_ChS.exe"), file("game.exe")]],
    [path.join(root, "overflow"), [file("a.exe"), file("b.exe"), file("c.exe")]],
    [path.join(root, "later"), [file("game.exe")]]
  ]);
  const fsImpl = { existsSync: () => true, statSync: () => ({ isDirectory: () => true }),
    readdirSync: value => directories.get(value) || [], readdir: async value => directories.get(value) || [] };
  for (const scan of [scanLaunchCandidates, scanLaunchCandidatesAsync]) {
    const result = await scan(root, { fsImpl, maxFiles: 2 });
    assert.equal(result.gameFolderCount, 2);
    assert.equal(result.scannedFiles, 2);
    assert.equal(result.candidates.find(c => c.title === "resources").needsReview, false);
    assert.match(result.candidates.find(c => c.title === "resources").executablePath, /game_ChS.exe$/);
    assert.equal(result.items.find(item => item.path === path.join(root, "overflow")).status, "incomplete");
    assert.equal(result.items.find(item => item.path === path.join(root, "later")).status, "incomplete");
    assert.ok(result.items.filter(item => ["overflow", "later"].includes(path.basename(item.path)))
      .every(item => item.issues.some(issue => issue.code === "file-limit")));
  }
});

test("skips a folder with only setup executables into manual review", () => {
  const root = path.resolve("D:\\games");
  const game = path.join(root, "待确认");
  const directories = new Map([
    [root, [directory("待确认")]],
    [game, [file("setup.exe")]]
  ]);
  const fsImpl = {
    existsSync: value => value === root,
    statSync: () => ({ isDirectory: () => true }),
    readdirSync: value => directories.get(value) || []
  };

  const result = scanLaunchCandidates(root, { fsImpl });

  assert.equal(result.candidates.length, 1);
  assert.equal(result.candidates[0].needsReview, true);
  assert.equal(result.candidates[0].recommended, false);
});

test("async scan reports progress, skips unreadable game folders, and never executes candidates", async () => {
  const root = path.resolve("D:\\games");
  const game = path.join(root, "作品");
  const blocked = path.join(root, "无权限");
  const directories = new Map([
    [root, [directory("作品"), directory("无权限"), directory("空目录")]],
    [game, [file("start.exe")]]
  ]);
  const progress = [];
  const fsImpl = {
    existsSync: value => value === root,
    statSync: () => ({ isDirectory: () => true }),
    readdir: async value => {
      if (value === blocked) throw new Error("access denied");
      return directories.get(value) || [];
    }
  };

  const result = await scanLaunchCandidatesAsync(root, { fsImpl, onProgress: value => progress.push(value) });

  assert.equal(result.candidates.length, 1);
  assert.equal(result.skippedDirectories, 1);
  assert.equal(result.scannedFiles, 1);
  assert.deepEqual(result.items.map(item => [item.relativePath, item.status]), [
    [".", "no-launch-file"],
    ["作品", "ready"],
    ["无权限", "incomplete"],
    ["空目录", "no-launch-file"]
  ]);
  assert.equal(result.items.filter(item => item.isInput).length, 1);
  assert.equal(result.items.find(item => item.relativePath === ".").isInput, true);
  assert.match(result.items.find(item => item.relativePath === "无权限").issues[0].reason, /access denied/);
  assert.ok(progress.some(value => value.scannedFiles === 1 && value.candidateCount === 1));
});

test("scan progress counts launch files, not distinct game folders", async () => {
  const root = path.resolve("D:\\games");
  const game = path.join(root, "双启动项");
  const directories = new Map([
    [root, [directory("双启动项")]],
    [game, [file("game.exe"), file("start.exe")]]
  ]);
  const progress = [];
  const fsImpl = {
    existsSync: value => value === root,
    statSync: () => ({ isDirectory: () => true }),
    readdir: async value => directories.get(value) || []
  };

  const result = await scanLaunchCandidatesAsync(root, { fsImpl, onProgress: value => progress.push(value) });
  const completed = progress.at(-1);

  assert.equal(result.gameFolderCount, 1);
  assert.equal(result.scannedFiles, 2);
  assert.equal(completed.scannedFiles, 2);
  assert.equal(completed.candidateCount, 2);
});

test("an incomplete scan can be continued with higher depth and file limits", async () => {
  const root = path.resolve("D:\\games");
  const game = path.join(root, "套两层");
  const nested = path.join(game, "one", "two");
  const directories = new Map([
    [root, [directory("套两层")]],
    [game, [directory("one")]],
    [path.join(game, "one"), [directory("two")]],
    [nested, [file("start.exe")]]
  ]);
  const fsImpl = {
    existsSync: value => value === root,
    statSync: () => ({ isDirectory: () => true }),
    readdir: async value => directories.get(value) || []
  };

  const partial = await scanLaunchCandidatesAsync(root, { fsImpl, maxDepth: 0, maxFiles: 1 });
  const continued = await scanLaunchCandidatesAsync(root, { fsImpl, maxDepth: 4, maxFiles: 8 });

  assert.equal(partial.items.find(item => item.path === game).status, "incomplete");
  assert.equal(partial.items.find(item => item.path === game).scanRootPath, root);
  assert.equal(partial.items.find(item => item.path === game).scanOptions.maxDepth, 0);
  assert.equal(continued.candidates.length, 1);
  assert.equal(continued.candidates[0].executablePath, path.join(nested, "start.exe"));
});

test("time-budget exhaustion reports each unscanned folder as incomplete", async () => {
  const root = path.resolve("D:\\games");
  const directories = new Map([[root, [directory("one"), directory("two")]]]);
  const fsImpl = {
    existsSync: value => value === root,
    statSync: () => ({ isDirectory: () => true }),
    readdir: async value => directories.get(value) || []
  };
  const result = await scanLaunchCandidatesAsync(root, { fsImpl, maxDurationMs: 0 });

  assert.equal(result.timeLimitReached, true);
  assert.equal(result.limitReached, true);
  assert.equal(result.items.length, 1);
  assert.equal(result.items[0].isInput, true);
  assert.equal(result.items[0].status, "incomplete");
  assert.equal(result.items[0].issues[0].code, "time-limit");
});

test("one file budget spans root launchers and all first-level game folders", async () => {
  const root = path.resolve("D:\\games");
  const first = path.join(root, "第一部");
  const second = path.join(root, "第二部");
  const directories = new Map([
    [root, [file("root-one.exe"), file("root-two.exe"), directory("第一部"), directory("第二部")]],
    [first, [file("first-one.exe"), file("first-two.exe")]],
    [second, [file("second.exe")]]
  ]);
  const fsImpl = {
    existsSync: value => value === root,
    statSync: () => ({ isDirectory: () => true }),
    readdir: async value => directories.get(value) || []
  };

  const result = await scanLaunchCandidatesAsync(root, { fsImpl, maxFiles: 3 });

  assert.equal(result.scannedFiles, 3);
  assert.equal(result.candidates.length, 3);
  assert.equal(result.limitReached, true);
  assert.equal(result.items.find(item => item.path === first).status, "incomplete");
  assert.equal(result.items.find(item => item.path === second).status, "incomplete");
  assert.ok(result.items.find(item => item.path === second).issues.some(issue => issue.code === "file-limit"));
});

test("a root directory read that exceeds the time budget returns an incomplete input item", async () => {
  const root = path.resolve("D:\\slow-share");
  const fsImpl = {
    existsSync: value => value === root,
    statSync: () => ({ isDirectory: () => true }),
    readdir: () => new Promise(() => {})
  };

  const startedAt = Date.now();
  const result = await scanLaunchCandidatesAsync(root, { fsImpl, maxDurationMs: 20 });

  assert.ok(Date.now() - startedAt < 500);
  assert.equal(result.timeLimitReached, true);
  assert.equal(result.items.length, 1);
  assert.equal(result.items[0].isInput, true);
  assert.equal(result.items[0].status, "incomplete");
  assert.equal(result.items[0].issues[0].code, "time-limit");
});

test("root validation is included in the time budget before any directory reads", async () => {
  const root = path.resolve("D:\\slow-share");
  let directoryReads = 0;
  const fsImpl = {
    existsSync: value => value === root,
    statSync: () => ({ isDirectory: () => true }),
    promises: {
      stat: () => new Promise(() => {}),
      readdir: async () => { directoryReads++; return []; }
    }
  };

  const result = await scanLaunchCandidatesAsync(root, { fsImpl, maxDurationMs: 20 });

  assert.equal(directoryReads, 0);
  assert.equal(result.timeLimitReached, true);
  assert.equal(result.items.length, 1);
  assert.equal(result.items[0].status, "incomplete");
  assert.equal(result.items[0].issues[0].code, "time-limit");
});

test("async scan can be cancelled without returning partial candidates as complete", async () => {
  const root = path.resolve("D:\\games");
  const controller = new AbortController();
  const fsImpl = {
    existsSync: () => true,
    statSync: () => ({ isDirectory: () => true }),
    readdir: async () => {
      controller.abort();
      return [directory("作品")];
    }
  };

  await assert.rejects(
    scanLaunchCandidatesAsync(root, { fsImpl, signal: controller.signal }),
    error => error.code === "cancelled"
  );
});

test("sync and async scans report an empty selected root as an input item", async (t) => {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), "gal-empty-import-"));
  t.after(() => fs.rmSync(root, { recursive: true, force: true }));

  const sync = scanLaunchCandidates(root);
  const asyncResult = await scanLaunchCandidatesAsync(root);

  assert.deepEqual(sync.items.map(item => [item.relativePath, item.status, item.isInput]), [[".", "no-launch-file", true]]);
  assert.deepEqual(asyncResult.items.map(item => [item.relativePath, item.status, item.isInput]), [[".", "no-launch-file", true]]);
});

test("async scan works with the callback-based Node file system used by the main process", async () => {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), "gal-launcher-bulk-"));
  const game = path.join(root, "游戏 A");
  fs.mkdirSync(game);
  fs.writeFileSync(path.join(game, "game.exe"), "");

  try {
    const result = await scanLaunchCandidatesAsync(root);
    assert.equal(result.gameFolderCount, 1);
    assert.equal(result.candidates.length, 1);
    assert.equal(result.candidates[0].executablePath, path.join(game, "game.exe"));
  } finally {
    fs.rmSync(root, { recursive: true, force: true });
  }
});
