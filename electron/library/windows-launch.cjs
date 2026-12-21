const path = require('node:path');
const { execFile } = require('node:child_process');
const { findRunningSessionPids, getChildPids, observeLaunchProcesses, parseProcessIds } = require('../play-session/process-tree.cjs');
const { readProcessTable } = require('../play-session/session-processes.cjs');

const LAUNCH_EXTENSIONS = new Set(['.exe', '.bat', '.cmd', '.lnk']);
// A wrapper can spawn its game and exit within milliseconds, or the game can
// take seconds to appear. Confirmation observes on a bounded deadline.
const DEFAULT_CONFIRM_TIMEOUT_MS = 8000;
const DEFAULT_CONFIRM_RETRY_MS = 400;

// Windows argv quoting for executable arguments, never for cmd source text.
function quoteWindowsArgument(value) {
  return '"' + String(value).replace(/(\\*)"/g, '$1$1\\"').replace(/(\\+)$/g, '$1$1') + '"';
}

function buildLaunchPlan(game, localePlan = null) {
  const filePath = String(game.executablePath || '').trim();
  if (!LAUNCH_EXTENSIONS.has(path.extname(filePath).toLowerCase())) {
    throw new Error('启动文件仅支持 EXE、BAT、CMD 和 LNK；请重新选择游戏启动文件');
  }
  const configuredWorkingDirectory = String(game.workingDirectory || '').trim();
  const installPath = String(game.installPath || '').trim();
  const shortcutWorkingDirectory = String(game.launchTargetWorkingDirectory || '').trim();
  const isDefaultShortcutDirectory = !configuredWorkingDirectory
    || (installPath && path.win32.resolve(configuredWorkingDirectory).toLowerCase() === path.win32.resolve(installPath).toLowerCase());
  const workingDirectory = path.extname(filePath).toLowerCase() === '.lnk'
    && shortcutWorkingDirectory
    && isDefaultShortcutDirectory
    ? shortcutWorkingDirectory
    : configuredWorkingDirectory || path.dirname(filePath);
  const localeArguments = (localePlan?.args || []).map(quoteWindowsArgument).join(' ');
  const configuredArguments = String(game.launchArguments || '').trim();
  return {
    filePath: localePlan?.toolPath || filePath,
    arguments: [localeArguments, configuredArguments].filter(Boolean).join(' '),
    workingDirectory: localePlan?.cwd || workingDirectory,
    runAsAdministrator: Boolean(game.runAsAdministrator),
  };
}

function resolveShortcutLaunch(game, shortcut) {
  const targetPath = String(shortcut?.target || game?.launchTargetPath || '').trim();
  if (!targetPath) throw new Error('快捷方式没有可用目标，请重新选择启动文件');

  const configuredWorkingDirectory = String(game?.workingDirectory || '').trim();
  const installPath = String(game?.installPath || '').trim();
  const usesShortcutFolderDefault = !configuredWorkingDirectory
    || (installPath && path.win32.resolve(configuredWorkingDirectory).toLowerCase() === path.win32.resolve(installPath).toLowerCase());
  const shortcutWorkingDirectory = String(shortcut?.cwd || '').trim();
  const workingDirectory = !usesShortcutFolderDefault && configuredWorkingDirectory
    ? configuredWorkingDirectory
    : shortcutWorkingDirectory || path.win32.dirname(targetPath);
  const embeddedArguments = shortcut && Object.prototype.hasOwnProperty.call(shortcut, 'args')
    ? String(shortcut.args || '').trim()
    : String(game?.launchTargetArguments || '').trim();
  const configuredArguments = String(game?.launchArguments || '').trim();
  const launchArguments = [embeddedArguments, configuredArguments].filter(Boolean).join(' ');
  const launchGame = { ...game, executablePath: targetPath, workingDirectory, launchArguments };
  const monitorGame = { ...launchGame, installPath: path.win32.dirname(targetPath) };
  return { launchGame, monitorGame };
}

function inspectWorkingDirectory(plan, fsImpl = require('node:fs')) {
  try {
    if (fsImpl.statSync(plan.workingDirectory).isDirectory()) return null;
  } catch (error) {
    if (error?.code !== 'ENOENT' && error?.code !== 'ENOTDIR') throw error;
  }
  return { launched: false, reason: 'missing-working-directory', suggestedWorkingDirectory: path.win32.dirname(plan.filePath) };
}

function launchWindowsGame(plan, options = {}) {
  const helperPath = options.helperPath || path.join(__dirname, 'launch-game.ps1');
  const request = Buffer.from(JSON.stringify(plan), 'utf8').toString('base64');
  return new Promise((resolve, reject) => {
    (options.execFileImpl || execFile)('powershell.exe', [
      '-NoProfile', '-NonInteractive', '-ExecutionPolicy', 'Bypass',
      '-File', helperPath, '-RequestBase64', request,
    ], { windowsHide: true, encoding: 'utf8', maxBuffer: 1024 * 1024 }, (error, stdout = '') => {
      let result;
      try { result = JSON.parse(stdout.trim()); }
      catch { reject(new Error(`无法读取游戏启动结果：${error?.message || '启动助手未返回有效结果'}`)); return; }
      if (error || !result.ok) {
        const failure = new Error(result.nativeCode === 1223
          ? '已取消管理员授权，游戏未启动'
          : `游戏启动失败：${result.error || error?.message || '未知系统错误'}`);
        failure.code = result.nativeCode;
        reject(failure);
      } else resolve(result);
    });
  });
}

function windowOwnerPids(pids) {
  if (!pids.length) return Promise.resolve([]);
  const ids = pids.map(Number).filter(pid => Number.isInteger(pid) && pid > 0);
  if (!ids.length) return Promise.resolve([]);
  return new Promise(resolve => {
    execFile('powershell.exe', ['-NoProfile', '-NonInteractive', '-Command',
      `Get-Process -Id ${ids.join(',')} -ErrorAction SilentlyContinue | Where-Object { $_.MainWindowHandle -ne 0 } | Select-Object -ExpandProperty Id`,
    ], { windowsHide: true, timeout: 4000 }, (error, stdout) => resolve(error ? [] : parseProcessIds(stdout)));
  });
}

async function collectProcessTree(rootPid, children) {
  // A BAT/LE/shortcut wrapper may already have exited, but its children still
  // retain ParentProcessId. Re-walking the tree is what catches a child that
  // appears after the wrapper is gone.
  const seen = new Set();
  const queue = Number.isInteger(rootPid) && rootPid > 0 ? [rootPid] : [];
  while (queue.length) {
    const pid = queue.shift();
    if (seen.has(pid)) continue;
    seen.add(pid);
    for (const child of await children(pid)) if (!seen.has(child)) queue.push(child);
  }
  return seen;
}

async function completeLaunchConfirmation(pids, context, options) {
  let identities;
  if (options.captureIdentities) {
    // Capture PID and creation time together, before window probing can outlive
    // a short-lived wrapper. Monitoring must receive this same observation.
    const table = await (options.readProcessTableImpl || readProcessTable)();
    const cutoff = Date.parse(context.notBefore);
    identities = Array.isArray(table) ? table.filter(row => pids.includes(row.pid)
      && Number.isFinite(Date.parse(row.createdAt))
      && (!Number.isFinite(cutoff) || Date.parse(row.createdAt) >= cutoff)) : [];
    if (!identities.length) {
      const error = new Error('游戏可能已经打开，但未能确认本次进程身份；本次未开始计时，请先检查游戏窗口，不要重复启动');
      error.launchState = 'unconfirmed';
      throw error;
    }
  }
  const confirmedPids = identities ? identities.map(row => row.pid) : pids;
  const owners = await (options.windowOwnerPidsImpl || windowOwnerPids)(confirmedPids);
  const selected = owners.length ? owners.filter(pid => confirmedPids.includes(pid)) : confirmedPids;
  return options.captureIdentities
    ? { pids: selected, identities: identities.filter(row => selected.includes(row.pid)) }
    : selected;
}

async function confirmLaunchObservation(result, context, options = {}) {
  return confirmLaunchResult(result, context, { ...options, captureIdentities: true });
}

async function confirmLaunchResult(result, context, options = {}) {
  const children = options.getChildPidsImpl || (pid => getChildPids(pid, undefined, { notBefore: context.notBefore }));
  const findRunning = options.findRunningSessionPidsImpl || findRunningSessionPids;
  const sleep = options.sleepImpl || (ms => new Promise(resolve => setTimeout(resolve, ms)));
  const deadlineMs = Number.isFinite(options.confirmTimeoutMs) ? options.confirmTimeoutMs : DEFAULT_CONFIRM_TIMEOUT_MS;
  const retryMs = Number.isFinite(options.confirmRetryMs) ? options.confirmRetryMs : DEFAULT_CONFIRM_RETRY_MS;
  const startedAt = Date.now();

  // Plan T03: a wrapper that spawns its game and exits leaves a race -- the
  // child may not exist yet on the first sweep. Observe on a bounded deadline,
  // re-walking the tree each round, instead of deciding from a single sample.
  let trackedPids = [];
  let observation = null;
  let lastState = null;
  for (;;) {
    const seen = await collectProcessTree(result.processId, children);
    trackedPids = [...seen].filter(pid => !(result.exited && pid === result.processId));
    observation = await observeLaunchProcesses({
      ...context,
      trackedPids,
      isPidAliveImpl: options.isPidAliveImpl,
      runningProcessIdsUnderImpl: options.runningProcessIdsUnderImpl
    });
    lastState = observation.state;
    if (observation.liveTracked.length) break;
    if (Date.now() - startedAt >= deadlineMs) break;
    await sleep(retryMs);
  }

  // Entering "running" needs positive evidence from this launch. A pid we merely
  // captured earlier is not evidence, so dead pids are never returned, and an
  // unreadable process table yields "unknown" rather than a verdict.
  if (observation.liveTracked.length) {
    // Prefer the processes that actually own game/console windows, rather than
    // keeping a session alive for a detached shell compatibility helper.
    return completeLaunchConfirmation(observation.liveTracked, context, options);
  }
  const running = observation.state === "unknown"
    ? null
    : (await findRunning({ ...context, trackedPids, isPidAliveImpl: options.isPidAliveImpl, runningProcessIdsUnderImpl: options.runningProcessIdsUnderImpl }) || null);
  if (running === null) {
    if (observation.state === "unknown") {
      const error = new Error('无法确认游戏进程，已尝试启动但未能确认运行状态；可稍后重试或检查游戏是否已启动');
      error.launchState = 'unconfirmed';
      throw error;
    }
    if (result.exited && result.exitCode !== 0) {
      throw new Error(`启动程序异常退出（退出码 ${result.exitCode}），未开始记录游玩时长。请检查启动文件和工作目录`);
    }
    throw new Error('启动程序已退出，但未检测到游戏进程，未开始记录游玩时长。请检查启动文件和工作目录');
  }
  if (running.length) {
    return completeLaunchConfirmation(running, context, options);
  }
  if (result.exited && result.exitCode !== 0) {
    throw new Error(`启动程序异常退出（退出码 ${result.exitCode}），未开始记录游玩时长。请检查启动文件和工作目录`);
  }
  throw new Error('启动程序已退出，但未检测到游戏进程，未开始记录游玩时长。请检查启动文件和工作目录');
}

module.exports = {
  inspectWorkingDirectory,
  buildLaunchPlan,
  resolveShortcutLaunch,
  launchWindowsGame,
  confirmLaunchResult,
  confirmLaunchObservation,
  collectProcessTree,
  quoteWindowsArgument,
  windowOwnerPids,
  DEFAULT_CONFIRM_TIMEOUT_MS,
  DEFAULT_CONFIRM_RETRY_MS
};
