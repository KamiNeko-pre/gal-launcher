const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { createIsoReleaseRetryManager } = require("./iso-release-retry.cjs");

function fakeTimers() {
  let nextId = 0;
  const scheduled = new Map();
  const cleared = [];
  return {
    scheduled,
    cleared,
    setTimeoutImpl(callback, delay) {
      const id = ++nextId;
      scheduled.set(id, { callback, delay });
      return id;
    },
    clearTimeoutImpl(id) {
      cleared.push(id);
      scheduled.delete(id);
    },
    async runNext() {
      const item = scheduled.entries().next().value;
      assert.ok(item, "a retry timer should be scheduled");
      const [id, timer] = item;
      scheduled.delete(id);
      timer.callback();
      await new Promise(resolve => setImmediate(resolve));
    }
  };
}

test("failed lease release is retained and retried until the owned lease is released", async () => {
  const timers = fakeTimers();
  const attempts = [];
  const manager = createIsoReleaseRetryManager({
    releaseImpl: async leaseId => {
      attempts.push(leaseId);
      if (attempts.length === 1) throw new Error("volume is busy");
      return true;
    },
    setTimeoutImpl: timers.setTimeoutImpl,
    clearTimeoutImpl: timers.clearTimeoutImpl,
    retryDelayMs: 1250
  });

  const result = await manager.release("lease-A");

  assert.deepEqual(result, { released: false, retryScheduled: true, error: "volume is busy" });
  assert.deepEqual(manager.pendingLeaseIds(), ["lease-A"]);
  assert.equal(timers.scheduled.size, 1);
  assert.equal([...timers.scheduled.values()][0].delay, 1250);

  await timers.runNext();

  assert.deepEqual(attempts, ["lease-A", "lease-A"]);
  assert.deepEqual(manager.pendingLeaseIds(), []);
  assert.equal(timers.scheduled.size, 0);
});

test("each distinct lease gets one retry and repeated failures replace only the fired timer", async () => {
  const timers = fakeTimers();
  const attemptCounts = new Map();
  const manager = createIsoReleaseRetryManager({
    releaseImpl: async leaseId => {
      const attempts = (attemptCounts.get(leaseId) || 0) + 1;
      attemptCounts.set(leaseId, attempts);
      if (attempts < 3) throw new Error(`busy-${leaseId}-${attempts}`);
      return true;
    },
    setTimeoutImpl: timers.setTimeoutImpl,
    clearTimeoutImpl: timers.clearTimeoutImpl
  });

  await manager.release("lease-A");
  await manager.release("lease-B");
  assert.deepEqual(manager.pendingLeaseIds().sort(), ["lease-A", "lease-B"]);
  assert.equal(timers.scheduled.size, 2, "leases are independent but each has one timer");

  const callsBeforeDuplicate = new Map(attemptCounts);
  const duplicate = await manager.release("lease-A");
  assert.deepEqual(duplicate, { released: false, retryScheduled: true, error: "busy-lease-A-1" });
  assert.deepEqual(attemptCounts, callsBeforeDuplicate, "an already queued lease is not released in parallel");
  assert.equal(timers.scheduled.size, 2);

  await timers.runNext();
  assert.equal(timers.scheduled.size, 2, "one failed retry schedules exactly one successor timer");
  assert.equal(attemptCounts.get("lease-A"), 2);

  await timers.runNext();
  assert.equal(timers.scheduled.size, 2);
  assert.equal(attemptCounts.get("lease-B"), 2);

  await timers.runNext();
  await timers.runNext();
  assert.deepEqual(manager.pendingLeaseIds(), []);
  assert.equal(timers.scheduled.size, 0);
});

test("successful or already-absent leases are not retained for retry", async () => {
  const timers = fakeTimers();
  const calls = [];
  const manager = createIsoReleaseRetryManager({
    releaseImpl: async leaseId => {
      calls.push(leaseId);
      return leaseId === "already-gone" ? false : true;
    },
    setTimeoutImpl: timers.setTimeoutImpl,
    clearTimeoutImpl: timers.clearTimeoutImpl
  });

  assert.deepEqual(await manager.release("released-now"), { released: true, retryScheduled: false });
  assert.deepEqual(await manager.release("already-gone"), { released: false, retryScheduled: false });
  assert.deepEqual(calls, ["released-now", "already-gone"]);
  assert.deepEqual(manager.pendingLeaseIds(), []);
  assert.equal(timers.scheduled.size, 0);
});

test("dispose clears outstanding retry timers and prevents later attempts", async () => {
  const timers = fakeTimers();
  let attempts = 0;
  const manager = createIsoReleaseRetryManager({
    releaseImpl: async () => {
      attempts++;
      throw new Error("busy");
    },
    setTimeoutImpl: timers.setTimeoutImpl,
    clearTimeoutImpl: timers.clearTimeoutImpl
  });

  await manager.release("lease-A");
  await manager.release("lease-B");
  assert.equal(timers.scheduled.size, 2);

  manager.dispose();

  assert.equal(timers.scheduled.size, 0);
  assert.equal(timers.cleared.length, 2);
  assert.deepEqual(manager.pendingLeaseIds(), []);
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(attempts, 2);
});

test("main process routes manual and play-session ISO releases through the retry manager", () => {
  const main = fs.readFileSync(path.join(__dirname, "..", "main.cjs"), "utf8");
  assert.match(main, /createIsoReleaseRetryManager/);
  assert.match(main, /function releaseIsoLease\(/);
  assert.match(main, /ipcMain\.handle\("iso:release",[^\n]*releaseIsoLease/);
  assert.match(main, /if \(current\.isoLeaseId\) void releaseIsoLease\(current\.isoLeaseId/);
});
