const DEFAULT_ATTEMPTS = 4;
const DEFAULT_WAIT_MS = 500;

async function releaseIsoLeasesBeforeQuit(leaseIds, {
  releaseImpl,
  waitImpl = delay => new Promise(resolve => setTimeout(resolve, delay)),
  attempts = DEFAULT_ATTEMPTS,
  waitMs = DEFAULT_WAIT_MS
} = {}) {
  if (typeof releaseImpl !== "function") throw new TypeError("releaseImpl is required");
  const uniqueIds = [...new Set((Array.isArray(leaseIds) ? leaseIds : [leaseIds]).map(value => String(value || "").trim()).filter(Boolean))];
  for (const leaseId of uniqueIds) {
    for (let attempt = 0; attempt < attempts; attempt += 1) {
      try {
        const released = await releaseImpl(leaseId);
        if (released === true || released === false) break;
      } catch {
        if (attempt + 1 >= attempts) break;
        await waitImpl(waitMs);
      }
    }
  }
}

module.exports = { releaseIsoLeasesBeforeQuit, DEFAULT_ATTEMPTS, DEFAULT_WAIT_MS };

