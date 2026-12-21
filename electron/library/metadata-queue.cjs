const fs = require("node:fs");
const path = require("node:path");
const crypto = require("node:crypto");

const METADATA_QUEUE_VERSION = 1;
const DEFAULT_CONCURRENCY = 2;
const TERMINAL_STATUSES = new Set(["auto-completed", "review", "unmatched", "failed"]);
const ACTIVE_STATUSES = new Set(["pending", "processing"]);

// Each task has exactly one of the six statuses below. `processing` is an
// on-disk lease: a new queue instance turns it back into `pending`, so an
// interrupted lookup can never disappear from the remaining count.
const METADATA_QUEUE_STATUSES = Object.freeze({
  PENDING: "pending",
  PROCESSING: "processing",
  AUTO_COMPLETED: "auto-completed",
  REVIEW: "review",
  UNMATCHED: "unmatched",
  FAILED: "failed"
});

function clone(value) {
  if (value === undefined) return undefined;
  return JSON.parse(JSON.stringify(value));
}

function asIso(value) {
  if (value instanceof Date) return value.toISOString();
  if (typeof value === "number") return new Date(value).toISOString();
  if (typeof value === "string") {
    const time = Date.parse(value);
    if (Number.isFinite(time)) return new Date(time).toISOString();
  }
  return new Date().toISOString();
}

function normaliseNow(now) {
  return () => {
    try { return asIso(typeof now === "function" ? now() : undefined); } catch { return new Date().toISOString(); }
  };
}

function makeId() {
  return typeof crypto.randomUUID === "function"
    ? crypto.randomUUID()
    : `${Date.now().toString(36)}-${Math.random().toString(36).slice(2)}`;
}

function normaliseError(error) {
  if (error && typeof error === "object") {
    return {
      name: String(error.name || "Error"),
      message: String(error.message || error),
      ...(error.code ? { code: String(error.code) } : {})
    };
  }
  return { name: "Error", message: String(error || "未知错误") };
}

function taskIdFor(input) {
  const value = input?.id ?? input?.taskId ?? input?.gameId;
  const id = String(value ?? "").trim();
  if (!id) throw new TypeError("metadata queue item requires gameId or id");
  return id;
}

function payloadFor(input) {
  if (Object.prototype.hasOwnProperty.call(input, "payload")) return clone(input.payload);
  if (Object.prototype.hasOwnProperty.call(input, "game")) return { game: clone(input.game) };
  return {};
}

function emptyState(now) {
  const timestamp = now();
  return {
    version: METADATA_QUEUE_VERSION,
    revision: 0,
    createdAt: timestamp,
    updatedAt: timestamp,
    cancelled: false,
    tasks: []
  };
}

function normaliseStatus(status) {
  if (status === "completed" || status === "applied" || status === "automatic") return "auto-completed";
  if (["auto-completed", "review", "unmatched", "failed", "pending", "processing"].includes(status)) return status;
  return "pending";
}

function normaliseTask(raw, now) {
  const input = raw && typeof raw === "object" ? raw : {};
  const id = taskIdFor(input);
  const statusBeforeRecovery = normaliseStatus(input.status);
  const status = statusBeforeRecovery === "processing" ? "pending" : statusBeforeRecovery;
  const task = {
    id,
    gameId: String(input.gameId ?? id),
    payload: payloadFor(input),
    status,
    attempts: Number.isSafeInteger(input.attempts) && input.attempts >= 0 ? input.attempts : 0,
    createdAt: typeof input.createdAt === "string" ? input.createdAt : now(),
    ...(input.queuedAt ? { queuedAt: String(input.queuedAt) } : {}),
    ...(input.result !== undefined ? { result: clone(input.result) } : {}),
    ...(input.error !== undefined ? { error: normaliseError(input.error) } : {}),
    ...(input.lastAttemptAt ? { lastAttemptAt: String(input.lastAttemptAt) } : {}),
    ...(input.startedAt ? { startedAt: String(input.startedAt) } : {}),
    ...(input.completedAt ? { completedAt: String(input.completedAt) } : {}),
    ...(input.recoveredAt ? { recoveredAt: String(input.recoveredAt) } : {})
  };
  if (input.game !== undefined) task.game = clone(input.game);
  if (statusBeforeRecovery === "processing") {
    task.recoveredAt = now();
    delete task.startedAt;
  }
  return task;
}

function normaliseState(raw, now) {
  const source = raw && typeof raw === "object" ? raw : {};
  const state = {
    version: METADATA_QUEUE_VERSION,
    revision: Number.isSafeInteger(source.revision) && source.revision >= 0 ? source.revision : 0,
    createdAt: typeof source.createdAt === "string" ? source.createdAt : now(),
    updatedAt: typeof source.updatedAt === "string" ? source.updatedAt : now(),
    cancelled: Boolean(source.cancelled),
    tasks: []
  };
  const seen = new Set();
  for (const rawTask of Array.isArray(source.tasks) ? source.tasks : []) {
    let task;
    try { task = normaliseTask(rawTask, now); } catch { continue; }
    if (seen.has(task.id)) continue;
    seen.add(task.id);
    state.tasks.push(task);
  }
  return state;
}

function classifyResult(result) {
  if (!result || typeof result !== "object") throw new Error("invalid result: metadata result must be an object");
  if (result.kind === "apply") return "auto-completed";
  if (result.kind === "review") return "review";
  if (result.kind === "unmatched") return "unmatched";
  throw new Error("invalid result: unsupported metadata result kind");
}

function createMetadataQueue({
  getUserDataPath,
  queuePath,
  fsImpl = fs,
  now,
  concurrency = DEFAULT_CONCURRENCY
} = {}) {
  if (!queuePath && typeof getUserDataPath !== "function") {
    throw new TypeError("getUserDataPath or queuePath is required");
  }
  if (!Number.isSafeInteger(concurrency) || concurrency < 1) {
    throw new TypeError("metadata queue concurrency must be a positive integer");
  }

  const currentTime = normaliseNow(now);
  const activePath = () => {
    const value = queuePath || path.join(getUserDataPath(), "library", "metadata-queue.json");
    if (typeof value !== "string" || !value.trim()) throw new TypeError("metadata queue path must be a non-empty path");
    fsImpl.mkdirSync(path.dirname(value), { recursive: true });
    return value;
  };

  let state;
  let activeRun = null;

  function write() {
    const target = activePath();
    const temporary = `${target}.${process.pid}.${makeId()}.tmp`;
    fsImpl.writeFileSync(temporary, JSON.stringify(state, null, 2), "utf8");
    try {
      fsImpl.renameSync(temporary, target);
    } catch (error) {
      try { fsImpl.unlinkSync(temporary); } catch {}
      throw error;
    }
  }

  function load() {
    const target = activePath();
    let text;
    try {
      text = fsImpl.readFileSync(target, "utf8");
    } catch (error) {
      if (error?.code === "ENOENT") return emptyState(currentTime);
      throw error;
    }
    let raw;
    try { raw = JSON.parse(text); } catch (error) {
      throw new Error(`metadata queue is unreadable: ${error.message}`);
    }
    return normaliseState(raw, currentTime);
  }

  state = load();
  const hadProcessing = state.tasks.some((task) => task.recoveredAt);
  if (hadProcessing) write();

  function touch() {
    state.revision += 1;
    state.updatedAt = currentTime();
    write();
  }

  function find(taskId) {
    const id = String(taskId ?? "");
    return state.tasks.find((task) => task.id === id);
  }

  function summary() {
    const counts = {
      total: state.tasks.length,
      processed: 0,
      autoCompleted: 0,
      review: 0,
      unmatched: 0,
      failed: 0,
      remaining: 0,
      pending: 0,
      processing: 0
    };
    for (const task of state.tasks) {
      if (task.status === "auto-completed") counts.autoCompleted += 1;
      else if (task.status === "review") counts.review += 1;
      else if (task.status === "unmatched") counts.unmatched += 1;
      else if (task.status === "failed") counts.failed += 1;
      else if (task.status === "pending") counts.pending += 1;
      else if (task.status === "processing") counts.processing += 1;
    }
    counts.processed = counts.autoCompleted + counts.review + counts.unmatched + counts.failed;
    counts.remaining = counts.pending + counts.processing;
    return counts;
  }

  function read() {
    return clone({ ...state, tasks: state.tasks });
  }

  function enqueue(items) {
    const values = Array.isArray(items) ? items : [items];
    const existing = new Set(state.tasks.map((task) => task.id));
    const added = [];
    for (const value of values) {
      const input = value && typeof value === "object" ? value : { gameId: value };
      const id = taskIdFor(input);
      if (existing.has(id)) continue;
      existing.add(id);
      const timestamp = currentTime();
      const task = {
        id,
        gameId: String(input.gameId ?? id),
        payload: payloadFor(input),
        status: "pending",
        attempts: 0,
        createdAt: timestamp,
        queuedAt: timestamp
      };
      if (input.game !== undefined) task.game = clone(input.game);
      state.tasks.push(task);
      added.push(clone(task));
    }
    if (added.length) touch();
    return added;
  }

  function markResult(taskId, result) {
    const task = find(taskId);
    if (!task) throw new Error(`metadata queue item not found: ${taskId}`);
    if (TERMINAL_STATUSES.has(task.status) && task.status !== "review") {
      throw new Error(`metadata queue item is already ${task.status}`);
    }
    const status = classifyResult(result);
    task.status = status;
    task.result = clone(result);
    delete task.error;
    delete task.startedAt;
    task.completedAt = currentTime();
    touch();
    return { id: task.id, status: task.status };
  }

  function markFailure(taskId, error) {
    const task = find(taskId);
    if (!task) throw new Error(`metadata queue item not found: ${taskId}`);
    task.status = "failed";
    task.error = normaliseError(error);
    delete task.result;
    delete task.startedAt;
    task.completedAt = currentTime();
    touch();
    return { id: task.id, status: task.status };
  }

  function resolveReview(taskId, result) {
    const task = find(taskId);
    if (!task || task.status !== "review") throw new Error("metadata queue item is not in review");
    if (!result || !["apply", "unmatched"].includes(result.kind)) {
      throw new Error("review must be resolved as apply or unmatched");
    }
    return markResult(taskId, result);
  }

  function retryFailed(taskIds) {
    const allowed = taskIds === undefined ? null : new Set((Array.isArray(taskIds) ? taskIds : [taskIds]).map((id) => String(id)));
    const retried = [];
    for (const task of state.tasks) {
      if (task.status !== "failed" || (allowed && !allowed.has(task.id))) continue;
      task.status = "pending";
      delete task.error;
      delete task.result;
      delete task.startedAt;
      delete task.completedAt;
      retried.push(task.id);
    }
    if (retried.length) touch();
    return retried;
  }

  function cancel() {
    if (!state.cancelled) {
      state.cancelled = true;
      touch();
    }
    return { ...summary(), cancelled: true };
  }

  function resume() {
    if (state.cancelled) {
      state.cancelled = false;
      touch();
    }
    return { ...summary(), cancelled: false };
  }

  function report(onProgress, task) {
    if (typeof onProgress !== "function") return;
    try { onProgress({ ...summary(), cancelled: state.cancelled }, task ? clone(task) : undefined); } catch {}
  }

  function claimNext() {
    if (state.cancelled) return null;
    const task = state.tasks.find((item) => item.status === "pending");
    if (!task) return null;
    task.status = "processing";
    task.attempts += 1;
    task.lastAttemptAt = currentTime();
    task.startedAt = task.lastAttemptAt;
    delete task.error;
    touch();
    return clone(task);
  }

  async function execute(processor, workerOptions) {
    state.cancelled = false;
    touch();
    const worker = async () => {
      while (true) {
        const task = claimNext();
        if (!task) return;
        report(workerOptions.onProgress, task);
        try {
          const result = await processor(task, {
            isCancelled: () => state.cancelled,
            shouldStop: () => state.cancelled
          });
          markResult(task.id, result);
        } catch (error) {
          markFailure(task.id, error);
        }
        report(workerOptions.onProgress, find(task.id));
      }
    };
    await Promise.all(Array.from({ length: workerOptions.concurrency }, () => worker()));
    return { queue: read(), summary: summary(), cancelled: state.cancelled };
  }

  function run(processor, options = {}) {
    if (typeof processor !== "function") throw new TypeError("metadata queue processor is required");
    if (activeRun) return activeRun;
    const workerOptions = {
      concurrency: options.concurrency === undefined ? concurrency : options.concurrency,
      onProgress: options.onProgress
    };
    if (!Number.isSafeInteger(workerOptions.concurrency) || workerOptions.concurrency < 1) {
      throw new TypeError("metadata queue concurrency must be a positive integer");
    }
    activeRun = execute(processor, workerOptions).finally(() => { activeRun = null; });
    return activeRun;
  }

  function waitForIdle() {
    return activeRun
      ? activeRun.then((result) => result)
      : Promise.resolve({ queue: read(), summary: summary(), cancelled: state.cancelled });
  }

  return Object.freeze({
    filePath: activePath,
    read,
    get: (taskId) => clone(find(taskId)),
    summary,
    enqueue,
    run,
    waitForIdle,
    cancel,
    resume,
    retryFailed,
    markResult,
    markFailure,
    resolveReview
  });
}

module.exports = {
  METADATA_QUEUE_VERSION,
  DEFAULT_CONCURRENCY,
  METADATA_QUEUE_STATUSES,
  TERMINAL_STATUSES,
  ACTIVE_STATUSES,
  createMetadataQueue,
  normaliseState,
  normalizeState: normaliseState
};
