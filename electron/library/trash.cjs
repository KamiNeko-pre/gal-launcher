const fs = require("node:fs");
const path = require("node:path");

const TRASH_VERSION = 1;
const RETENTION_DAYS = 30;
const RETENTION_MS = RETENTION_DAYS * 24 * 60 * 60 * 1000;
const DEFAULT_FILE_NAME = "recently-removed.json";

function cloneValue(value) {
  if (typeof structuredClone === "function") return structuredClone(value);
  return JSON.parse(JSON.stringify(value));
}

function text(value) {
  return typeof value === "string" ? value.trim() : String(value || "").trim();
}

function asDate(value, fallback = null) {
  if (value instanceof Date && Number.isFinite(value.getTime())) return new Date(value.getTime());
  const parsed = Date.parse(value || "");
  return Number.isFinite(parsed) ? new Date(parsed) : fallback;
}

function asIso(value, fallback = null) {
  const date = asDate(value, fallback);
  return date ? date.toISOString() : null;
}

function nowDate(value) {
  return asDate(value, new Date());
}

function positiveRetention(value) {
  const numeric = Number(value);
  return Number.isFinite(numeric) && numeric > 0 ? numeric : RETENTION_MS;
}

function normalizeGameSnapshot(value) {
  if (!value || typeof value !== "object" || Array.isArray(value)) return null;
  const id = text(value.id);
  if (!id) return null;
  return cloneValue({ ...value, id });
}

function normalizeTrashEntry(value, index = 0) {
  const game = normalizeGameSnapshot(value?.game);
  if (!game) return null;

  const removedAt = asIso(value?.removedAt);
  if (!removedAt) return null;

  const expiresAt = asIso(value?.expiresAt, new Date(Date.parse(removedAt) + RETENTION_MS));
  if (!expiresAt || Date.parse(expiresAt) < Date.parse(removedAt)) return null;

  const entry = {
    id: game.id,
    game,
    removedAt,
    expiresAt
  };
  if (Number.isInteger(value?.position) && value.position >= 0) entry.position = value.position;
  if (text(value?.reason)) entry.reason = text(value.reason);
  return entry;
}

function normalizeTrashDocument(value) {
  const source = Array.isArray(value) ? { entries: value } : value && typeof value === "object" ? value : {};
  const byId = new Map();
  for (const [index, raw] of (Array.isArray(source.entries) ? source.entries : []).entries()) {
    const entry = normalizeTrashEntry(raw, index);
    if (!entry) continue;
    const previous = byId.get(entry.id);
    if (!previous || Date.parse(entry.removedAt) >= Date.parse(previous.removedAt)) byId.set(entry.id, entry);
  }
  return { version: TRASH_VERSION, entries: [...byId.values()] };
}

function normalizeIds(ids) {
  const values = ids == null ? [] : (Array.isArray(ids) || ids instanceof Set ? [...ids] : [ids]);
  return [...new Set(values.map(text).filter(Boolean))];
}

function runningPredicate(options) {
  if (typeof options.isRunning === "function") return options.isRunning;
  const runningIds = new Set(normalizeIds(options.runningGameIds));
  return game => runningIds.has(text(game?.id));
}

function emptyMutationResult(games, trash, requestedIds = []) {
  return {
    games: Array.isArray(games) ? games.slice() : [],
    trash: normalizeTrashDocument(trash),
    requestedIds,
    removed: [],
    skipped: [],
    missing: []
  };
}

/**
 * Move selected game records into a 30-day tombstone document.
 *
 * The function is pure: it never deletes an installation path or mutates the
 * supplied game records. `options.isRunning` is the authoritative runtime
 * check; `runningGameIds` is a serializable alternative for IPC callers.
 */
function softDeleteGames(games, ids, options = {}) {
  const requestedIds = normalizeIds(ids);
  const sourceGames = Array.isArray(games) ? games : [];
  const existingTrash = options.trash ?? options.trashDocument ?? { entries: [] };
  if (!requestedIds.length) return emptyMutationResult(sourceGames, existingTrash, requestedIds);

  const targetIds = new Set(requestedIds);
  const isRunning = runningPredicate(options);
  const now = nowDate(options.now);
  const retentionMs = positiveRetention(options.retentionMs);
  const removedAt = now.toISOString();
  const expiresAt = new Date(now.getTime() + retentionMs).toISOString();
  const activeGames = [];
  const removed = [];
  const skipped = [];
  const seenIds = new Set();

  sourceGames.forEach((game, position) => {
    const id = text(game?.id);
    if (!targetIds.has(id)) {
      activeGames.push(game);
      return;
    }
    seenIds.add(id);
    if (isRunning(game)) {
      activeGames.push(game);
      skipped.push({ id, reason: "running" });
      return;
    }
    const entry = {
      id,
      game: cloneValue(game),
      removedAt,
      expiresAt,
      position
    };
    if (text(options.reason)) entry.reason = text(options.reason);
    removed.push(entry);
  });

  const missing = requestedIds
    .filter(id => !seenIds.has(id))
    .map(id => ({ id, reason: "not-found" }));
  const removedIds = new Set(removed.map(entry => entry.id));
  const keptEntries = normalizeTrashDocument(existingTrash).entries
    .filter(entry => !removedIds.has(entry.id));
  const trash = normalizeTrashDocument({ entries: [...keptEntries, ...removed] });

  return { games: activeGames, trash, requestedIds, removed, skipped, missing };
}

function isExpired(entry, now) {
  return Date.parse(entry.expiresAt) <= now.getTime();
}

function selectionSet(ids) {
  return ids == null ? null : new Set(normalizeIds(ids));
}

/**
 * Restore selected, unexpired game snapshots. Existing active IDs are kept and
 * reported as conflicts so a restore cannot silently overwrite newer records.
 */
function restoreGames(games, trash, ids, options = {}) {
  const sourceGames = Array.isArray(games) ? games : [];
  const normalized = normalizeTrashDocument(trash);
  const now = nowDate(options.now);
  const selected = selectionSet(ids);
  const activeIds = new Set(sourceGames.map(game => text(game?.id)).filter(Boolean));
  const restored = [];
  const expired = [];
  const conflicts = [];
  const unavailable = [];
  const retained = [];
  const handled = new Set();

  for (const entry of normalized.entries) {
    const selectedEntry = selected === null || selected.has(entry.id);
    if (isExpired(entry, now)) {
      if (selectedEntry) {
        expired.push({ id: entry.id, reason: "expired" });
        handled.add(entry.id);
      }
      continue;
    }
    if (!selectedEntry) {
      retained.push(entry);
      continue;
    }
    handled.add(entry.id);
    if (activeIds.has(entry.id)) {
      conflicts.push({ id: entry.id, reason: "already-active" });
      retained.push(entry);
      continue;
    }
    const game = cloneValue(entry.game);
    restored.push(game);
    activeIds.add(entry.id);
  }

  if (selected !== null) {
    for (const id of selected) {
      if (!handled.has(id)) unavailable.push({ id, reason: "not-found" });
    }
  }

  const restoredGames = [...sourceGames, ...restored];
  return {
    games: restoredGames,
    trash: normalizeTrashDocument({ entries: retained }),
    requestedIds: selected === null ? normalized.entries.map(entry => entry.id) : [...selected],
    restored,
    expired,
    conflicts,
    unavailable
  };
}

function listRecentlyRemoved(trash, options = {}) {
  const now = nowDate(options.now);
  return normalizeTrashDocument(trash).entries
    .filter(entry => !isExpired(entry, now))
    .sort((left, right) => Date.parse(right.removedAt) - Date.parse(left.removedAt))
    .map(cloneValue);
}

function purgeExpiredTrash(trash, options = {}) {
  const now = nowDate(options.now);
  const normalized = normalizeTrashDocument(trash);
  const purged = normalized.entries.filter(entry => isExpired(entry, now)).map(cloneValue);
  const retained = normalized.entries.filter(entry => !isExpired(entry, now));
  return { trash: { version: TRASH_VERSION, entries: retained }, purged };
}

function createTrashRepository({ getUserDataPath, fsImpl = fs, fileName = DEFAULT_FILE_NAME } = {}) {
  if (typeof getUserDataPath !== "function") throw new TypeError("getUserDataPath is required");
  const safeFileName = text(fileName) || DEFAULT_FILE_NAME;

  function filePath() {
    const directory = path.join(getUserDataPath(), "library");
    fsImpl.mkdirSync(directory, { recursive: true });
    return path.join(directory, safeFileName);
  }

  function unreadable(message, cause) {
    return Object.assign(new Error(message, { cause }), { code: 'TRASH_UNREADABLE', kind: 'trash-unreadable', libraryPath: filePath() });
  }
  function validate(value) {
    const document = Array.isArray(value) ? { entries: value } : value;
    if (!document || typeof document !== 'object' || !Array.isArray(document.entries)) throw unreadable('最近移除记录结构损坏，已停止写入，请恢复原文件。');
    if (Object.hasOwn(document, 'version') && document.version !== TRASH_VERSION) throw unreadable('最近移除记录版本不受支持，已停止写入。');
    if (document.entries.some(entry => !normalizeTrashEntry(entry))) throw unreadable('最近移除记录含有无效条目，已停止写入，请恢复原文件。');
    return normalizeTrashDocument(value);
  }

  function read() {
    let raw;
    try {
      raw = fsImpl.readFileSync(filePath(), "utf8");
    } catch (error) {
      if (error?.code === 'ENOENT') return normalizeTrashDocument([]);
      throw unreadable(`无法读取最近移除记录，原文件未修改：${error.message}`, error);
    }
    let parsed;
    try { parsed = JSON.parse(raw); }
    catch (error) { throw unreadable('最近移除记录无法解析，原文件未修改，请恢复原文件。', error); }
    return validate(parsed);
  }

  function write(value) {
    const normalized = validate(value);
    // Every writer verifies existing recovery data, even without a prior read.
    read();
    const target = filePath();
    const contents = JSON.stringify(normalized, null, 2);
    if (typeof fsImpl.renameSync !== "function") {
      fsImpl.writeFileSync(target, contents, "utf8");
      return normalized;
    }
    const temporary = `${target}.${process.pid}.${Date.now()}.tmp`;
    fsImpl.writeFileSync(temporary, contents, "utf8");
    try {
      const staged = fsImpl.readFileSync(temporary, 'utf8');
      if (staged !== contents) throw new Error('最近移除记录写入不完整，原文件未替换。');
      validate(JSON.parse(staged));
      fsImpl.renameSync(temporary, target);
    } catch (error) {
      try { fsImpl.unlinkSync?.(temporary); } catch {}
      throw error;
    }
    return normalized;
  }

  function purgeExpired(options = {}) {
    const result = purgeExpiredTrash(read(), options);
    if (result.purged.length) write(result.trash);
    return result;
  }

  return {
    filePath,
    read,
    write,
    listRecentlyRemoved: options => listRecentlyRemoved(read(), options),
    purgeExpired
  };
}

module.exports = {
  DEFAULT_FILE_NAME,
  RETENTION_DAYS,
  RETENTION_MS,
  TRASH_VERSION,
  createTrashRepository,
  listRecentlyRemoved,
  normalizeTrashDocument,
  purgeExpiredTrash,
  restoreGames,
  softDeleteGames
};
