const DEFAULT_RETRY_DELAY_MS = 15000;

function errorMessage(error) {
  if (error instanceof Error && error.message) return error.message;
  return String(error || "ISO 卸载失败");
}

function createIsoReleaseRetryManager({
  releaseImpl,
  setTimeoutImpl = setTimeout,
  clearTimeoutImpl = clearTimeout,
  retryDelayMs = DEFAULT_RETRY_DELAY_MS
} = {}) {
  if (typeof releaseImpl !== "function") {
    throw new TypeError("releaseImpl must be a function");
  }
  if (typeof setTimeoutImpl !== "function" || typeof clearTimeoutImpl !== "function") {
    throw new TypeError("timer implementations must be functions");
  }
  if (!Number.isFinite(retryDelayMs) || retryDelayMs < 0) {
    throw new TypeError("retryDelayMs must be a non-negative finite number");
  }

  const pending = new Map();
  let disposed = false;

  function clearRetryTimer(entry) {
    if (!entry.timerPending) return;
    entry.timerPending = false;
    const timer = entry.timer;
    entry.timer = undefined;
    try { clearTimeoutImpl(timer); } catch { /* A completed timer needs no further cleanup. */ }
  }

  function scheduleRetry(leaseId, entry) {
    if (disposed || pending.get(leaseId) !== entry || entry.timerPending) return entry.timerPending;

    let firedSynchronously = false;
    try {
      const timer = setTimeoutImpl(() => {
        firedSynchronously = true;
        if (disposed || pending.get(leaseId) !== entry) return;
        entry.timerPending = false;
        entry.timer = undefined;
        // attempt() converts release errors to a result, so the timer callback
        // cannot create an unhandled rejection.
        void attempt(leaseId, entry).catch(() => {});
      }, retryDelayMs);
      if (!firedSynchronously) {
        entry.timer = timer;
        entry.timerPending = true;
      }
      return !firedSynchronously;
    } catch (error) {
      entry.lastError = errorMessage(error);
      return false;
    }
  }

  async function attempt(leaseId, entry) {
    if (disposed || pending.get(leaseId) !== entry) {
      return { released: false, retryScheduled: false };
    }
    if (entry.inFlight) return entry.inFlight;

    const operation = (async () => {
      try {
        const released = await releaseImpl(leaseId);
        clearRetryTimer(entry);
        if (pending.get(leaseId) === entry) pending.delete(leaseId);
        return { released: released === true, retryScheduled: false };
      } catch (error) {
        entry.lastError = errorMessage(error);
        const retryScheduled = scheduleRetry(leaseId, entry);
        return {
          released: false,
          retryScheduled,
          error: entry.lastError
        };
      }
    })();

    entry.inFlight = operation;
    try {
      return await operation;
    } finally {
      if (entry.inFlight === operation) entry.inFlight = null;
    }
  }

  async function release(leaseIdValue) {
    const leaseId = String(leaseIdValue || "");
    if (!leaseId || disposed) return { released: false, retryScheduled: false };

    let entry = pending.get(leaseId);
    if (entry?.timerPending) {
      return {
        released: false,
        retryScheduled: true,
        ...(entry.lastError ? { error: entry.lastError } : {})
      };
    }
    if (!entry) {
      entry = { timer: undefined, timerPending: false, inFlight: null, lastError: null };
      pending.set(leaseId, entry);
    }
    return attempt(leaseId, entry);
  }

  function pendingLeaseIds() {
    return [...pending.keys()];
  }

  function dispose() {
    if (disposed) return;
    disposed = true;
    for (const entry of pending.values()) clearRetryTimer(entry);
    pending.clear();
  }

  return { release, pendingLeaseIds, dispose };
}

module.exports = { createIsoReleaseRetryManager, DEFAULT_RETRY_DELAY_MS };
