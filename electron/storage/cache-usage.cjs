const path = require("node:path");

function normalizeFilePath(filePath) {
  const value = String(filePath || "").trim();
  if (!value) return "";
  const pathApi = /^[a-z]:[\\/]/i.test(value) || value.startsWith("\\\\") ? path.win32 : path;
  return pathApi.resolve(value).replace(/[\\/]+$/, "").toLocaleLowerCase();
}

function createCacheUsageTracker() {
  let activePaths = new Set();
  return {
    update(filePaths) {
      const next = new Set();
      for (const filePath of Array.isArray(filePaths) ? filePaths : []) {
        const normalized = normalizeFilePath(filePath);
        if (normalized) next.add(normalized);
        if (next.size >= 10000) break;
      }
      activePaths = next;
      return activePaths.size;
    },
    isInUse(filePath) {
      const normalized = normalizeFilePath(filePath);
      return Boolean(normalized && activePaths.has(normalized));
    },
    snapshot() {
      return [...activePaths];
    }
  };
}

module.exports = { createCacheUsageTracker, normalizeFilePath };
