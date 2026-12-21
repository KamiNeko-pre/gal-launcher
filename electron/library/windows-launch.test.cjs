const test = require('node:test');
const assert = require('node:assert/strict');
const { buildLaunchPlan, resolveShortcutLaunch, confirmLaunchResult, launchWindowsGame } = require('./windows-launch.cjs');

test('launch plans preserve file paths as data across all supported formats', () => {
  for (const ext of ['exe', 'bat', 'cmd', 'lnk']) {
    const file = `C:\\中文 & %TEMP% ! (games)\\start here.${ext}`;
    const plan = buildLaunchPlan({ executablePath: file, workingDirectory: 'C:\\work dir' });
    assert.equal(plan.filePath, file);
    assert.equal(plan.workingDirectory, 'C:\\work dir');
  }
});

test('shortcut target working directory replaces the old shortcut-folder default but preserves an explicit override', () => {
  const shortcut = {
    executablePath: 'C:\\Games\\Shortcuts\\Play.lnk',
    installPath: 'C:\\Games\\Shortcuts',
    workingDirectory: 'C:\\Games\\Shortcuts',
    launchTargetWorkingDirectory: 'C:\\Games\\Installed\\Runtime'
  };
  assert.equal(buildLaunchPlan(shortcut).workingDirectory, 'C:\\Games\\Installed\\Runtime');
  assert.equal(buildLaunchPlan({ ...shortcut, workingDirectory: 'D:\\UserChosen\\cwd' }).workingDirectory, 'D:\\UserChosen\\cwd');
  assert.equal(buildLaunchPlan({ ...shortcut, localeEmulator: undefined }, { cwd: 'E:\\Locale\\cwd' }).workingDirectory, 'E:\\Locale\\cwd');
});

test('editable startup parameters pass through for each supported launch type', () => {
  for (const ext of ['exe', 'bat', 'cmd', 'lnk']) {
    const argumentsText = '--windowed "中文 目录" --language=ja';
    const plan = buildLaunchPlan({ executablePath: `C:\\Games\\start.${ext}`, launchArguments: argumentsText });
    assert.equal(plan.arguments, argumentsText);
  }
});

test('shortcut resolution preserves embedded target arguments and working directory, then appends edited arguments', () => {
  const shortcut = resolveShortcutLaunch({
    executablePath: 'C:\\Games\\Links\\Play.lnk',
    installPath: 'C:\\Games\\Links',
    workingDirectory: 'C:\\Games\\Links',
    launchArguments: '--profile "中文 用户"',
    runAsAdministrator: true,
  }, {
    target: 'D:\\Installed Game\\game.exe',
    args: '--story "chapter one"',
    cwd: 'D:\\Installed Game\\Data',
  });
  assert.equal(shortcut.launchGame.executablePath, 'D:\\Installed Game\\game.exe');
  assert.equal(shortcut.launchGame.launchArguments, '--story "chapter one" --profile "中文 用户"');
  assert.equal(shortcut.launchGame.workingDirectory, 'D:\\Installed Game\\Data');
  assert.equal(shortcut.launchGame.runAsAdministrator, true);
  assert.equal(shortcut.monitorGame.installPath, 'D:\\Installed Game');
});

test('explicit shortcut working directory overrides the link target directory', () => {
  const shortcut = resolveShortcutLaunch({
    executablePath: 'C:\\Games\\Links\\Play.lnk',
    installPath: 'C:\\Games\\Links',
    workingDirectory: 'E:\\User Chosen',
  }, { target: 'D:\\Installed Game\\game.exe', cwd: 'D:\\Installed Game\\Data' });
  assert.equal(shortcut.launchGame.workingDirectory, 'E:\\User Chosen');
});

test('stored administrator preference applies to every supported launch type and defaults off', () => {
  for (const ext of ['exe', 'bat', 'cmd', 'lnk']) {
    assert.equal(buildLaunchPlan({ executablePath: `C:\\game.${ext}`, runAsAdministrator: true }).runAsAdministrator, true);
    assert.equal(buildLaunchPlan({ executablePath: `C:\\game.${ext}` }).runAsAdministrator, false);
  }
  assert.equal(buildLaunchPlan(
    { executablePath: 'C:\\game.exe', runAsAdministrator: true },
    { toolPath: 'C:\\LE\\LEProc.exe', args: ['C:\\game.exe'], cwd: 'C:\\game' },
  ).runAsAdministrator, true);
});

test('locale launcher receives a single quoted target argument', () => {
  const target = 'C:\\games & stuff\\game.exe';
  const plan = buildLaunchPlan({ executablePath: target }, {
    toolPath: 'C:\\LE\\LEProc.exe', args: [target], cwd: 'C:\\games & stuff',
  });
  assert.equal(plan.filePath, 'C:\\LE\\LEProc.exe');
  assert.equal(plan.arguments, '"C:\\games & stuff\\game.exe"');
});

test('unsupported files are rejected before opening an associated application', () => {
  for (const ext of ['txt', 'ps1', 'url']) {
    assert.throws(() => buildLaunchPlan({ executablePath: `C:\\game.${ext}` }), /EXE.*BAT.*CMD.*LNK/);
  }
});

// Plan T03: a statistics outage must be reported as "cannot confirm", not as a
// failed launch and not as a confirmed one. The error carries launchState so the
// UI can offer a follow-up instead of inviting an immediate re-launch.
test('an unreadable process table is reported as unconfirmed, never as success or failure', async () => {
  const common = { monitorRoot: 'C:\\games', baselinePids: { state: 'known', pids: [] } };
  const unreadable = async () => null;
  const noLiveProcesses = async () => [];

  await assert.rejects(confirmLaunchResult({ processId: 20, exited: false }, common, {
    isPidAliveImpl: async pid => ({ state: 'dead', pid }),
    runningProcessIdsUnderImpl: unreadable,
    getChildPidsImpl: noLiveProcesses,
    windowOwnerPidsImpl: async () => [],
  }), error => error.launchState === 'unconfirmed' && /未能确认运行状态/.test(error.message));

  await assert.rejects(confirmLaunchResult({ processId: 20, exited: true, exitCode: 0 }, common, {
    isPidAliveImpl: async pid => ({ state: 'dead', pid }),
    runningProcessIdsUnderImpl: unreadable,
    getChildPidsImpl: noLiveProcesses,
  }), error => error.launchState === 'unconfirmed');
});

// A live tracked pid is positive evidence and does not need the process table.
test('a live tracked pid confirms the launch without consulting the process table', async () => {
  const found = await confirmLaunchResult({ processId: 20, exited: false }, { monitorRoot: 'C:\\games' }, {
    isPidAliveImpl: async pid => ({ state: 'alive', pid }),
    runningProcessIdsUnderImpl: async () => null,
    getChildPidsImpl: async () => [],
    windowOwnerPidsImpl: async () => [],
  });
  assert.deepEqual(found, [20]);
});

// Plan PROC-07: a child that already exists while the parent is still alive
// must survive the parent exiting. The tree is re-walked inside the bounded
// window, so a child that appears between rounds is still found.
test('a child discovered while the parent is alive is still tracked after the parent exits', async () => {
  // The wrapper itself is dead by the time it is confirmed, so the tree has to be
  // re-walked to find the child that outlived it.
  const alive = new Set([21]);
  let round = 0;
  const tracked = await confirmLaunchResult({ processId: 20, exited: true, exitCode: 0 }, { monitorRoot: 'C:\\games' }, {
    isPidAliveImpl: async pid => ({ state: alive.has(pid) ? 'alive' : 'dead', pid }),
    getChildPidsImpl: async pid => (pid === 20 && round >= 1 ? [21] : []),
    runningProcessIdsUnderImpl: async () => [],
    windowOwnerPidsImpl: async () => [],
    confirmRetryMs: 1,
    sleepImpl: async () => { round += 1; }
  });
  assert.deepEqual(tracked, [21]);
  assert.ok(round >= 1, 'the window must have retried before finding the child');
});

// Plan PROC-06: a wrapper that exits immediately and whose child appears late is
// the exact BAT/LE shape. The bounded window is what makes this succeed.
test('a late child of an already-exited wrapper is found inside the window', async () => {
  let sweeps = 0;
  const tracked = await confirmLaunchResult({ processId: 20, exited: true, exitCode: 0 }, { monitorRoot: 'C:\\games' }, {
    isPidAliveImpl: async pid => ({ state: pid === 21 ? 'alive' : 'dead', pid }),
    getChildPidsImpl: async pid => (pid === 20 && sweeps >= 2 ? [21] : []),
    runningProcessIdsUnderImpl: async () => [],
    windowOwnerPidsImpl: async () => [],
    confirmRetryMs: 1,
    sleepImpl: async () => { sweeps += 1; }
  });
  assert.deepEqual(tracked, [21]);
});

test('the confirmation window really retries instead of sampling once', async () => {
  let sweeps = 0;
  await assert.rejects(confirmLaunchResult({ processId: 20, exited: true, exitCode: 0 }, { monitorRoot: 'C:\\games' }, {
    isPidAliveImpl: async pid => ({ state: 'dead', pid }),
    getChildPidsImpl: async () => [],
    runningProcessIdsUnderImpl: async () => [],
    windowOwnerPidsImpl: async () => [],
    confirmRetryMs: 1,
    sleepImpl: async () => { sweeps += 1; }
  }), /未检测到游戏进程/);
  assert.ok(sweeps >= 3, `expected several retry sweeps, saw ${sweeps}`);
});

test('failed or empty wrappers never become a play session, live descendants do', async () => {
  const common = { monitorRoot: 'C:\\games', baselinePids: [10] };
  const noLiveProcesses = async () => [];
  await assert.rejects(confirmLaunchResult({ processId: 20, exited: true, exitCode: 1 }, common, {
    findRunningSessionPidsImpl: noLiveProcesses, getChildPidsImpl: noLiveProcesses,
  }), /退出码.*1/);
  await assert.rejects(confirmLaunchResult({ processId: 20, exited: true, exitCode: 0 }, common, {
    findRunningSessionPidsImpl: noLiveProcesses, getChildPidsImpl: noLiveProcesses,
  }), /未检测到游戏进程/);
  const found = await confirmLaunchResult({ processId: 20, exited: true, exitCode: 0 }, common, {
    windowOwnerPidsImpl: async () => [],
    getChildPidsImpl: async pid => pid === 20 ? [21] : [],
    findRunningSessionPidsImpl: async ({ trackedPids }) => trackedPids.includes(21) ? [21] : [],
  });
  assert.deepEqual(found, [21]);
  const normal = await confirmLaunchResult({ processId: 30, exited: false }, common, {
    windowOwnerPidsImpl: async () => [],
    getChildPidsImpl: noLiveProcesses,
    findRunningSessionPidsImpl: async () => [30],
  });
  assert.deepEqual(normal, [30]);
});

test('track window owners instead of detached helpers, preserve headless targets', async () => {
  const deps = {
    getChildPidsImpl: async () => [],
    findRunningSessionPidsImpl: async () => [41, 42],
    windowOwnerPidsImpl: async () => [42],
  };
  assert.deepEqual(await confirmLaunchResult({ processId: 41 }, {}, deps), [42]);
  assert.deepEqual(await confirmLaunchResult({ processId: 41 }, {}, { ...deps, windowOwnerPidsImpl: async () => [] }), [41, 42]);
});

test('UAC cancellation and shell errors propagate instead of reporting launch success', async () => {
  for (const code of [1223, 2, 5]) {
    await assert.rejects(launchWindowsGame({ filePath: 'C:\\game.exe' }, {
      execFileImpl: (_exe, _args, _opts, callback) => callback(null, JSON.stringify({ ok: false, nativeCode: code, error: 'failed' })),
    }), error => error.code === code && (code !== 1223 || /取消/.test(error.message)));
  }
});

test('launch helper receives the saved administrator preference without changing a normal launch', async () => {
  const received = [];
  const execFileImpl = (_exe, args, _opts, callback) => {
    const encoded = args[args.indexOf('-RequestBase64') + 1];
    received.push(JSON.parse(Buffer.from(encoded, 'base64').toString('utf8')));
    callback(null, JSON.stringify({ ok: true, processId: 123, exited: false }));
  };
  await launchWindowsGame(buildLaunchPlan({ executablePath: 'C:\\admin.exe', runAsAdministrator: true }), { execFileImpl });
  await launchWindowsGame(buildLaunchPlan({ executablePath: 'C:\\normal.exe' }), { execFileImpl });
  assert.deepEqual(received.map(plan => plan.runAsAdministrator), [true, false]);
});
