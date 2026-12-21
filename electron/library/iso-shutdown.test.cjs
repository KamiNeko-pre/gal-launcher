const test = require("node:test");
const assert = require("node:assert/strict");
const { releaseIsoLeasesBeforeQuit } = require("./iso-shutdown.cjs");

test("shutdown releases each distinct ISO lease and retries a busy volume", async () => {
  const attempts = [];
  const counts = new Map();
  await releaseIsoLeasesBeforeQuit(["busy", "busy", "free"], {
    releaseImpl: async leaseId => {
      attempts.push(leaseId);
      const count = (counts.get(leaseId) || 0) + 1;
      counts.set(leaseId, count);
      if (leaseId === "busy" && count < 2) throw new Error("volume in use");
      return true;
    },
    waitImpl: async () => {}
  });
  assert.deepEqual(attempts, ["busy", "busy", "free"]);
});

