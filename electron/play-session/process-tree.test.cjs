const assert = require("node:assert/strict");
const { test } = require("node:test");

const {
  captureProcessBaseline,
  findRunningSessionPids,
  isUsableProcessRoot,
  monitorRootForGame,
  normalizeBaseline,
  observeLaunchProcesses,
  parseProcessIds,
  parseTasklistPids,
  parseWmicChildPids,
  isPidAlive,
  getChildPids
} = require("./process-tree.cjs");

test("process roots reject unsafe filesystem roots", () => {
  assert.equal(isUsableProcessRoot("C:\\"), false);
  assert.equal(isUsableProcessRoot("C:\\games"), true);
});

test("monitor root prefers install path and falls back to working directory", () => {
  assert.equal(monitorRootForGame({ installPath: "D:\\install", workingDirectory: "D:\\wd" }), "D:\\install");
  assert.equal(monitorRootForGame({ workingDirectory: "D:\\wd" }), "D:\\wd");
});

test("empty process scan output does not create PID zero", () => {
  assert.deepEqual(parseProcessIds(""), []);
  assert.deepEqual(parseProcessIds("\r\n"), []);
  assert.deepEqual(parseProcessIds("0\r\n202\r\n"), [202]);
});

test("tasklist pids are read from a delimited column, not substring matched", () => {
  // Localized tasklist output. A "101" embedded elsewhere must not count.
  assert.equal(parseTasklistPids('"gal.exe","101","Console","1","10,000 K"', 101), 101);
  assert.equal(parseTasklistPids('"gal.exe","1010","Console","1","10,000 K"', 101), null);
  assert.equal(parseTasklistPids('"gal.exe","101","Console","1","10,100 K"', 1101), null);
  assert.equal(parseTasklistPids("", 101), null);
  assert.equal(parseTasklistPids("信息: 没有运行的任务匹配指定标准。", 101), null);
});

// Verbatim /FO CSV rows captured on this machine. A parser that only handled the
// space-padded table format reported every live process as dead, which silently
// ended play sessions.
test("the real CSV output observed on Windows is parsed", () => {
  const node = '"node.exe","34412","Console","1","45,428 K"\r\n';
  assert.equal(parseTasklistPids(node, 34412), 34412);
  assert.equal(parseTasklistPids(node, 3441), null);
  assert.equal(parseTasklistPids(node, 34413), null);
  // A memory column reading "101 K" must not be mistaken for pid 101.
  assert.equal(parseTasklistPids('"gal.exe","1010","Console","1","101 K"\r\n', 101), null);
  // "no matching tasks" rows are not CSV and must never match.
  assert.equal(parseTasklistPids("信息: 没有运行的任务匹配指定标准。\r\n", 101), null);
  assert.equal(parseTasklistPids("Ó³ÏñÃû³Æ\",\"PID\",\"»á»°Ãû      \r\n", 101), null);
});

test("an image name containing spaces does not shift the pid column in CSV", () => {
  const row = '"My Game Launcher","24680","Console","1","12,345 K"\r\n';
  assert.equal(parseTasklistPids(row, 24680), 24680);
  assert.equal(parseTasklistPids(row, 2468), null);
});

test("isPidAlive reports alive for this process and unknown when tasklist fails", async () => {
  assert.deepEqual(await isPidAlive(process.pid), { state: "alive", pid: process.pid });
  const unknown = await isPidAlive(999999999, { execFileImpl: (file, args, options, callback) => callback(new Error("spawn failed")) });
  assert.equal(unknown.state, "unknown");
  assert.equal(unknown.pid, 999999999);
});

test("isPidAlive returns dead for a pid that is certainly not running", async () => {
  // 0 and negatives are rejected outright; a huge pid has no numeric column.
  assert.equal((await isPidAlive(0)).state, "dead");
  assert.equal((await isPidAlive(-1)).state, "dead");
});

test("parses WMIC child output for legacy callers", () => {
  assert.deepEqual(parseWmicChildPids("Node,ProcessId\r\nHOST,202\r\n"), [202]);
});

test("child discovery uses CIM directly and never shells out to the removed wmic tool", async () => {
  const calls = [];
  const pids = await getChildPids(101, (command, args, _options, callback) => {
    calls.push(command);
    callback(null, "303\r\n");
  });
  assert.deepEqual(pids, [303]);
  assert.deepEqual(calls, ["powershell.exe"]);
});

// Plan T03 scenario 1: a pid known dead plus an unreadable directory query must
// never be reported as a confirmed launch.
test("a dead pid plus an unreadable process table is unknown, never a success", async () => {
  const runningPids = await findRunningSessionPids({
    trackedPids: [101],
    monitorRoot: "C:\\Games\\LibraryShepherd",
    isPidAliveImpl: async () => ({ state: "dead", pid: 101 }),
    runningProcessIdsUnderImpl: async () => null
  });
  assert.equal(runningPids, null);
});

test("baseline capture keeps unknown distinct from a known empty list", async () => {
  const unknown = await captureProcessBaseline("C:\\Games\\LibraryShepherd", async () => null);
  assert.equal(unknown.state, "unknown");
  assert.notDeepEqual(unknown.pids, []);

  const knownEmpty = await captureProcessBaseline("C:\\Games\\LibraryShepherd", async () => []);
  assert.equal(knownEmpty.state, "known");
  assert.deepEqual(knownEmpty.pids, []);
});

test("baseline capture retries a transient scan failure", async () => {
  const scans = [null, [202]];
  const baseline = await captureProcessBaseline("C:\\Games\\LibraryShepherd", async () => scans.shift());
  assert.equal(baseline.state, "known");
  assert.deepEqual(baseline.pids, [202]);
});

// Plan T03 scenario 2: with an unknown baseline a pre-existing directory process
// cannot be attributed to this launch.
test("an unknown baseline never claims a pre-existing directory process", async () => {
  const unknownBaseline = await captureProcessBaseline("C:\\Games", async () => null);
  const runningPids = await findRunningSessionPids({
    trackedPids: [],
    monitorRoot: "C:\\Games",
    baselinePids: unknownBaseline,
    isPidAliveImpl: async () => ({ state: "dead", pid: 0 }),
    runningProcessIdsUnderImpl: async () => [202]
  });
  assert.equal(runningPids, null);
});

test("a known baseline still excludes pre-launch directory processes", async () => {
  const runningPids = await findRunningSessionPids({
    trackedPids: [],
    monitorRoot: "C:\\Games",
    baselinePids: { state: "known", pids: [202] },
    isPidAliveImpl: async () => ({ state: "dead", pid: 0 }),
    runningProcessIdsUnderImpl: async () => [202, 303]
  });
  assert.deepEqual(runningPids, [303]);
});

test("normalizeBaseline returns null for anything that is not a known list", () => {
  assert.equal(normalizeBaseline(null), null);
  assert.equal(normalizeBaseline({ state: "unknown" }), null);
  assert.equal(normalizeBaseline([]), null);
  assert.deepEqual([...normalizeBaseline({ state: "known", pids: [1, 2] })], [1, 2]);
});

test("elevated game processes stay tracked by pid when their path is unreadable", async () => {
  // Directory scanning cannot see elevated processes (ExecutablePath is null for
  // a non-elevated reader), so tracking must not depend on it.
  const runningPids = await findRunningSessionPids({
    trackedPids: [9001],
    monitorRoot: "C:\\Games\\LibraryShepherd",
    isPidAliveImpl: async (pid) => ({ state: "alive", pid }),
    runningProcessIdsUnderImpl: async () => []
  });
  assert.deepEqual(runningPids, [9001]);
});

test("a liveness probe failure is reported as unknown, not as exit", async () => {
  const observation = await observeLaunchProcesses({
    trackedPids: [101],
    monitorRoot: "C:\\Games",
    isPidAliveImpl: async () => ({ state: "unknown", pid: 101, reason: "tasklist-failed" }),
    runningProcessIdsUnderImpl: async () => []
  });
  assert.equal(observation.state, "known");
  assert.deepEqual(observation.liveTracked, []);
  assert.equal(observation.observations[0].state, "unknown");
});

// Plan T03 requires the new observation protocol, so a bare boolean is no longer
// accepted: "false" cannot express the unknown state and must not be guessed at.
// Plan T03 scenario 4: pid reuse. A tracked pid observed dead must not be picked
// back up just because the directory scan still lists the same number.
test("a tracked pid observed dead is not reclaimed from the directory scan", async () => {
  const runningPids = await findRunningSessionPids({
    trackedPids: [401],
    monitorRoot: "C:\\Games",
    baselinePids: { state: "known", pids: [] },
    isPidAliveImpl: async (pid) => ({ state: "dead", pid }),
    runningProcessIdsUnderImpl: async () => [401]
  });
  // An empty list means "nothing attributable is running", which callers must
  // treat as a failed confirmation rather than a successful empty session.
  assert.deepEqual(runningPids, []);
});

test("a bare boolean liveness result is not treated as proof of exit", async () => {
  const observation = await observeLaunchProcesses({
    trackedPids: [101],
    monitorRoot: "C:\\Games",
    isPidAliveImpl: async () => false,
    runningProcessIdsUnderImpl: async () => []
  });
  assert.equal(observation.observations[0].state, "unknown");
  assert.deepEqual(observation.liveTracked, []);
});

test("a throwing liveness probe degrades to unknown rather than propagating", async () => {
  const observation = await observeLaunchProcesses({
    trackedPids: [101],
    monitorRoot: "C:\\Games",
    isPidAliveImpl: async () => { throw new Error("cim blew up"); },
    runningProcessIdsUnderImpl: async () => []
  });
  assert.equal(observation.observations[0].state, "unknown");
  assert.match(observation.observations[0].reason, /cim blew up/);
});

test("a bare boolean liveness result cannot confirm a live process", async () => {
  const runningPids = await findRunningSessionPids({
    trackedPids: [101],
    monitorRoot: "C:\\Games",
    isPidAliveImpl: async () => true,
    runningProcessIdsUnderImpl: async () => []
  });
  assert.equal(runningPids, null);
});
