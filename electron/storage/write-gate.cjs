function createWriteGate() {
  let paused = false;
  let activeWriters = 0;
  let drainedResolve = null;
  const blockedWriters = [];

  async function withWrite(operation) {
    while (paused) await new Promise(resolve => blockedWriters.push(resolve));
    activeWriters += 1;
    try {
      return await operation();
    } finally {
      activeWriters -= 1;
      if (paused && activeWriters === 0 && drainedResolve) {
        const resolve = drainedResolve;
        drainedResolve = null;
        resolve();
      }
    }
  }

  async function pause() {
    if (paused) throw new Error("cache writes are already paused");
    paused = true;
    if (activeWriters > 0) await new Promise(resolve => { drainedResolve = resolve; });

    let resumed = false;
    return () => {
      if (resumed) return;
      resumed = true;
      paused = false;
      for (const resolve of blockedWriters.splice(0)) resolve();
    };
  }

  return Object.freeze({ withWrite, pause });
}

module.exports = { createWriteGate };
