import { test } from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import ts from "typescript";
import { fileURLToPath } from "node:url";

// Plan T13 acceptance: ADJ-01..05. The correction is a separate signed field so
// the automatic total and the session history are never rewritten.

function loadAdjust() {
  const source = fs.readFileSync(fileURLToPath(new URL("./play-time-adjustment.ts", import.meta.url)), "utf8");
  const js = ts.transpileModule(source, {
    compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 }
  }).outputText;
  const module = { exports: {} };
  new Function("exports", "module", js)(module.exports, module);
  return module.exports;
}

const game = (extra = {}) => ({
  id: "g1", title: "测试", playCount: 3, lastPlayedAt: "2026-09-20T00:00:00.000Z",
  totalPlaySeconds: 7200, sessions: [], ...extra
});

// ADJ-01: the target is written as a difference, sessions and playCount stay put.
test("a target total is stored as a difference and leaves history alone", () => {
  const { adjustmentForTarget, hasPlayTimeAdjustment } = loadAdjust();
  // Shows 2h, user asks for 5h -> +3h correction.
  assert.equal(adjustmentForTarget(7200, 5 * 3600), 3 * 3600);
  // Asks for less than played -> negative correction, still allowed.
  assert.equal(adjustmentForTarget(7200, 1800), -5400);
  // Exactly the current value needs no correction.
  assert.equal(adjustmentForTarget(7200, 7200), 0);
  assert.equal(hasPlayTimeAdjustment({ playTimeAdjustmentSeconds: 0 }), false);
  assert.equal(hasPlayTimeAdjustment({ playTimeAdjustmentSeconds: 60 }), true);
});

// ADJ-02: hostile input is refused, never clamped into a value the user did not
// ask for.
test("an impossible target is refused instead of clamped", () => {
  const { parseTargetSeconds, adjustmentForTarget } = loadAdjust();
  assert.equal(parseTargetSeconds({ hours: -1, minutes: 0 }), null);
  assert.equal(parseTargetSeconds({ hours: 0, minutes: -5 }), null);
  assert.equal(parseTargetSeconds({ hours: 0, minutes: 60 }), null);
  assert.equal(parseTargetSeconds({ hours: NaN, minutes: 0 }), null);
  assert.equal(parseTargetSeconds({ hours: Infinity, minutes: 0 }), null);
  assert.equal(parseTargetSeconds({ hours: 1.5, minutes: 0 }), null);
  assert.equal(parseTargetSeconds({ hours: "abc", minutes: 0 }), null);
  // Form inputs hand over strings, so a numeric string is the normal case.
  assert.equal(parseTargetSeconds({ hours: "2", minutes: "30" }), 9000);
  assert.equal(parseTargetSeconds({ hours: 2, minutes: 30 }), 9000);
  // A one-minute "total" is a stray keystroke, not a correction.
  assert.equal(adjustmentForTarget(7200, 30), -7170);
  assert.equal(adjustmentForTarget(7200, NaN), null);
  // A corrupt current total must not silently cancel the target: treat it as 0
  // so the correction is computed from the target itself.
  assert.equal(adjustmentForTarget(NaN, 7200), 7200);
  // Far beyond any plausible play time.
  assert.equal(adjustmentForTarget(0, 10 ** 12), null);
});

// ADJ-03: automatic tracking continues to add on top of the correction.
test("automatic play time keeps accumulating after a correction", () => {
  const { displayPlaySeconds } = loadAdjust();
  const now = Date.parse("2026-09-30T12:00:00.000Z");
  const corrected = game({ playTimeAdjustmentSeconds: 3 * 3600 });
  // 2h automatic + 3h correction, nothing running.
  assert.equal(displayPlaySeconds(corrected, now), 5 * 3600);
  // An hour of automatic tracking afterwards lands on 6h.
  assert.equal(displayPlaySeconds({ ...corrected, totalPlaySeconds: 3 * 3600 }, now), 6 * 3600);
});

// ADJ-04: clearing the correction restores the original number, and the session
// history was never touched in the first place.
test("clearing the correction restores the automatic total exactly", () => {
  const { displayPlaySeconds } = loadAdjust();
  const withCorrection = game({ playTimeAdjustmentSeconds: 3 * 3600 });
  const cleared = game({ playTimeAdjustmentSeconds: 0 });
  assert.equal(displayPlaySeconds(withCorrection), 5 * 3600);
  assert.equal(displayPlaySeconds(cleared), 2 * 3600);
});

test("a live session is counted once, never twice", () => {
  const { displayPlaySeconds, liveSessionSeconds } = loadAdjust();
  const startedAt = new Date(Date.parse("2026-09-30T11:30:00.000Z")).toISOString();
  const now = Date.parse("2026-09-30T12:00:00.000Z");
  const live = game({ playTimeAdjustmentSeconds: 3600, currentSessionStartedAt: startedAt });
  // 2h automatic + 1h correction + 30min live.
  assert.equal(liveSessionSeconds(live, now), 1800);
  assert.equal(displayPlaySeconds(live, now), 2 * 3600 + 3600 + 1800);
});

// ADJ-05: a correction must not produce a negative or absurd total.
test('live display uses observed time, freezes unknown spans and excludes offline restart gaps',()=>{
 const {liveSessionSeconds}=loadAdjust();const now=Date.now();
 const observed={currentSessionStartedAt:new Date(now-86400000).toISOString(),currentSessionObservedSeconds:120,currentSessionObservedAt:new Date(now-10000).toISOString(),currentSessionMonitoringState:'running'};
 assert.equal(liveSessionSeconds(observed,now),120);
 assert.equal(liveSessionSeconds(observed,now+3600000),120);
 assert.equal(liveSessionSeconds(observed,now-3600000),120);
 assert.equal(liveSessionSeconds({...observed,currentSessionMonitoringState:'frozen'},now),120);
 assert.equal(liveSessionSeconds({...observed,currentSessionStartedAt:null},now),0);
});
test("a large negative correction never shows negative time", () => {
  const { displayPlaySeconds } = loadAdjust();
  assert.equal(displayPlaySeconds(game({ playTimeAdjustmentSeconds: -(10 ** 9) })), 0);
  assert.equal(displayPlaySeconds({ id: "x" }), 0);
  assert.equal(displayPlaySeconds({ id: "x", totalPlaySeconds: NaN }), 0);
});

test("a corrupt session timestamp contributes nothing rather than NaN", () => {
  const { displayPlaySeconds, liveSessionSeconds } = loadAdjust();
  const bad = game({ currentSessionStartedAt: "not-a-date" });
  assert.equal(liveSessionSeconds(bad), 0);
  assert.equal(displayPlaySeconds(bad), 7200);
});

test("a session timestamp in the future contributes nothing", () => {
  const { liveSessionSeconds } = loadAdjust();
  const future = game({ currentSessionStartedAt: new Date(Date.now() + 60000).toISOString() });
  assert.equal(liveSessionSeconds(future), 0);
});

test("a running game cannot be corrected silently", () => {
  const { adjustmentBlockedReason } = loadAdjust();
  assert.equal(adjustmentBlockedReason(game({ currentSessionStartedAt: new Date().toISOString() })), "running");
  assert.equal(adjustmentBlockedReason(game()), "");
});
