const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");

const { createMetadataQueue } = require("./metadata-queue.cjs");

function makeTempDir() {
  return fs.mkdtempSync(path.join(os.tmpdir(), "gal-metadata-queue-"));
}

function cleanup(t, root) {
  t.after(() => fs.rmSync(root, { recursive: true, force: true }));
}

test("persists an idempotent queue and keeps the summary categories disjoint", (t) => {
  const root = makeTempDir();
  cleanup(t, root);
  const queue = createMetadataQueue({ getUserDataPath: () => root });

  const added = queue.enqueue([
    { gameId: "g1", game: { title: "作品一" } },
    { gameId: "g2", game: { title: "作品二" } },
    { gameId: "g1", game: { title: "重复项" } }
  ]);

  assert.equal(added.length, 2);
  assert.equal(fs.existsSync(queue.filePath()), true);
  assert.deepEqual(queue.summary(), {
    total: 2,
    processed: 0,
    autoCompleted: 0,
    review: 0,
    unmatched: 0,
    failed: 0,
    remaining: 2,
    pending: 2,
    processing: 0
  });
  assert.equal(queue.get("g1").payload.game.title, "作品一");
});

test("processes each item independently and accounts for every terminal outcome", async (t) => {
  const root = makeTempDir();
  cleanup(t, root);
  const queue = createMetadataQueue({ getUserDataPath: () => root, concurrency: 2 });
  queue.enqueue(["auto", "review", "miss", "failure"].map((gameId) => ({ gameId })));

  const seen = [];
  const result = await queue.run(async (task) => {
    seen.push(task.gameId);
    if (task.gameId === "review") return { kind: "review", candidates: [{ sourceId: "r1" }] };
    if (task.gameId === "miss") return { kind: "unmatched", confidence: 0.2 };
    if (task.gameId === "failure") throw new Error("provider unavailable");
    return { kind: "apply", metadata: { title: "自动完成" } };
  });

  assert.deepEqual(seen.sort(), ["auto", "failure", "miss", "review"]);
  assert.deepEqual(result.summary, {
    total: 4,
    processed: 4,
    autoCompleted: 1,
    review: 1,
    unmatched: 1,
    failed: 1,
    remaining: 0,
    pending: 0,
    processing: 0
  });
  assert.equal(queue.get("failure").status, "failed");
  assert.match(queue.get("failure").error.message, /provider unavailable/);
  assert.equal(queue.get("auto").result.kind, "apply");
});

test("retryFailed returns failed items to the pending queue and retries only those items", async (t) => {
  const root = makeTempDir();
  cleanup(t, root);
  const queue = createMetadataQueue({ getUserDataPath: () => root });
  queue.enqueue([{ gameId: "ok" }, { gameId: "retry" }]);
  let attempts = 0;
  await queue.run(async (task) => {
    if (task.gameId === "retry" && attempts++ === 0) throw new Error("temporary outage");
    return { kind: "apply", metadata: {} };
  });

  assert.equal(queue.summary().failed, 1);
  assert.deepEqual(queue.retryFailed(), ["retry"]);
  assert.deepEqual(queue.summary(), {
    total: 2,
    processed: 1,
    autoCompleted: 1,
    review: 0,
    unmatched: 0,
    failed: 0,
    remaining: 1,
    pending: 1,
    processing: 0
  });
  await queue.run(async (task) => ({ kind: "apply", metadata: { title: task.gameId } }));
  assert.equal(queue.summary().failed, 0);
  assert.equal(queue.summary().autoCompleted, 2);
  assert.equal(queue.get("retry").attempts, 2);
});

test("cancelling stops remaining work while retaining it for a later run", async (t) => {
  const root = makeTempDir();
  cleanup(t, root);
  const queue = createMetadataQueue({ getUserDataPath: () => root, concurrency: 1 });
  queue.enqueue(["first", "second", "third"].map((gameId) => ({ gameId })));
  let releaseFirst;
  const firstStarted = new Promise((resolve) => { releaseFirst = resolve; });
  const firstSeen = new Promise((resolve) => {
    queue.run(async (task) => {
      resolve(task.gameId);
      await firstStarted;
      return { kind: "apply", metadata: {} };
    });
  });
  assert.equal(await firstSeen, "first");
  queue.cancel();
  releaseFirst();
  const stopped = await queue.waitForIdle();

  assert.equal(stopped.summary.autoCompleted, 1);
  assert.equal(stopped.summary.pending, 2);
  assert.equal(stopped.cancelled, true);
  assert.deepEqual(queue.read().tasks.filter((task) => task.status === "pending").map((task) => task.gameId), ["second", "third"]);

  const reopened = createMetadataQueue({ getUserDataPath: () => root, concurrency: 1 });
  assert.equal(reopened.get("first").status, "auto-completed");
  assert.equal(reopened.summary().pending, 2);
  await reopened.run(async () => ({ kind: "unmatched", confidence: 0 }));
  assert.equal(reopened.summary().remaining, 0);
  assert.equal(reopened.read().cancelled, false);
});

test("recovers a processing item as pending after a restart", (t) => {
  const root = makeTempDir();
  cleanup(t, root);
  const first = createMetadataQueue({ getUserDataPath: () => root });
  first.enqueue([{ gameId: "crashed", payload: { title: "作品" } }]);
  const raw = JSON.parse(fs.readFileSync(first.filePath(), "utf8"));
  raw.tasks[0].status = "processing";
  raw.tasks[0].startedAt = "2026-09-16T00:00:00.000Z";
  fs.writeFileSync(first.filePath(), JSON.stringify(raw), "utf8");

  const restarted = createMetadataQueue({ getUserDataPath: () => root });
  assert.equal(restarted.get("crashed").status, "pending");
  assert.equal(restarted.get("crashed").recoveredAt !== undefined, true);
  assert.equal(restarted.summary().remaining, 1);
  assert.equal(restarted.summary().processing, 0);
});

test("resolves a review without re-queueing the same candidate batch", (t) => {
  const root = makeTempDir();
  cleanup(t, root);
  const queue = createMetadataQueue({ getUserDataPath: () => root });
  queue.enqueue([{ gameId: "review" }]);
  queue.markResult("review", { kind: "review", candidates: [{ sourceId: "a" }, { sourceId: "b" }] });

  assert.equal(queue.summary().review, 1);
  assert.deepEqual(queue.resolveReview("review", { kind: "apply", metadata: { title: "选中作品" } }), {
    id: "review",
    status: "auto-completed"
  });
  assert.equal(queue.summary().autoCompleted, 1);
  assert.equal(queue.get("review").result.metadata.title, "选中作品");
  assert.throws(() => queue.resolveReview("review", { kind: "unmatched" }), /review/i);
});

test("an invalid processor result becomes an item failure without stopping its siblings", async (t) => {
  const root = makeTempDir();
  cleanup(t, root);
  const queue = createMetadataQueue({ getUserDataPath: () => root });
  queue.enqueue([{ gameId: "bad" }, { gameId: "good" }]);
  await queue.run(async (task) => task.gameId === "bad" ? { kind: "unexpected" } : { kind: "unmatched" });

  assert.equal(queue.get("bad").status, "failed");
  assert.match(queue.get("bad").error.message, /invalid result/i);
  assert.equal(queue.get("good").status, "unmatched");
});
