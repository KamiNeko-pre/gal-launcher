const test = require("node:test");
const assert = require("node:assert/strict");
const { applyPlayTimeAdjustment, displaySecondsFor } = require("./play-time-adjustment.cjs");

const NOW = Date.parse("2026-09-30T12:00:00.000Z");
const base = (extra = {}) => ({
  id: "g1",
  title: "测试游戏",
  playCount: 7,
  totalPlaySeconds: 7200,            // 2 hours of automatic tracking
  lastPlayedAt: "2026-09-20T00:00:00.000Z",
  sessions: [{ sessionId: "s1", startedAt: "2026-09-20T00:00:00.000Z", endedAt: "2026-09-20T01:00:00.000Z", durationSeconds: 3600 }],
  currentSessionId: null,
  currentSessionStartedAt: null,
  ...extra
});

// ADJ-01: the target becomes a difference; sessions/playCount/lastPlayedAt stay.
test("a target is stored as a difference and history is untouched", () => {
  const game = base();
  const result = applyPlayTimeAdjustment([game], "g1", 5 * 3600, { nowMs: NOW });
  assert.equal(result.ok, true);
  assert.equal(result.adjustmentSeconds, 3 * 3600);
  assert.equal(result.game.playTimeAdjustmentSeconds, 3 * 3600);
  assert.equal(result.game.playTimeAdjustmentUpdatedAt, new Date(NOW).toISOString());
  // Nothing else may move.
  assert.equal(result.game.totalPlaySeconds, 7200);
  assert.equal(result.game.playCount, 7);
  assert.equal(result.game.lastPlayedAt, "2026-09-20T00:00:00.000Z");
  assert.deepEqual(result.game.sessions, game.sessions);
  // And the user now sees the target.
  assert.equal(displaySecondsFor(result.game, NOW), 5 * 3600);
});

test("a target below the current total produces a negative correction", () => {
  const result = applyPlayTimeAdjustment([base()], "g1", 1800, { nowMs: NOW });
  assert.equal(result.ok, true);
  assert.equal(result.adjustmentSeconds, -5400);
  assert.equal(displaySecondsFor(result.game, NOW), 1800);
});

test("asking for exactly the current total records no correction", () => {
  const result = applyPlayTimeAdjustment([base()], "g1", 7200, { nowMs: NOW });
  assert.equal(result.ok, true);
  assert.equal(result.adjustmentSeconds, 0);
});

// ADJ-02: hostile or impossible input is refused, and nothing is written.
test("an impossible target is refused with a reason", () => {
  const cases = [
    [-3600, "invalid-target"],
    [NaN, "invalid-target"],
    [Infinity, "out-of-range"],
    [10 ** 12, "out-of-range"]
  ];
  for (const [target, reason] of cases) {
    const result = applyPlayTimeAdjustment([base()], "g1", target, { nowMs: NOW });
    assert.equal(result.ok, false, `target ${target} should be refused`);
    assert.equal(result.reason, reason, `target ${target} reason`);
  }
});

test("an unknown game id is refused", () => {
  const result = applyPlayTimeAdjustment([base()], "nope", 3600, { nowMs: NOW });
  assert.equal(result.ok, false);
  assert.equal(result.reason, "not-found");
});

// ADJ-02: a running game cannot be corrected, because the live session would
// keep moving the total away from the requested target.
test("a running game is refused instead of being corrected under a live session", () => {
  const running = base({
    currentSessionId: "live",
    currentSessionStartedAt: new Date(NOW - 30 * 60 * 1000).toISOString()
  });
  const result = applyPlayTimeAdjustment([running], "g1", 10 * 3600, { nowMs: NOW });
  assert.equal(result.ok, false);
  assert.equal(result.reason, "running");
  assert.equal(result.game, undefined, "no game may be returned when refused");
});

// ADJ-03: after a correction, automatic tracking keeps adding on top of it.
test("automatic tracking continues to accumulate after a correction", () => {
  const corrected = applyPlayTimeAdjustment([base()], "g1", 5 * 3600, { nowMs: NOW }).game;
  assert.equal(displaySecondsFor(corrected, NOW), 5 * 3600);
  // Another hour of real play lands on 6 hours, not back on 2.
  const afterMorePlay = { ...corrected, totalPlaySeconds: 3 * 3600 };
  assert.equal(displaySecondsFor(afterMorePlay, NOW), 6 * 3600);
});

// ADJ-04: clearing restores the original number exactly.
test("clearing the correction restores the automatic total", () => {
  const corrected = applyPlayTimeAdjustment([base()], "g1", 5 * 3600, { nowMs: NOW }).game;
  assert.equal(displaySecondsFor(corrected, NOW), 5 * 3600);
  const cleared = applyPlayTimeAdjustment([corrected], "g1", 0, { nowMs: NOW, clear: true });
  assert.equal(cleared.ok, true);
  assert.equal(cleared.cleared, true);
  assert.equal(cleared.game.playTimeAdjustmentSeconds, 0);
  assert.equal(displaySecondsFor(cleared.game, NOW), 7200);
  // Clearing must not touch the automatic total or history either.
  assert.equal(cleared.game.totalPlaySeconds, 7200);
  assert.equal(cleared.game.sessions.length, 1);
  assert.equal(cleared.game.playCount, 7);
});

// The difference must be computed from what the user sees, not from the raw
// stored total, or the live session would be double counted.
test("the difference is computed from the visible total including the live session", () => {
  const running = base({
    playTimeAdjustmentSeconds: 3600,
    currentSessionId: "live",
    currentSessionStartedAt: new Date(NOW - 1800 * 1000).toISOString()
  });
  // Visible = 2h automatic + 1h correction + 30min live = 3.5h.
  assert.equal(displaySecondsFor(running, NOW), 3.5 * 3600);
  // A running game is refused, so verify the arithmetic through the pure helper.
  const target = 5 * 3600;
  assert.equal(target - displaySecondsFor(running, NOW), 1.5 * 3600);
});

test("the result never displays a negative total", () => {
  const result = applyPlayTimeAdjustment([base()], "g1", 7200, { nowMs: NOW });
  assert.equal(result.ok, true);
  // A huge negative adjustment clamps at zero rather than showing -x hours.
  assert.equal(displaySecondsFor({ ...base(), playTimeAdjustmentSeconds: -(10 ** 9) }, NOW), 0);
});

test("a corrupt or future session timestamp contributes nothing", () => {
  assert.equal(displaySecondsFor(base({ currentSessionStartedAt: "not-a-date" }), NOW), 7200);
  assert.equal(displaySecondsFor(base({ currentSessionStartedAt: new Date(NOW + 60000).toISOString() }), NOW), 7200);
  assert.equal(displaySecondsFor({ id: "x" }, NOW), 0);
  assert.equal(displaySecondsFor({ id: "x", totalPlaySeconds: NaN }, NOW), 0);
});
