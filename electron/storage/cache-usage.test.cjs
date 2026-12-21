const test = require("node:test");
const assert = require("node:assert/strict");
const { createCacheUsageTracker, normalizeFilePath } = require("./cache-usage.cjs");

test("cache usage tracker matches normalized file paths case-insensitively", () => {
  const tracker = createCacheUsageTracker();
  tracker.update(["C:\\Users\\User\\AppData\\cover-candidates\\cover.webp"]);
  assert.equal(tracker.isInUse("c:/users/user/appdata/cover-candidates/cover.webp"), true);
  assert.equal(tracker.isInUse("C:\\Users\\User\\AppData\\cover-candidates\\cover-2.webp"), false);
});

test("cache usage tracker uses exact paths and replaces its active snapshot", () => {
  const tracker = createCacheUsageTracker();
  tracker.update(["C:\\cache\\image.webp"]);
  assert.equal(tracker.isInUse("C:\\cache\\image.webp.bak"), false);
  assert.equal(tracker.update(["C:\\cache\\next.webp"]), 1);
  assert.equal(tracker.isInUse("C:\\cache\\image.webp"), false);
  assert.equal(tracker.isInUse("C:\\cache\\next.webp"), true);
});

test("empty and invalid references do not become in-use cache files", () => {
  const tracker = createCacheUsageTracker();
  assert.equal(normalizeFilePath(""), "");
  assert.equal(tracker.update([null, "", undefined]), 0);
  assert.equal(tracker.isInUse(""), false);
});
