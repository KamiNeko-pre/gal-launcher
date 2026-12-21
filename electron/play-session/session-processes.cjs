const { execFile } = require('node:child_process');

// One snapshot keeps parent/child evidence consistent and avoids one shell per PID.
function readProcessTable(execFileImpl = execFile) {
  const script = "@(Get-CimInstance Win32_Process | ForEach-Object { [pscustomobject]@{pid=[int]$_.ProcessId; parentPid=[int]$_.ParentProcessId; createdAt=$_.CreationDate.ToUniversalTime().ToString('o')} }) | ConvertTo-Json -Compress";
  return new Promise(resolve => execFileImpl('powershell.exe', ['-NoProfile', '-NonInteractive', '-Command', script], { windowsHide: true, timeout: 4500, maxBuffer: 1024 * 1024, encoding: 'utf8' }, (error, stdout) => {
    if (error) return resolve(null);
    try {
      const parsed = JSON.parse(stdout);
      const rows = Array.isArray(parsed) ? parsed : [parsed];
      if (rows.some(row => !Number.isInteger(row?.pid) || !Number.isInteger(row.parentPid) || !Number.isFinite(Date.parse(row.createdAt)))) return resolve(null);
      resolve(rows);
    } catch { resolve(null); }
  }));
}

function selectSessionProcesses(identities, table) {
  if (!Array.isArray(table)) return { state: 'unknown', reason: 'process-table-unavailable' };
  const known = new Map((identities || []).filter(row => Number.isFinite(Date.parse(row?.createdAt))).map(row => [row.pid, row]));
  if (!known.size) return { state: 'unknown', reason: 'session-identity-unavailable' };
  const live = new Map(table.map(row => [row.pid, row]));
  // Historical parents remain evidence after exit, but a reused PID is no
  // longer an attribution root for children of the replacement process.
  let changed = true;
  while (changed) {
    changed = false;
    for (const child of table) {
      if (known.has(child.pid)) continue;
      const parent = known.get(child.parentPid);
      if (!parent || Date.parse(child.createdAt) < Date.parse(parent.createdAt)) continue;
      const currentParent = live.get(parent.pid);
      if (currentParent && currentParent.createdAt !== parent.createdAt) continue;
      known.set(child.pid, child);
      changed = true;
    }
  }
  return {
    state: 'known',
    identities: [...known.values()],
    pids: [...known.values()].filter(row => live.get(row.pid)?.createdAt === row.createdAt).map(row => row.pid)
  };
}

async function observeSessionProcesses(identities, readTable = readProcessTable) {
  return selectSessionProcesses(identities, await readTable());
}

module.exports = { readProcessTable, selectSessionProcesses, observeSessionProcesses };
