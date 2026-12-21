const test = require("node:test");
const assert = require("node:assert/strict");
const {
  clearSessionIfCurrent,
  findActiveSessionForGame,
  applyUnknownFreeze,
  elapsedSecondsSince,
  freezeSessionCompletion,
  resumeFromFreeze,
  markSessionStarted,
  mergeAuthoritativePlayState,
  persistCompletedSession,
  persistStartedSession,
  releaseGameLaunch,
  reserveGameLaunch
} = require("./session-state.cjs");

test("marks a play session immediately and increments the launch count", () => {
  const games = [{
    id: "library-shepherd",
    playCount: 6,
    currentSessionId: null,
    currentSessionStartedAt: null,
    lastPlayedAt: null
  }];

  const changed = markSessionStarted(games, {
    gameId: "library-shepherd",
    sessionId: "session-7",
    startedAt: "2026-07-26T01:00:00.000Z"
  });

  assert.equal(changed, true);
  assert.equal(games[0].playCount, 7);
  assert.equal(games[0].currentSessionId, "session-7");
  assert.equal(games[0].currentSessionStartedAt, "2026-07-26T01:00:00.000Z");
  assert.equal(games[0].lastPlayedAt, "2026-07-26T01:00:00.000Z");
});

test("marking the same session again is idempotent", () => {
  const games = [{
    id: "library-shepherd",
    playCount: 7,
    currentSessionId: "session-7",
    currentSessionStartedAt: "2026-07-26T01:00:00.000Z",
    lastPlayedAt: "2026-07-26T01:00:00.000Z"
  }];

  const changed = markSessionStarted(games, {
    gameId: "library-shepherd",
    sessionId: "session-7",
    startedAt: "2026-07-26T01:00:00.000Z"
  });

  assert.equal(changed, false);
  assert.equal(games[0].playCount, 7);
});

test("an older session cannot clear a newer active session", () => {
  const game = {
    currentSessionId: "new-session",
    currentSessionStartedAt: "2026-07-26T02:00:00.000Z"
  };

  assert.equal(clearSessionIfCurrent(game, "old-session"), false);
  assert.equal(game.currentSessionId, "new-session");
  assert.equal(clearSessionIfCurrent(game, "new-session"), true);
  assert.equal(game.currentSessionId, null);
  assert.equal(game.currentSessionStartedAt, null);
});

test("finds an existing active session for the same game", () => {
  const active = [
    { gameId: "other-game", sessionId: "session-1" },
    { gameId: "library-shepherd", sessionId: "session-2" }
  ];

  assert.equal(findActiveSessionForGame(active, "library-shepherd")?.sessionId, "session-2");
  assert.equal(findActiveSessionForGame(active, "missing-game"), null);
});

test("renderer autosave cannot overwrite authoritative play tracking", () => {
  const incoming = [{
    id: "library-shepherd",
    title: "updated title",
    playCount: 6,
    totalPlaySeconds: 100,
    currentSessionId: null,
    currentSessionStartedAt: null,
    sessions: []
  }];
  const persisted = [{
    id: "library-shepherd",
    title: "old title",
    playCount: 7,
    totalPlaySeconds: 200,
    currentSessionId: "session-7",
    currentSessionStartedAt: "2026-07-26T01:00:00.000Z",
    sessions: [{ sessionId: "session-6", durationSeconds: 100 }],
    lastPlayedAt: "2026-07-26T01:00:00.000Z"
  }];

  const merged = mergeAuthoritativePlayState(incoming, persisted);

  assert.equal(merged[0].title, "updated title");
  assert.equal(merged[0].playCount, 7);
  assert.equal(merged[0].totalPlaySeconds, 200);
  assert.equal(merged[0].currentSessionId, "session-7");
  assert.equal(merged[0].currentSessionStartedAt, "2026-07-26T01:00:00.000Z");
  assert.deepEqual(merged[0].sessions, persisted[0].sessions);
  assert.equal(merged[0].lastPlayedAt, "2026-07-26T01:00:00.000Z");
});

test("a pending launch reserves the game before asynchronous launch work", () => {
  const active = [];
  const pending = new Set();
  assert.equal(reserveGameLaunch(active, pending, "library-shepherd"), true);
  assert.equal(reserveGameLaunch(active, pending, "library-shepherd"), false);
  releaseGameLaunch(pending, "library-shepherd");
  assert.equal(reserveGameLaunch(active, pending, "library-shepherd"), true);
});

test("an active session cannot be reserved for another launch", () => {
  const active = [{ gameId: "library-shepherd", sessionId: "session-1" }];
  assert.equal(reserveGameLaunch(active, new Set(), "library-shepherd"), false);
});

test("completed session data is written before its recovery journal is removed", () => {
  const calls = [];
  persistCompletedSession({
    games: [{ id: "library-shepherd" }],
    sessionId: "session-1",
    writeLibrary: () => calls.push("library"),
    removeJournal: () => calls.push("journal")
  });
  assert.deepEqual(calls, ["library", "journal"]);
});

test("a failed library write keeps the recovery journal intact", () => {
  let journalRemoved = false;
  assert.throws(() => persistCompletedSession({
    games: [],
    sessionId: "session-1",
    writeLibrary: () => { throw new Error("disk full"); },
    removeJournal: () => { journalRemoved = true; }
  }), /disk full/);
  assert.equal(journalRemoved, false);
});

test("a journal cleanup failure does not repeat an already persisted session", () => {
  assert.doesNotThrow(() => persistCompletedSession({
    games: [],
    sessionId: "session-1",
    writeLibrary: () => {},
    removeJournal: () => { throw new Error("journal locked"); }
  }));
});

test("completion time is frozen across persistence retries", () => {
  const session = { startedMs: 1_000 };
  const first = freezeSessionCompletion(session, { nowMs: 11_000 });
  const retry = freezeSessionCompletion(session, { nowMs: 71_000 });
  assert.deepEqual(first, retry);
  assert.equal(retry.durationSeconds, 10);
  assert.equal(retry.endedMs, 11_000);
});

// TIME-05: a wall-clock correction or sleep/resume must not produce a negative
// or wildly inflated play time, so the duration comes from a monotonic clock.
const ms = (seconds) => BigInt(Math.round(seconds * 1e9));

test("duration comes from the monotonic clock, not the wall clock", () => {
  const session = {
    startedMs: 1_000,
    startedHrMs: ms(0)
  };
  // Wall clock jumped backwards by an hour, the monotonic clock advanced 60s.
  const completion = freezeSessionCompletion(session, {
    nowMs: 1_000 - 3_600_000,
    nowHrMs: ms(60)
  });
  assert.equal(completion.durationSeconds, 60);
  assert.ok(completion.durationSeconds > 0);
});

test("a monotonic session never reports negative time when the wall clock moves back", () => {
  const session = { startedMs: 10_000, startedHrMs: ms(0) };
  const completion = freezeSessionCompletion(session, {
    nowMs: 5_000,
    nowHrMs: ms(2)
  });
  assert.equal(completion.durationSeconds, 2);
  assert.ok(completion.durationSeconds >= 0);
});

test("a recovered session without a monotonic anchor falls back to the journal clock", () => {
  const session = { startedMs: 1_000 };
  const completion = freezeSessionCompletion(session, { nowMs: 91_000 });
  assert.equal(completion.durationSeconds, 90);
});

test("elapsedSecondsSince clamps nonsense and rejects non-finite anchors", () => {
  assert.equal(elapsedSecondsSince(ms(0), ms(60)), 60);
  assert.equal(elapsedSecondsSince(ms(2), ms(0)), 0);
  assert.equal(elapsedSecondsSince(undefined, ms(60)), 0);
  assert.equal(elapsedSecondsSince(ms(60), undefined), 0);
  assert.equal(elapsedSecondsSince(ms(0), ms(0.4)), 0);
});

// PROC-10: an unreadable process table must not let time run forever.
test("a frozen session only bills time up to the last evidence", () => {
  const session = { startedMs: 0, startedHrMs: ms(0) };
  applyUnknownFreeze(session, { nowMs: 60_000, nowHrMs: ms(60) });
  assert.equal(session.state, "frozen");

  // Wall clock keeps running (the user is still playing) but the freeze holds.
  const completion = freezeSessionCompletion(session, { nowMs: 600_000, nowHrMs: ms(600) });
  assert.equal(completion.durationSeconds, 60, "only the evidenced 60s may be billed");
  assert.equal(completion.monitorInterrupted, true);
  assert.equal(completion.endedMs, 60_000);
});

test("resuming after a freeze does not bill the unobserved gap", () => {
  const session = { startedMs: 0, startedHrMs: ms(0) };
  applyUnknownFreeze(session, { nowMs: 60_000, nowHrMs: ms(60) });
  // The process table comes back 300s later; that gap has no evidence.
  resumeFromFreeze(session, { nowMs: 360_000, nowHrMs: ms(360) });
  assert.equal(session.state, "running");
  assert.equal(session.lastUnknownGapSeconds, 300);
  assert.equal(session.unknownStreak, 0);
  // 420s elapsed minus the 300s blind gap leaves 60s before plus 60s after.
  const completion = freezeSessionCompletion(session, { nowMs: 420_000, nowHrMs: ms(420) });
  assert.equal(completion.durationSeconds, 120, "both evidenced spans count, the gap does not");
  assert.equal(completion.monitorInterrupted, true);
});

test("repeated freezes accumulate their gaps instead of double counting", () => {
  const session = { startedMs: 0, startedHrMs: ms(0) };
  applyUnknownFreeze(session, { nowMs: 60_000, nowHrMs: ms(60) });
  resumeFromFreeze(session, { nowMs: 160_000, nowHrMs: ms(160) });
  applyUnknownFreeze(session, { nowMs: 200_000, nowHrMs: ms(200) });
  resumeFromFreeze(session, { nowMs: 260_000, nowHrMs: ms(260) });
  // Gaps of 100s (60->160) and 60s (200->260) inside a 300s span leave 140s.
  const completion = freezeSessionCompletion(session, { nowMs: 300_000, nowHrMs: ms(300) });
  assert.equal(completion.durationSeconds, 140);
  assert.equal(session.unobservedSeconds, 160);
});

test("repeated unknown checks count the streak but freeze only once", () => {
  const session = { startedMs: 0, startedHrMs: ms(0) };
  applyUnknownFreeze(session, { nowMs: 60_000, nowHrMs: ms(60) });
  const firstBoundary = session.frozenAtMs;
  applyUnknownFreeze(session, { nowMs: 90_000, nowHrMs: ms(90) });
  assert.equal(session.frozenAtMs, firstBoundary, "the boundary must not slide forward");
});

test("resuming a session that was never frozen is a no-op", () => {
  const session = { startedMs: 0, startedHrMs: ms(0) };
  assert.equal(resumeFromFreeze(session, { nowMs: 10_000 }), "running");
  assert.equal(session.lastUnknownGapSeconds, undefined);
});
test('freeze gaps use the monotonic clock even if wall time jumps',()=>{
 const session={startedMs:0,startedHrMs:ms(0),accruedSecondsAtStart:7200};
 applyUnknownFreeze(session,{nowMs:10000,nowHrMs:ms(10)});
 resumeFromFreeze(session,{nowMs:3610000,nowHrMs:ms(20)});
 assert.equal(session.unobservedSeconds,10);
 assert.equal(freezeSessionCompletion(session,{nowMs:3620000,nowHrMs:ms(30)}).durationSeconds,7220);
});

test("a normal session is unaffected by the freeze helpers", () => {
  const session = { startedMs: 0, startedHrMs: ms(0) };
  const completion = freezeSessionCompletion(session, { nowMs: 120_000, nowHrMs: ms(120) });
  assert.equal(completion.durationSeconds, 120);
  assert.equal(completion.monitorInterrupted, false);
});

test("completion is idempotent even when the retry sees a different monotonic reading", () => {
  const session = { startedMs: 1_000, startedHrMs: ms(0) };
  const first = freezeSessionCompletion(session, { nowMs: 31_000, nowHrMs: ms(30) });
  const retry = freezeSessionCompletion(session, { nowMs: 999_000, nowHrMs: ms(600) });
  assert.deepEqual(first, retry);
  assert.equal(retry.durationSeconds, 30);
});

test("failed initial session persistence removes the newly created journal", () => {
  const calls = [];
  assert.throws(() => persistStartedSession({
    games: [{ id: "g1" }],
    gameId: "g1",
    sessionId: "s1",
    startedAt: "2026-01-01T00:00:00.000Z",
    startedMs: 1,
    baselinePids: [],
    hadJournal: false,
    addJournal: () => calls.push("add"),
    writeLibrary: () => { calls.push("write"); throw new Error("disk full"); },
    removeJournal: () => calls.push("remove")
  }), /disk full/);
  assert.deepEqual(calls, ["add", "write", "remove"]);
});

test("failed resumed-session persistence preserves its existing recovery journal", () => {
  let removed = false;
  assert.throws(() => persistStartedSession({
    games: [{ id: "g1" }],
    gameId: "g1",
    sessionId: "s1",
    startedAt: "2026-01-01T00:00:00.000Z",
    startedMs: 1,
    baselinePids: [20],
    hadJournal: true,
    addJournal: () => {},
    writeLibrary: () => { throw new Error("disk full"); },
    removeJournal: () => { removed = true; }
  }), /disk full/);
  assert.equal(removed, false);
});

test("session journal retains target directory and PIDs for elevated games and shortcuts", () => {
  let metadata;
  persistStartedSession({
    games: [{ id: 'g1' }], gameId: 'g1', sessionId: 's1', startedAt: '2026-01-01T00:00:00Z', startedMs: 1,
    baselinePids: [10], trackedPids: [20], monitorRoot: 'E:\\real-game', hadJournal: false,
    addJournal: (_game, _session, _started, _ms, data) => { metadata = data; },
    writeLibrary: () => {}, removeJournal: () => {},
  });
  assert.deepEqual(metadata, { baselinePids: [10], trackedPids: [20], monitorRoot: 'E:\\real-game' });
});
