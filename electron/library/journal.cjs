const fs = require("node:fs");
const path = require("node:path");

function createSessionJournal({ getUserDataPath, fsImpl = fs } = {}) {
  function filePath() {
    const dir = path.join(getUserDataPath(), "library");
    fsImpl.mkdirSync(dir, { recursive: true });
    return path.join(dir, "play-session-journal.json");
  }
  function read() {
    const result = readDiagnosed();
    if (result.damaged) throw new Error(`游玩日志不可读取，已停止修改并保留原文件：${result.reason}`);
    return result.journal;
  }
  // This file is the only record that can rescue hours of un-finished play time
  // after a crash, so it gets the same protection the library document gets:
  // stage, read back, verify, then replace. A plain overwrite that is cut short
  // leaves unparseable JSON, read() then returns {} and every session in flight
  // is silently discarded on the next launch.
  function write(value) {
    const target = filePath();
    fsImpl.mkdirSync(path.dirname(target), { recursive: true });
    const contents = JSON.stringify(value, null, 2);
    if (typeof fsImpl.renameSync !== "function") {
      fsImpl.writeFileSync(target, contents, "utf8");
      return;
    }
    const temporary = `${target}.${process.pid}.${Date.now()}.tmp`;
    try {
      fsImpl.writeFileSync(temporary, contents, "utf8");
    } catch (error) {
      throw new Error(`游玩日志写入失败：${error instanceof Error ? error.message : String(error)}`);
    }
    let staged = null;
    try {
      staged = fsImpl.readFileSync(temporary, "utf8");
      JSON.parse(staged);
    } catch {
      try { fsImpl.unlinkSync?.(temporary); } catch {}
      throw new Error("游玩日志写入失败：写入内容无法读回，已保留原日志。");
    }
    if (staged !== contents) {
      try { fsImpl.unlinkSync?.(temporary); } catch {}
      throw new Error("游玩日志写入失败：写入内容不完整，已保留原日志。");
    }
    try {
      fsImpl.renameSync(temporary, target);
    } catch (error) {
      try { fsImpl.unlinkSync?.(temporary); } catch {}
      throw new Error(`游玩日志写入失败：替换原文件时出错，原日志已保留。${error instanceof Error ? `（${error.message}）` : ""}`);
    }
  }
  function add(gameId, sessionId, startedAt, startedMs, metadata = {}) {
    const journal = read();
    journal[sessionId] = {
      ...(journal[sessionId] || {}),
      ...metadata,
      gameId,
      sessionId,
      startedAt,
      startedMs
    };
    write(journal);
  }
  function remove(sessionId) {
    const journal = read();
    delete journal[sessionId];
    write(journal);
  }
  function snapshot(sessionId, seconds, metadata = {}) {
    const journal = read();
    if (!journal[sessionId]) return;
    journal[sessionId].snapshotSeconds = seconds;
    Object.assign(journal[sessionId], metadata);
    write(journal);
  }
  // A truncated or otherwise unreadable journal used to be reported as "no
  // sessions", which is indistinguishable from "nothing was playing" and threw
  // away hours of real play time. Callers get told instead.
  function readDiagnosed() {
    const target = filePath();
    let raw;
    try {
      raw = fsImpl.readFileSync(target, "utf8");
    } catch (error) {
      if (error && error.code === "ENOENT") return { journal: {}, damaged: false };
      return { journal: {}, damaged: true, reason: `unreadable: ${error instanceof Error ? error.message : String(error)}` };
    }
    try {
      const parsed = JSON.parse(raw);
      if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) {
        return { journal: {}, damaged: true, reason: "not an object" };
      }
      return { journal: parsed, damaged: false };
    } catch (error) {
      return { journal: {}, damaged: true, reason: `unparseable: ${error instanceof Error ? error.message : String(error)}` };
    }
  }

  return { filePath, read, readDiagnosed, write, add, remove, snapshot };
}

module.exports = { createSessionJournal };
