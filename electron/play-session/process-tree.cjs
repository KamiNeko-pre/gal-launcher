const path = require("node:path");
const { execFile } = require("node:child_process");

function isUsableProcessRoot(root) {
  if (!root) return false;
  const resolved = path.resolve(root);
  const parsed = path.parse(resolved);
  return resolved.length > parsed.root.length + 4;
}

function monitorRootForGame(game) {
  return game.installPath || game.workingDirectory || path.dirname(game.executablePath || "");
}

function parseProcessIds(stdout) {
  return [...new Set(
    String(stdout || "")
      .split(/\r?\n/)
      .map((line) => line.trim())
      .filter(Boolean)
      .map(Number)
      .filter((pid) => Number.isFinite(pid) && pid > 0)
  )];
}

// tasklist is localized, so the "no running tasks" sentinel cannot be matched by
// text and the PID has to be read out of its own field. The default table output
// is space-padded and ambiguous: an image name may contain spaces, and the PID
// column cannot be separated reliably. The caller therefore always requests
// /FO CSV, which is unambiguous. Any other shape is treated as "cannot tell"
// rather than guessed, because a wrong answer here means either losing a running
// game or inventing a fake session.
function parseTasklistPids(stdout, requestedPid) {
  const wanted = Number(requestedPid);
  if (!Number.isFinite(wanted) || wanted <= 0) return null;
  for (const row of String(stdout || "").split(/\r?\n/)) {
    if (!row.includes('"')) continue;
    // "image name","PID","session name","session #","memory"
    const cells = row.split('"').filter((cell, index) => index % 2 === 1);
    if (cells.length >= 2 && Number(cells[1].trim()) === wanted) return wanted;
  }
  return null;
}

function runningProcessIdsUnder(root) {
  return new Promise((resolve) => {
    if (process.platform !== "win32" || !isUsableProcessRoot(root)) return resolve([]);
    const normalized = path.resolve(root).replace(/'/g, "''");
    // A non-elevated reader cannot read ExecutablePath for elevated processes,
    // so they are excluded here. Elevated launches stay tracked through the PID
    // path (see confirmLaunchResult), which uses tasklist and sees them fine.
    const script = `$root = '${normalized}'; if (-not $root.EndsWith('\\')) { $root = $root + '\\' }; Get-CimInstance Win32_Process | Where-Object { $_.ExecutablePath -and $_.ExecutablePath.StartsWith($root, [System.StringComparison]::OrdinalIgnoreCase) } | Select-Object -ExpandProperty ProcessId`;
    execFile("powershell.exe", ["-NoProfile", "-ExecutionPolicy", "Bypass", "-Command", script], { windowsHide: true, timeout: 4500, maxBuffer: 1024 * 64 }, (error, stdout) => {
      if (error) return resolve(null);
      resolve(parseProcessIds(stdout));
    });
  });
}

// Baseline capture must keep "unknown" distinguishable from "nothing was running":
// collapsing a query failure into an empty list makes pre-launch processes look
// like this game's own children. The launch still proceeds; the caller is told
// the evidence is degraded instead of being handed a false answer.
async function captureProcessBaseline(root, runningProcessIdsUnderImpl = runningProcessIdsUnder) {
  for (let attempt = 0; attempt < 2; attempt += 1) {
    const result = await runningProcessIdsUnderImpl(root);
    if (result !== null) {
      return {
        state: "known",
        pids: [...new Set((Array.isArray(result) ? result : [])
          .map(Number)
          .filter((pid) => Number.isFinite(pid) && pid > 0))]
      };
    }
  }
  return { state: "unknown", reason: "process-scan-unavailable" };
}

function readProcessIdentity(pid, { execFileImpl = execFile } = {}) {
  const wanted = Number(pid);
  if (!Number.isInteger(wanted) || wanted <= 0) return Promise.resolve({ state: 'dead', pid: wanted });
  const script = `$p = Get-CimInstance Win32_Process -Filter "ProcessId = ${wanted}"; if ($p) { [pscustomobject]@{pid=[int]$p.ProcessId; createdAt=$p.CreationDate.ToUniversalTime().ToString('o'); parentPid=[int]$p.ParentProcessId; path=$p.ExecutablePath} | ConvertTo-Json -Compress }`;
  return new Promise(resolve => execFileImpl('powershell.exe', ['-NoProfile', '-NonInteractive', '-Command', script], { windowsHide: true, timeout: 4500, encoding: 'utf8' }, (error, stdout) => {
    if (error) return resolve({ state: 'unknown', pid: wanted, reason: 'identity-query-failed' });
    if (!String(stdout || '').trim()) return resolve({ state: 'dead', pid: wanted });
    try {
      const data = JSON.parse(stdout);
      if (data.pid !== wanted || !Number.isFinite(Date.parse(data.createdAt))) throw new Error('invalid identity');
      resolve({ ...data, state: 'alive' });
    } catch { resolve({ state: 'unknown', pid: wanted, reason: 'invalid-identity-response' }); }
  }));
}

function isPidAlive(pid, { execFileImpl = execFile, expectedCreatedAt } = {}) {
  const wanted = Number(pid);
  if (expectedCreatedAt) return readProcessIdentity(wanted, { execFileImpl }).then(observation => {
    if (observation.state === 'alive' && observation.createdAt !== expectedCreatedAt) return { state: 'dead', pid: wanted, reason: 'pid-reused' };
    return observation;
  });
  if (!Number.isFinite(wanted) || wanted <= 0) {
    return Promise.resolve({ state: "dead", pid: Number(pid) || 0 });
  }
  return new Promise((resolve) => {
    // /FO CSV is required: the default table output cannot be parsed reliably.
    execFileImpl("tasklist", ["/FI", `PID eq ${wanted}`, "/NH", "/FO", "CSV"], { windowsHide: true, timeout: 3000, encoding: "latin1" }, (error, stdout) => {
      // A command failure is unknown, not proof of exit.
      if (error) return resolve({ state: "unknown", pid: wanted, reason: "tasklist-failed" });
      const matched = parseTasklistPids(stdout, wanted) !== null;
      resolve(matched ? { state: "alive", pid: wanted } : { state: "dead", pid: wanted });
    });
  });
}

function parseWmicChildPids(stdout) {
  return [...new Set(String(stdout || "")
    .split(/\r?\n/)
    .filter(Boolean)
    .slice(1)
    .map((line) => Number(line.split(",").at(-1)?.trim()))
    .filter((pid) => Number.isFinite(pid) && pid > 0))];
}

function getChildPids(parentPid, execFileImpl = execFile, { notBefore } = {}) {
  return new Promise((resolve) => {
    const normalizedParentPid = Number(parentPid);
    if (!Number.isFinite(normalizedParentPid) || normalizedParentPid <= 0) return resolve([]);
    // WMIC is removed by default on Windows 11 24H2+, so CIM is the only path.
    const cutoff = Date.parse(notBefore || '');
    const script = Number.isFinite(cutoff)
      ? `@(Get-CimInstance Win32_Process -Filter \"ParentProcessId = ${normalizedParentPid}\" | ForEach-Object { [pscustomobject]@{pid=[int]$_.ProcessId; createdAt=$_.CreationDate.ToUniversalTime().ToString('o')} }) | ConvertTo-Json -Compress`
      : `Get-CimInstance Win32_Process -Filter \"ParentProcessId = ${normalizedParentPid}\" | Select-Object -ExpandProperty ProcessId`;
    execFileImpl("powershell.exe", ["-NoProfile", "-NonInteractive", "-Command", script], { windowsHide: true, timeout: 4000 }, (error, stdout) => {
      if (error) return resolve([]);
      if (!Number.isFinite(cutoff)) return resolve(parseProcessIds(stdout));
      try {
        const parsed = String(stdout || '').trim() ? JSON.parse(stdout) : [];
        const identities = Array.isArray(parsed) ? parsed : [parsed];
        resolve(identities.filter(item => Number.isInteger(item?.pid) && item.pid > 0 && Date.parse(item.createdAt) >= cutoff).map(item => item.pid));
      } catch { resolve([]); }
    });
  });
}

function normalizeBaseline(baseline) {
  if (baseline && baseline.state === "known" && Array.isArray(baseline.pids)) {
    return new Set(baseline.pids.map(Number).filter((pid) => Number.isFinite(pid) && pid > 0));
  }
  return null;
}

// Reports which tracked pids are still alive, and whether the wider process table
// could be read at all. Returns an observation object rather than a pid list so
// callers cannot accidentally treat "unknown" as "empty".
async function observeLaunchProcesses({
  trackedPids,
  trackedIdentities = [],
  baselinePids = [],
  monitorRoot,
  isPidAliveImpl = isPidAlive,
  runningProcessIdsUnderImpl = runningProcessIdsUnder
}) {
  const tracked = [...new Set((Array.isArray(trackedPids) ? trackedPids : [])
    .map(Number)
    .filter((pid) => Number.isFinite(pid) && pid > 0))];
  const observations = [];
  for (const pid of tracked) {
    let raw;
    try {
      const identity = trackedIdentities.find(item => item?.pid === pid);
      raw = await isPidAliveImpl(pid, { expectedCreatedAt: identity?.createdAt });
      if (identity?.createdAt && raw?.state === 'alive') {
        raw = !raw.createdAt
          ? { state: 'unknown', pid, reason: 'identity-unavailable' }
          : raw.createdAt !== identity.createdAt
            ? { state: 'dead', pid, reason: 'pid-reused' } : raw;
      }
    } catch (error) {
      raw = { state: "unknown", reason: error instanceof Error ? error.message : String(error) };
    }
    // The protocol carries alive/dead/unknown. A bare boolean cannot express
    // "could not tell", so it is never coerced into a verdict.
    if (raw && typeof raw === "object" && typeof raw.state === "string") {
      observations.push(raw.pid === pid ? raw : { ...raw, pid });
    } else {
      observations.push({ state: "unknown", pid, reason: "unrecognised-liveness-result" });
    }
  }
  const liveTracked = observations.filter((item) => item && item.state === "alive").map((item) => item.pid);
  if (liveTracked.length) {
    return { state: "known", liveTracked, observations, discovered: null, baselineKnown: true };
  }
  const discovered = await runningProcessIdsUnderImpl(monitorRoot);
  if (discovered === null) {
    return { state: "unknown", liveTracked, observations, discovered: null, baselineKnown: normalizeBaseline(baselinePids) !== null };
  }
  const candidates = (Array.isArray(discovered) ? discovered : []).map(Number).filter((pid) => Number.isFinite(pid) && pid > 0);
  // A tracked pid that is known dead is excluded even if the directory scan still
  // lists it: the pid number may already belong to an unrelated process.
  const deadTracked = new Set(observations.filter((item) => item.state === "dead").map((item) => item.pid));
  return {
    state: "known",
    liveTracked,
    observations,
    discovered: candidates.filter((pid) => !deadTracked.has(pid)),
    baselineKnown: true
  };
}

async function findRunningSessionPids(options) {
  const observation = await observeLaunchProcesses(options);
  if (observation.state === "unknown") return null;
  if (observation.liveTracked.length) return observation.liveTracked;
  if (observation.observations.some(item => item.state === 'unknown')) return null;
  const baseline = normalizeBaseline(options.baselinePids);
  // An unknown baseline cannot exclude pre-launch processes, so a directory hit
  // is not attributable to this game.
  if (baseline === null) return null;
  const excluded = baseline;
  return [...new Set(observation.discovered.filter((pid) => !excluded.has(pid)))];
}

module.exports = {
  captureProcessBaseline,
  findRunningSessionPids,
  isUsableProcessRoot,
  monitorRootForGame,
  normalizeBaseline,
  observeLaunchProcesses,
  parseProcessIds,
  parseTasklistPids,
  parseWmicChildPids,
  runningProcessIdsUnder,
  isPidAlive,
  readProcessIdentity,
  getChildPids
};
