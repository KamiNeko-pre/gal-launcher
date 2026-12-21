import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import ts from "typescript";

test("completed scan roots are published before a later root is cancelled", async () => {
  const { scanLaunchRootsSequentially } = loadRequestHelpers();
  const completed = [];
  await assert.rejects(scanLaunchRootsSequentially(["one", "two", "three"], async root => {
    if (root === "two") throw Object.assign(new Error("cancelled"), { code: "cancelled" });
    return { root };
  }, (root, result) => completed.push([root, result.root])));
  assert.deepEqual(completed, [["one", "one"]]);
});

// One sandbox for every helper this file needs. The original helper loaded only
// the request-state functions; the T14 change made the sorting helper depend on
// display-language, so both are loaded together and both are still exported.
function loadRequestHelpers() {
  const source = readFileSync(new URL("./useLibrary.ts", import.meta.url), "utf8");
  // This helper originally sliced a narrow band of the file to isolate the
  // request-state functions. Sourcing helpers are now spread from the top of the
  // file down to useLibrary(), so load that whole span. A narrower slice
  // silently returns an object without the missing helpers, which surfaces as
  // "not a function" rather than as "the slice is wrong".
  const end = source.indexOf("export function useLibrary()");
  assert.ok(end > 0, "useLibrary() should follow the exported helpers");
  const js = ts.transpileModule(source.slice(0, end), {
    compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 }
  }).outputText;
  const module = { exports: {} };
  new Function("exports", "module", "require", js)(
    module.exports,
    module,
    (id) => (id.includes("display-language") ? loadDisplayLanguage() : {})
  );
  return module.exports;
}

function loadDisplayLanguage() {
  const source = readFileSync(new URL("./library/display-language.ts", import.meta.url), "utf8");
  const js = ts.transpileModule(source, {
    compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 }
  }).outputText;
  const module = { exports: {} };
  new Function("exports", "module", js)(module.exports, module);
  return module.exports;
}

test("ignores a late A response after B becomes current", () => {
  const { isCurrentSearchRequest } = loadRequestHelpers();
  assert.equal(isCurrentSearchRequest(1, 2, "game-a", "game-b"), false);
  assert.equal(isCurrentSearchRequest(2, 2, "game-b", "game-b"), true);
});

test("accepts only the newest request for the same game", () => {
  const { isCurrentSearchRequest } = loadRequestHelpers();
  assert.equal(isCurrentSearchRequest(4, 5, "game-a", "game-a"), false);
  assert.equal(isCurrentSearchRequest(5, 5, "game-a", "game-a"), true);
});

test("keeps a normal successful response eligible", () => {
  const { isCurrentSearchRequest } = loadRequestHelpers();
  assert.equal(isCurrentSearchRequest(3, 3, "game-a", "game-a"), true);
});

test("keeps the newest cover search eligible after browsing another game", () => {
  const { isCurrentCoverSearchRequest } = loadRequestHelpers();
  assert.equal(isCurrentCoverSearchRequest(7, 7), true);
  assert.equal(isCurrentCoverSearchRequest(7, 8), false);
});

test("preserves an ISO as a relinkable game record when first mount fails", () => {
  const { buildIsoGameRecord } = loadRequestHelpers();
  const makeBaseGame = values => ({ id: "iso-record", title: values.title, ...values });
  const imagePath = "D:\\游戏\\镜像.iso";

  const failedMount = buildIsoGameRecord(imagePath, "unknown", [], "", makeBaseGame);
  assert.equal(failedMount.isoPath, imagePath);
  assert.equal(failedMount.isoPurpose, "unknown");
  assert.equal(failedMount.isoInternalPath, "");
  assert.equal(failedMount.executablePath, "");
  assert.equal(failedMount.installPath, imagePath);

  const mounted = buildIsoGameRecord(imagePath, "game", [
    { name: "start.exe", relativePath: "bin\\start.exe", volumeIndex: 2, isDirectory: false }
  ], "2:bin\\start.exe", makeBaseGame, [
    { index: 2, driveLetter: "E", label: "Game", fileSystem: "UDF", rootPath: "E:\\" }
  ]);
  assert.equal(mounted.isoInternalPath, "bin\\start.exe");
  assert.equal(mounted.isoVolumeIndex, 2);
  assert.equal(mounted.isoVolumeLabel, "Game");
  assert.equal(mounted.isoVolumeFileSystem, "UDF");
  assert.equal(mounted.isoPurpose, "game");
});

test("routes first-import mount errors into retained records and exposes relinking in edit", () => {
  const ui = readFileSync(new URL("./main.tsx", import.meta.url), "utf8");
  assert.match(ui, /catch \(error\) \{\s*const retained = lib\.addUnavailableIsoRecord\(imagePath, "unknown"\)/);
  assert.match(ui, /选择其他 ISO 重新关联/);
});

test("scans multiple dropped roots sequentially without cancelling sibling scans", async () => {
  const { scanLaunchRootsSequentially } = loadRequestHelpers();
  const activeRoots = new Set();
  let maximumActive = 0;
  const results = await scanLaunchRootsSequentially(["D:\\one", "D:\\two", "D:\\three"], async (root) => {
    activeRoots.add(root);
    maximumActive = Math.max(maximumActive, activeRoots.size);
    await new Promise(resolve => setImmediate(resolve));
    activeRoots.delete(root);
    return { rootPath: root };
  });

  assert.equal(maximumActive, 1);
  assert.deepEqual(results.map(result => result.rootPath), ["D:\\one", "D:\\two", "D:\\three"]);
});

test("stops sequential root scans when the user cancels the active scan", async () => {
  const { scanLaunchRootsSequentially } = loadRequestHelpers();
  const visited = [];
  const cancellation = Object.assign(new Error("cancelled"), { code: "cancelled" });

  await assert.rejects(
    scanLaunchRootsSequentially(["D:\\one", "D:\\two"], async (root) => {
      visited.push(root);
      throw cancellation;
    }),
    error => error === cancellation
  );
  assert.deepEqual(visited, ["D:\\one"]);
});

test("matches scan result descendants only at path boundaries when replacing a continued scan", () => {
  const { isPathWithinLaunchRoot } = loadRequestHelpers();
  assert.equal(isPathWithinLaunchRoot("D:\\Games\\One\\nested", "d:/games/one"), true);
  assert.equal(isPathWithinLaunchRoot("D:\\Games\\OneMore", "D:\\Games\\One"), false);
  assert.equal(isPathWithinLaunchRoot("D:\\Games\\One", "D:\\Games\\One"), true);
});

test("continuation raises only bounded scan limits", () => {
  const { increasedLaunchScanOptions } = loadRequestHelpers();
  assert.deepEqual(increasedLaunchScanOptions({ maxDepth: 8, maxFiles: 6000, maxGameFolders: 2000, maxDurationMs: 120000 }), {
    maxDepth: 16,
    maxFiles: 12000,
    maxGameFolders: 4000,
    maxDurationMs: 240000
  });
  assert.deepEqual(increasedLaunchScanOptions({ maxDepth: 64, maxFiles: 50000, maxGameFolders: 20000, maxDurationMs: 1800000 }), {
    maxDepth: 64,
    maxFiles: 50000,
    maxGameFolders: 20000,
    maxDurationMs: 1800000
  });
});

test("groups launch candidates by install folder unless the user merges paths", () => {
  const { groupLaunchCandidates } = loadRequestHelpers();
  const candidates = [
    { executablePath: "D:\\Games\\A\\start.exe", installPath: "D:\\Games\\A" },
    { executablePath: "D:\\Games\\B\\game.exe", installPath: "D:\\Games\\B" },
    { executablePath: "D:\\Games\\A\\config.exe", installPath: "D:\\Games\\A" }
  ];
  const defaultGroups = groupLaunchCandidates(candidates);
  const mergedGroups = groupLaunchCandidates(candidates, [["d:/games/a/start.exe", "D:\\Games\\B\\game.exe"]]);

  assert.deepEqual(defaultGroups.map(group => group.candidates.length), [2, 1]);
  assert.equal(mergedGroups.length, 2);
  assert.equal(mergedGroups[0].merged, true);
  assert.deepEqual(mergedGroups[0].candidates.map(candidate => candidate.executablePath), [
    "D:\\Games\\A\\start.exe",
    "D:\\Games\\B\\game.exe"
  ]);
  assert.deepEqual(mergedGroups[1].candidates.map(candidate => candidate.executablePath), ["D:\\Games\\A\\config.exe"]);
});

test("bulk import plans preserve a merged default and all alternate launch paths", () => {
  const { planBulkLaunchImports, groupLaunchCandidates } = loadRequestHelpers();
  const candidates = [
    { executablePath: "D:\\Games\\A\\start.exe", installPath: "D:\\Games\\A", title: "A", recommended: true, needsReview: false },
    { executablePath: "D:\\Games\\B\\game.exe", installPath: "D:\\Games\\B", title: "B", recommended: true, needsReview: false }
  ];
  const mergedGroups = [[candidates[0].executablePath, candidates[1].executablePath]];
  const groupId = groupLaunchCandidates(candidates, mergedGroups)[0].id;
  const merged = planBulkLaunchImports(candidates, [candidates[0].executablePath], [], mergedGroups);
  const split = planBulkLaunchImports(candidates, candidates.map(candidate => candidate.executablePath), [groupId], mergedGroups);

  assert.equal(merged.length, 1);
  assert.equal(merged[0].candidate.executablePath, candidates[0].executablePath);
  assert.deepEqual(merged[0].alternateLaunchPaths, [candidates[1].executablePath]);
  assert.equal(split.length, 2);
  assert.deepEqual(split.map(plan => plan.alternateLaunchPaths), [[], []]);
  assert.deepEqual(split.map(plan => plan.candidate.title), ["start", "game"]);
});

test("treats primary and alternate launch paths as the same existing library entry", () => {
  const { gameHasLaunchPath, indexGamesByLaunchPath, findExistingGameForLaunchPlan } = loadRequestHelpers();
  const games = [{
    id: "existing",
    executablePath: "D:\\Games\\Game\\main.exe",
    alternateLaunchPaths: ["D:/Games/Game/launcher.cmd"]
  }];

  assert.equal(gameHasLaunchPath(games[0], "d:/games/game/LAUNCHER.cmd"), true);
  assert.equal(gameHasLaunchPath(games[0], "D:\\Games\\Other\\launcher.cmd"), false);
  const index = indexGamesByLaunchPath(games);
  assert.equal(index.get("d:\\games\\game\\launcher.cmd")?.id, "existing");
  assert.equal(index.get("d:\\games\\game\\main.exe")?.id, "existing");
  assert.equal(findExistingGameForLaunchPlan(index, {
    candidate: { executablePath: "D:\\Games\\New\\start.exe" },
    alternateLaunchPaths: ["D:\\Games\\Game\\launcher.cmd"]
  })?.id, "existing");
});

test("bulk import accumulates every plan for one existing game and honors the selected default", () => {
  const { mergeBulkLaunchPlansIntoExistingGames } = loadRequestHelpers();
  const games = [{
    id: "existing",
    executablePath: "D:\\Games\\Game\\main.exe",
    installPath: "D:\\Games\\Game",
    workingDirectory: "D:\\Games\\Game",
    alternateLaunchPaths: ["D:/Games/Game/launcher.cmd"]
  }];
  const plans = [
    { candidate: { executablePath: "D:\\Games\\Game\\new-default.exe", installPath: "D:\\Games\\Game", workingDirectory: "D:\\Games\\Game" }, alternateLaunchPaths: ["D:\\Games\\Game\\main.exe"] },
    { candidate: { executablePath: "D:\\Games\\Game\\launcher.cmd", installPath: "D:\\Games\\Game", workingDirectory: "D:\\Games\\Game" }, alternateLaunchPaths: ["D:\\Games\\Game\\second.cmd"] }
  ];

  const result = mergeBulkLaunchPlansIntoExistingGames(games, plans, []);

  assert.equal(result.existingCount, 1);
  assert.equal(result.games[0].executablePath, "D:\\Games\\Game\\launcher.cmd");
  assert.deepEqual(new Set(result.games[0].alternateLaunchPaths.map(path => path.toLowerCase())), new Set([
    "d:\\games\\game\\main.exe",
    "d:\\games\\game\\new-default.exe",
    "d:\\games\\game\\second.cmd"
  ]));
});

test("surfaces a missing source only when the user actually launches", () => {
  const useLibrary = readFileSync(new URL("./useLibrary.ts", import.meta.url), "utf8");
  const sideSheet = readFileSync(new URL("./components/SideSheet.tsx", import.meta.url), "utf8");
  const types = readFileSync(new URL("./types.ts", import.meta.url), "utf8");
  const preload = readFileSync(new URL("../electron/preload.cjs", import.meta.url), "utf8");
  const main = readFileSync(new URL("../electron/main.cjs", import.meta.url), "utf8");
  const launchTarget = readFileSync(new URL("../electron/library/launch-target.cjs", import.meta.url), "utf8");

  // Nothing may poll or badge the library in the background...
  assert.doesNotMatch(useLibrary, /refreshSelectedInstallationStatus/);
  assert.doesNotMatch(useLibrary, /getInstallationStatus/);
  assert.doesNotMatch(sideSheet, /installationStatus/);
  assert.doesNotMatch(types, /installationStatus/);
  assert.doesNotMatch(preload, /getInstallationStatus/);
  assert.doesNotMatch(main, /library:getInstallationStatus/);

  // ...but the launch attempt must still report it so the relink dialog opens.
  assert.match(useLibrary, /setMissingLaunchReason\(result\.reason\)/);
  assert.match(main, /if \(!target\.available\) \{/);
  assert.match(main, /return \{ launched: false, reason: target\.reason \}/);
  assert.match(launchTarget, /reason: "missing-executable"/);
  assert.match(launchTarget, /"missing-executable" : "location-unavailable"/);
});

test("keeps the launch-time relink affordances for a missing source", () => {
  const main = readFileSync(new URL("./main.tsx", import.meta.url), "utf8");

  assert.match(main, /relinkMissingGame/);
  assert.match(main, /dismissMissingLaunch/);
  assert.match(main, /找不到启动文件/);
  assert.match(main, /游戏位置暂不可用/);
});

test("keeps a single-root scan result unchanged", async () => {
  const { scanLaunchRootsSequentially } = loadRequestHelpers();
  const result = { rootPath: "D:\\one", candidates: [{ executablePath: "D:\\one\\game.exe" }] };
  let calls = 0;

  assert.deepEqual(await scanLaunchRootsSequentially(["D:\\one"], async () => {
    calls += 1;
    return result;
  }), [result]);
  assert.equal(calls, 1);
});

test("formats IPC errors without exposing URL credentials or tokens", () => {
  const { formatIpcError } = loadRequestHelpers();
  const message = formatIpcError(
    new Error("Error invoking remote method 'find-cover-candidates': Error: source failed 401 https://alice:secret@example.test/api?token=abc Bearer xyz"),
    "查找横版封面失败"
  );
  assert.equal(message, "source failed 401 https://example.test/api Bearer [已隐藏]");
});

test("derives the bookshelf index without romanizing Japanese titles", () => {
  const { titleInitial } = loadRequestHelpers();
  assert.equal(titleInitial("阿卡迪亚"), "A");
  assert.equal(titleInitial("Aokana"), "A");
  assert.equal(titleInitial("9-nine-"), "0-9");
  assert.equal(titleInitial("さくら"), "#");
});

test("sorts Chinese titles by pinyin and keeps missing values at the end", () => {
  const { compareCollectionGames } = loadRequestHelpers();
  const game = (id, title, releaseDate) => ({ id, title, releaseDate });
  const pinyinOrder = [
    game("a", "阿卡迪亚", "2020-01-01"),
    game("b", "白色相簿", "2021-01-01"),
    game("m", "明日方舟", ""),
    game("z", "樱花", "2019-01-01")
  ];
  assert.deepEqual(pinyinOrder.sort(compareCollectionGames("title", "asc")).map(item => item.id), ["a", "b", "m", "z"]);
  assert.deepEqual([
    game("missing", "A", ""),
    game("valid", "B", "2024-01-01")
  ].sort(compareCollectionGames("releaseDate", "asc")).map(item => item.id), ["valid", "missing"]);
});

// Plan T14 / LANG-01 and LANG-03: the sort key follows the name the list shows,
// so switching the preference reorders the library consistently.
test("title sorting follows the display-language preference", () => {
  const { compareCollectionGames } = loadRequestHelpers();
  const a = { id: "a", title: "Fate/stay night", originalTitle: "雨港の謎", localizedTitles: { zh: '雨港谜案', en: 'Fate/stay night' } };
  const b = { id: "b", title: "Bahamut", originalTitle: "-science", localizedTitles: { zh: 'Bahamut', en: 'Bahamut' } };
  const asc = preference => compareCollectionGames("title", "asc", preference);
  // Under chinese and original, game a displays as 雨港の謎 (no Chinese title, so
  // it falls back) and game b as Bahamut.
  assert.deepEqual([a, b].sort(asc("chinese")).map(g => g.id), ["a", "b"]);
  assert.deepEqual([a, b].sort(asc("original")).map(g => g.id), ["b", "a"]);
  // English preference flips it: a becomes "Fate/stay night", which pinyin
  // collation sorts after "Bahamut". This is the point of the feature -- the
  // order follows the name that is actually displayed.
  assert.deepEqual([a, b].sort(asc("english")).map(g => g.id), ["b", "a"]);
});

test("an alias is enough for a game to be found by search", () => {
  const { searchTitleHaystack } = loadDisplayLanguage();
  const game = { title: "中文名", originalTitle: "原名", titleAliases: [{ title: "Steam Alias" }] };
  const haystack = searchTitleHaystack(game);
  assert.ok(haystack.includes("steam alias"), "an alias-only query must still match");
});

test("propagates a managed enhancement path into the launch settings", () => {
  const { bindEnhancementPath } = loadRequestHelpers();
  const settings = { localeEmulatorPath: "E:\\locale\\LEProc.exe" };

  assert.deepEqual(
    bindEnhancementPath(settings, "magpie", "E:\\magpie\\Magpie.exe"),
    { ...settings, magpiePath: "E:\\magpie\\Magpie.exe" }
  );
  assert.deepEqual(settings, { localeEmulatorPath: "E:\\locale\\LEProc.exe" });
});

test("enabling Magpie stores the selected preset on only that game", () => {
  const { enableMagpieForGame } = loadRequestHelpers();
  const game = { id: "game-a", title: "A", magpieEnabled: false, updatedAt: "old" };
  const next = enableMagpieForGame(game, "quality", "new");
  assert.deepEqual(next, { ...game, magpieEnabled: true, magpiePresetId: "quality", updatedAt: "new" });
  assert.equal(game.magpieEnabled, false);
  assert.equal(game.magpiePresetId, undefined);
});
