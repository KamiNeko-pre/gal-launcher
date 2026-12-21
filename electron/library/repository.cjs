const fs = require("node:fs");
const path = require("node:path");
const { normalizeLibraryDocument, CURRENT_VERSION } = require("./bookshelves.cjs");
const SUPPORTED_VERSION = CURRENT_VERSION;

function validateLibraryShape(value) {
  const document = Array.isArray(value) ? { games: value } : value;
  if (!document || typeof document !== 'object' || !Array.isArray(document.games)) return 'games 必须是数组';
  if (Object.hasOwn(document, 'version') && (!Number.isInteger(document.version) || document.version < 1)) return 'version 必须是正整数';
  const ids = new Set();
  for (const game of document.games) {
    if (!game || typeof game !== 'object' || Array.isArray(game) || typeof game.id !== 'string' || !game.id.trim()) return '游戏条目缺少有效 ID';
    if (ids.has(game.id)) return '游戏 ID 重复';
    ids.add(game.id);
  }
  if (Object.hasOwn(document, 'bookshelves') && !Array.isArray(document.bookshelves)) return 'bookshelves 必须是数组';
  if (document.bookshelves?.some(shelf => !shelf || typeof shelf !== 'object' || typeof shelf.name !== 'string' || !shelf.name.trim())) return '书架条目缺少名称';
  if (Object.hasOwn(document, 'collectionPreferences') && (!document.collectionPreferences || typeof document.collectionPreferences !== 'object' || Array.isArray(document.collectionPreferences))) return 'collectionPreferences 必须是对象';
  return null;
}

class LibraryReadError extends Error {
  constructor(message, { cause, path: filePath, kind, version } = {}) {
    super(message);
    this.name = "LibraryReadError";
    this.code = "LIBRARY_UNREADABLE";
    this.kind = kind || "unreadable";
    this.libraryPath = filePath;
    if (cause) this.cause = cause;
    if (version !== undefined) this.libraryVersion = version;
  }
}

class LibraryWriteError extends Error {
  constructor(message, { cause, path: filePath, kind } = {}) {
    super(message);
    this.name = "LibraryWriteError";
    this.code = "LIBRARY_WRITE_FAILED";
    this.kind = kind || "write-failed";
    this.libraryPath = filePath;
    if (cause) this.cause = cause;
  }
}

function createLibraryRepository({ getUserDataPath, fsImpl = fs } = {}) {
  if (typeof getUserDataPath !== "function") throw new TypeError("getUserDataPath is required");
  // Once a read has failed, writes stay blocked for the lifetime of this
  // repository. The user must recover the file deliberately.
  let blockedError = null;
  // A missing file is a genuine first run; a denied or broken read is not.
  function isMissingFileError(error) {
    return error?.code === "ENOENT";
  }
  function dataPath() {
    const dir = path.join(getUserDataPath(), "library");
    fsImpl.mkdirSync(dir, { recursive: true });
    return path.join(dir, "games.json");
  }
  function readLibrary() {
    return readDocument().games;
  }
  function noteReadFailure(error) {
    if (error instanceof LibraryReadError) blockedError = error;
    throw error;
  }
  function readDocument() {
    const target = dataPath();
    let raw;
    try {
      raw = fsImpl.readFileSync(target, "utf8");
    } catch (error) {
      // A missing file is a genuine first run. Anything else (denied, locked,
      // I/O) is not proof of an empty library and must not be reported as one.
      if (isMissingFileError(error)) {
        return normalizeLibraryDocument([]);
      }
      return noteReadFailure(new LibraryReadError(`无法读取游戏库：${error instanceof Error ? error.message : String(error)}`, { cause: error, path: target, kind: "unreadable" }));
    }
    let parsed;
    try {
      parsed = JSON.parse(raw);
    } catch (error) {
      return noteReadFailure(new LibraryReadError("游戏库文件已损坏，无法解析。请恢复备份或手动修复该文件后再继续。", { cause: error, path: target, kind: "corrupt" }));
    }
    if (parsed && typeof parsed === "object" && !Array.isArray(parsed) && Number.isFinite(parsed.version) && parsed.version > SUPPORTED_VERSION) {
      return noteReadFailure(new LibraryReadError(`游戏库版本 ${parsed.version} 高于当前支持的 ${SUPPORTED_VERSION}，为避免降级丢失数据已停止读取。`, { path: target, kind: "future-version", version: parsed.version }));
    }
    const shapeError = validateLibraryShape(parsed);
    if (shapeError) return noteReadFailure(new LibraryReadError(`游戏库结构已损坏：${shapeError}。请恢复备份后再继续。`, { path: target, kind: "invalid-shape" }));
    return {
      ...normalizeLibraryDocument(parsed),
      needsLegacyPreferenceMigration: !Object.hasOwn(parsed, 'collectionPreferences')
    };
  }
  function writeDocument(document, options = {}) {
    // Refuse to overwrite data we could not read: that is how a transient read
    // failure silently replaces a real library with an empty one. An explicit
    // restore is the one case where the user has decided to replace it.
    if (blockedError && !options.force) throw blockedError;
    if (!Array.isArray(document) && document?.version > SUPPORTED_VERSION) {
      throw new LibraryWriteError(`游戏库版本 ${document.version} 高于当前支持的 ${SUPPORTED_VERSION}，已拒绝降级写入。`, { path: dataPath(), kind: 'future-version' });
    }
    const shapeError = validateLibraryShape(document);
    if (shapeError) throw new LibraryWriteError(`游戏库结构不正确：${shapeError}`, { path: dataPath(), kind: "invalid-shape" });
    // Every write owns this check, including callers that never read first.
    // Only deliberate recovery may replace an unreadable existing document.
    if (!options.force) readDocument();
    const value = normalizeLibraryDocument(document);
    const target = dataPath();
    const contents = JSON.stringify(value, null, 2);
    if (typeof fsImpl.renameSync !== "function") {
      fsImpl.writeFileSync(target, contents, "utf8");
      return value;
    }
    // Plan T01: keep the previous file until the replacement is known to be
    // readable. A torn or truncated write must never be the only copy.
    let previous = null;
    try {
      previous = fsImpl.readFileSync(target, "utf8");
    } catch (error) {
      if (!isMissingFileError(error)) {
        throw new LibraryWriteError(`无法读取当前游戏库，已停止写入以避免覆盖：${error instanceof Error ? error.message : String(error)}`, { cause: error, path: target, kind: "unreadable-before-write" });
      }
    }
    const temporary = `${target}.${process.pid}.${Date.now()}.tmp`;
    try {
      fsImpl.writeFileSync(temporary, contents, "utf8");
    } catch (error) {
      throw new LibraryWriteError(`保存游戏库失败：${error instanceof Error ? error.message : String(error)}`, { cause: error, path: target, kind: "write-failed" });
    }
    // Verify the staged file really is complete and parseable before it becomes
    // the only copy of the user's library.
    let staged;
    try {
      staged = fsImpl.readFileSync(temporary, "utf8");
    } catch (error) {
      try { fsImpl.unlinkSync?.(temporary); } catch {}
      throw new LibraryWriteError("保存游戏库失败：写入的内容无法读回，已保留原文件。", { cause: error, path: target, kind: "verify-unreadable" });
    }
    // Parse before comparing bytes so an unparseable staged file reports the
    // specific cause rather than the generic "incomplete" one.
    try {
      JSON.parse(staged);
    } catch (error) {
      try { fsImpl.unlinkSync?.(temporary); } catch {}
      throw new LibraryWriteError("保存游戏库失败：写入内容无法解析，已保留原文件。", { cause: error, path: target, kind: "verify-unparseable" });
    }
    if (staged !== contents) {
      try { fsImpl.unlinkSync?.(temporary); } catch {}
      throw new LibraryWriteError("保存游戏库失败：写入内容不完整，已保留原文件。", { path: target, kind: "verify-mismatch" });
    }
    // Back up the old bytes before replacing the only live library.
    function saveBackup(backupTarget) {
      const stagedBackup = `${backupTarget}.${process.pid}.${Date.now()}.tmp`;
      try {
        fsImpl.writeFileSync(stagedBackup, previous, "utf8");
        if (fsImpl.readFileSync(stagedBackup, "utf8") !== previous) throw new Error("备份内容不完整");
        fsImpl.renameSync(stagedBackup, backupTarget);
      } catch (error) {
        try { fsImpl.unlinkSync?.(stagedBackup); } catch {}
        throw new LibraryWriteError("保存游戏库失败：无法保全原文件备份，原库未替换。", { cause: error, path: target, kind: "backup-failed" });
      }
    }
    try {
      if (previous !== null && previous !== staged) {
        let old;
        try { old = JSON.parse(previous); } catch {}
        if (Array.isArray(old) || (old && Number.isInteger(old.version) && old.version < CURRENT_VERSION)) {
          const migrationTarget = `${target}.pre-v${CURRENT_VERSION}.bak`;
          let exists = false;
          try { fsImpl.readFileSync(migrationTarget, 'utf8'); exists = true; }
          catch (error) { if (!isMissingFileError(error)) throw error; }
          if (!exists) saveBackup(migrationTarget);
        }
        saveBackup(`${target}.bak`);
      }
      fsImpl.renameSync(temporary, target);
    } catch (error) {
      try { fsImpl.unlinkSync?.(temporary); } catch {}
      if (error instanceof LibraryWriteError) throw error;
      throw new LibraryWriteError(`保存游戏库失败：替换原文件时出错，原文件已保留。${error instanceof Error ? `（${error.message}）` : ""}`, { cause: error, path: target, kind: "replace-failed" });
    }
    // The replacement is on disk and readable, so the library is no longer in
    // the blocked state and must not keep refusing writes.
    blockedError = null;
    return value;
  }

  // Deliberate recovery from a backup. The original file is kept as .bak so an
  // explicit restore is still reversible.
  function restoreFromBackup(document) {
    return writeDocument(document, { force: true });
  }
  function writeLibrary(games) {
    const value = Array.isArray(games) ? games : [];
    writeDocument({ ...readDocument(), games: value });
    return value;
  }
  function backupPayload(documentOrGames, version = null) {
    const document = Array.isArray(documentOrGames)
      ? { ...readDocument(), games: documentOrGames }
      : documentOrGames && typeof documentOrGames === "object"
        ? normalizeLibraryDocument(documentOrGames)
        : readDocument();
    // Plan T02 / DATA-10: a backup that drops collection ordering or the
    // manual play-time adjustment is not a backup. The envelope always carries
    // the full document so it can be restored into a different profile.
    return {
      app: "Gal Launcher",
      version: version ?? document.version ?? CURRENT_VERSION,
      exportedAt: new Date().toISOString(),
      games: document.games,
      bookshelves: document.bookshelves,
      collectionPreferences: document.collectionPreferences
    };
  }
  function libraryStatus() {
    if (blockedError) {
      return { state: "blocked", kind: blockedError.kind, message: blockedError.message, path: blockedError.libraryPath };
    }
    const target = dataPath();
    try {
      fsImpl.readFileSync(target, "utf8");
    } catch (error) {
      if (isMissingFileError(error)) return { state: "empty", path: target };
      return { state: "blocked", kind: "unreadable", message: `无法读取游戏库：${error instanceof Error ? error.message : String(error)}`, path: target };
    }
    try {
      return { state: "ok", path: target, document: readDocument() };
    } catch (error) {
      return {
        state: "blocked",
        kind: error?.kind || "unreadable",
        message: error instanceof Error ? error.message : String(error),
        path: target
      };
    }
  }
  return {
    dataPath,
    readLibrary,
    writeLibrary,
    readDocument,
    writeDocument,
    restoreFromBackup,
    backupPayload,
    libraryStatus,
    get blockedError() { return blockedError; }
  };
}

module.exports = { createLibraryRepository, LibraryReadError, LibraryWriteError, SUPPORTED_VERSION, validateLibraryShape };
