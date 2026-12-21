async function cleanCacheWithPausedWrites({ writeGate, limitBytes, saveLimit, cleanToLimit }) {
  if (!Number.isSafeInteger(limitBytes) || limitBytes < 0) throw new Error("缓存容量上限无效");
  if (!writeGate || typeof writeGate.pause !== "function") throw new TypeError("cache write gate is required");
  if (typeof saveLimit !== "function" || typeof cleanToLimit !== "function") {
    throw new TypeError("cache maintenance callbacks are required");
  }

  const resumeWrites = await writeGate.pause();
  try {
    await saveLimit(limitBytes);
    return await cleanToLimit(limitBytes);
  } finally {
    resumeWrites();
  }
}

function createCacheMaintenance({ writeGate } = {}) {
  if (!writeGate || typeof writeGate.pause !== "function") throw new TypeError("cache write gate is required");
  let queue = Promise.resolve();

  function serialize(operation) {
    const result = queue.then(operation);
    queue = result.catch(() => {});
    return result;
  }

  function runPaused(operation) {
    if (typeof operation !== "function") throw new TypeError("cache maintenance operation is required");
    return serialize(async () => {
      const resumeWrites = await writeGate.pause();
      try {
        return await operation();
      } finally {
        resumeWrites();
      }
    });
  }

  return Object.freeze({
    clean({ limitBytes, saveLimit, cleanToLimit }) {
      return serialize(() => cleanCacheWithPausedWrites({ writeGate, limitBytes, saveLimit, cleanToLimit }));
    },
    enforceAfterWrite({ getLimitBytes, getTotalBytes, cleanToLimit }) {
      if (typeof getLimitBytes !== "function" || typeof getTotalBytes !== "function" || typeof cleanToLimit !== "function") {
        throw new TypeError("cache limit enforcement callbacks are required");
      }
      return serialize(async () => {
        const limitBytes = getLimitBytes();
        if (!Number.isSafeInteger(limitBytes) || limitBytes < 0) throw new Error("缓存容量上限无效");
        if (getTotalBytes() <= limitBytes) return null;
        return cleanCacheWithPausedWrites({
          writeGate,
          limitBytes,
          saveLimit: async () => {},
          cleanToLimit
        });
      });
    },
    runExclusive(operation) {
      if (typeof operation !== "function") throw new TypeError("cache maintenance operation is required");
      return serialize(operation);
    },
    runPaused
  });
}

module.exports = { cleanCacheWithPausedWrites, createCacheMaintenance };
