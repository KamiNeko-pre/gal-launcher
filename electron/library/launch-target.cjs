const fs = require("node:fs");
const path = require("node:path");

function stripTransientInstallationState(game) {
  if (!game || typeof game !== "object") return { game, changed: false };
  const transientKeys = ['installationStatus', 'currentSessionObservedSeconds', 'currentSessionObservedAt', 'currentSessionMonitoringState'];
  if (!transientKeys.some(key => Object.hasOwn(game, key))) {
    return { game, changed: false };
  }
  const persistedGame = { ...game };
  for (const key of transientKeys) delete persistedGame[key];
  return { game: persistedGame, changed: true };
}

function stripTransientInstallationStates(games) {
  if (!Array.isArray(games)) return { games: [], changed: false };
  let changed = false;
  const stripped = games.map(game => {
    const result = stripTransientInstallationState(game);
    changed ||= result.changed;
    return result.game;
  });
  return { games: stripped, changed };
}

function inspectLaunchTarget(game, fsImpl = fs) {
  const executablePath = typeof game?.executablePath === "string"
    ? game.executablePath.trim()
    : "";
  if (!executablePath) return { available: false, reason: "missing-executable" };
  let exists = false;
  try { exists = Boolean(fsImpl.existsSync(executablePath)); } catch {}
  if (!exists) {
    // A missing root means a disconnected drive/share. A reachable root with
    // a missing file is a deletion or move; both retain the library record,
    // but the UI can now explain the actual state.
    const parsed = path.win32.parse(executablePath);
    let rootAvailable = true;
    if (parsed.root) {
      try { rootAvailable = Boolean(fsImpl.existsSync(parsed.root)); } catch { rootAvailable = false; }
    }
    return { available: false, reason: rootAvailable ? "missing-executable" : "location-unavailable" };
  }
  return { available: true, executablePath };
}

function deriveInstallationStatus(game, { fsImpl = fs, readShortcutLink } = {}) {
  const isoPath = typeof game?.isoPath === "string" ? game.isoPath.trim() : "";
  if (isoPath) {
    const iso = inspectLaunchTarget({ executablePath: isoPath }, fsImpl);
    return iso.available ? "available" : iso.reason;
  }

  const executablePath = typeof game?.executablePath === "string" ? game.executablePath.trim() : "";
  if (!executablePath) return undefined;
  const target = inspectLaunchTarget({ executablePath }, fsImpl);
  if (!target.available) return target.reason;

  if (path.extname(executablePath).toLowerCase() === ".lnk") {
    let targetPath = typeof game.launchTargetPath === "string" ? game.launchTargetPath.trim() : "";
    if (typeof readShortcutLink === "function") {
      try { targetPath = readShortcutLink(executablePath)?.target || targetPath; }
      catch { if (!targetPath) return "missing-executable"; }
    }
    if (targetPath) {
      const shortcutTarget = inspectLaunchTarget({ executablePath: targetPath }, fsImpl);
      if (!shortcutTarget.available) return shortcutTarget.reason;
    }
  }

  return "available";
}

module.exports = {
  deriveInstallationStatus,
  inspectLaunchTarget,
  stripTransientInstallationState,
  stripTransientInstallationStates
};
