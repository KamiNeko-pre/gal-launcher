function markSessionStarted(games, { gameId, sessionId, startedAt }) {
  if (!Array.isArray(games) || !gameId || !sessionId || !startedAt) return false;
  const game = games.find((item) => item?.id === gameId);
  if (!game) return false;

  const sameSession = game.currentSessionId === sessionId;
  const changed =
    !sameSession ||
    game.currentSessionStartedAt !== startedAt ||
    game.lastPlayedAt !== startedAt;
  if (!changed) return false;

  if (!sameSession) {
    game.playCount = (Number.isFinite(game.playCount) ? game.playCount : 0) + 1;
  }
  game.currentSessionId = sessionId;
  game.currentSessionStartedAt = startedAt;
  game.lastPlayedAt = startedAt;
  return true;
}

function clearSessionIfCurrent(game, sessionId) {
  if (!game || game.currentSessionId !== sessionId) return false;
  game.currentSessionId = null;
  game.currentSessionStartedAt = null;
  return true;
}

function findActiveSessionForGame(sessions, gameId) {
  if (!sessions || !gameId) return null;
  for (const session of sessions) {
    if (session?.gameId === gameId) return session;
  }
  return null;
}

function reserveGameLaunch(activeSessions, pendingGameIds, gameId) {
  if (!gameId || !pendingGameIds || pendingGameIds.has(gameId)) return false;
  if (findActiveSessionForGame(activeSessions, gameId)) return false;
  pendingGameIds.add(gameId);
  return true;
}

function releaseGameLaunch(pendingGameIds, gameId) {
  pendingGameIds?.delete(gameId);
}

function persistCompletedSession({ games, sessionId, writeLibrary, removeJournal }) {
  writeLibrary(games);
  try {
    removeJournal(sessionId);
  } catch {
    // The library already contains the completed session. A stale journal is
    // harmless and will be pruned during the next startup normalization.
  }
}

// Plan T04: elapsed time must come from a monotonic clock. Wall-clock
// Date.now() jumps when the system clock is corrected or resumes from sleep,
// which produced negative and wildly inflated play times.
// process.hrtime.bigint() returns a BigInt, which Number.isFinite always
// rejects, so monotonic readings are validated by type.
function isMonotonic(value) {
  if (typeof value === "bigint") return value >= 0n;
  return Number.isFinite(value);
}

function elapsedSecondsSince(startedHrMs, endedHrMs) {
  if (!isMonotonic(startedHrMs) || !isMonotonic(endedHrMs)) return 0;
  // Subtract before converting: absolute BigInt uptime readings can exceed
  // Number's precise integer range. hrtime is nanoseconds, not milliseconds.
  const nanoseconds = typeof startedHrMs === 'bigint' && typeof endedHrMs === 'bigint'
    ? Number(endedHrMs - startedHrMs)
    : Number(endedHrMs) - Number(startedHrMs);
  if (!Number.isFinite(nanoseconds)) return 0;
  return Math.max(0, Math.round(nanoseconds / 1e9));
}

// Plan T04 / PROC-10: when the process table stays unreadable the session must
// not keep accumulating time forever. Playback is frozen at the last moment we
// had evidence, and the caller is expected to surface "monitoring interrupted"
// and offer the user a way to confirm or end it.
function applyUnknownFreeze(session, options = {}) {
  if (session.state === "frozen") return session.state;
  const now = options.nowHrMs ?? process.hrtime.bigint();
  const nowMs = options.nowMs ?? Date.now();
  session.state = "frozen";
  session.frozenHrMs = now;
  session.frozenAtMs = nowMs;
  session.stateUpdatedAt = new Date(nowMs).toISOString();
  session.unknownStreak = (session.unknownStreak ?? 0) + 1;
  return session.state;
}

function resumeFromFreeze(session, options = {}) {
  if (session.state !== "frozen") return session.state ?? "running";
  // Only the evidenced span is ever billed. Time spent while the process table
  // was unreadable is recorded and subtracted, so a later completion never
  // invents the gap and never double-counts the evidenced parts either.
  const frozenMs = session.frozenAtMs ?? Date.now();
  const resumedMs = options.nowMs ?? Date.now();
  const resumedHr = options.nowHrMs ?? process.hrtime.bigint();
  const gapSeconds = isMonotonic(session.frozenHrMs) && isMonotonic(resumedHr)
    ? elapsedSecondsSince(session.frozenHrMs, resumedHr)
    : Math.max(0, Math.round((resumedMs - frozenMs) / 1000));
  session.unobservedSeconds = (session.unobservedSeconds ?? 0) + gapSeconds;
  session.state = "running";
  session.stateUpdatedAt = new Date(resumedMs).toISOString();
  session.unknownStreak = 0;
  session.lastUnknownGapSeconds = gapSeconds;
  delete session.frozenHrMs;
  delete session.frozenAtMs;
  return session.state;
}

// Only time up to the last evidence may be billed; the caller passes the end
// boundary so a frozen session cannot inflate its own duration.
function freezeSessionCompletion(session, options = {}) {
  if (session.completion) return session.completion;
  const endedMs = options.nowMs ?? Date.now();
  const endBoundaryMs = session.state === "frozen" && Number.isFinite(session.frozenAtMs)
    ? session.frozenAtMs
    : endedMs;
  const endHrMs = options.nowHrMs ?? process.hrtime.bigint();
  // isMonotonic, not Number.isFinite: the boundary is a bigint when the caller
  // supplied a monotonic reading, and Number.isFinite rejects every bigint.
  const endHrBoundary = session.state === "frozen" && isMonotonic(session.frozenHrMs)
    ? session.frozenHrMs
    : endHrMs;
  // Fall back to the wall clock only when no monotonic anchor exists (a
  // recovered session whose process restarted).
  const rawSeconds = isMonotonic(session.startedHrMs) && isMonotonic(endHrBoundary)
    ? elapsedSecondsSince(session.startedHrMs, endHrBoundary)
    : Math.max(0, Math.round((endBoundaryMs - session.startedMs) / 1000));
  // Time while the process table was unreadable is never billed.
  const durationSeconds = Math.max(0, rawSeconds - (session.unobservedSeconds ?? 0)) + (session.accruedSecondsAtStart ?? 0);
  session.completion = {
    endedMs: endBoundaryMs,
    endedAt: new Date(endBoundaryMs).toISOString(),
    durationSeconds,
    monitorInterrupted: session.state === "frozen" || (session.unobservedSeconds ?? 0) > 0
  };
  return session.completion;
}

function persistStartedSession({
  games,
  gameId,
  sessionId,
  startedAt,
  startedMs,
  baselinePids,
  trackedPids,
  trackedIdentities,
  monitorRoot,
  snapshotSeconds,
  hadJournal,
  addJournal,
  writeLibrary,
  removeJournal
}) {
  addJournal(gameId, sessionId, startedAt, startedMs, {
    baselinePids,
    ...(trackedPids ? { trackedPids } : {}),
    ...(trackedIdentities ? { trackedIdentities } : {}),
    ...(monitorRoot ? { monitorRoot } : {}),
    ...(Number.isFinite(snapshotSeconds) ? { snapshotSeconds, snapshotClock: "monotonic-v1", snapshotAt: new Date().toISOString() } : {}),
  });
  try {
    if (!Array.isArray(games) || !games.some((game) => game?.id === gameId)) {
      throw new Error("游戏不在资料库中，无法开始统计游玩时长");
    }
    if (markSessionStarted(games, { gameId, sessionId, startedAt })) {
      writeLibrary(games);
    }
  } catch (error) {
    if (!hadJournal) {
      try { removeJournal(sessionId); } catch {}
    }
    throw error;
  }
}

function mergeAuthoritativePlayState(incomingGames, persistedGames) {
  if (!Array.isArray(incomingGames)) return [];
  const persistedById = new Map(
    (Array.isArray(persistedGames) ? persistedGames : [])
      .filter((game) => game?.id)
      .map((game) => [game.id, game])
  );

  return incomingGames.map((incoming) => {
    const persisted = persistedById.get(incoming?.id);
    if (!persisted) return incoming;
    return {
      ...incoming,
      playCount: persisted.playCount ?? incoming.playCount,
      totalPlaySeconds: persisted.totalPlaySeconds ?? incoming.totalPlaySeconds,
      currentSessionId: persisted.currentSessionId ?? null,
      currentSessionStartedAt: persisted.currentSessionStartedAt ?? null,
      sessions: Array.isArray(persisted.sessions)
        ? persisted.sessions
        : (Array.isArray(incoming.sessions) ? incoming.sessions : []),
      lastPlayedAt: persisted.lastPlayedAt ?? incoming.lastPlayedAt ?? null,
      playTimeAdjustmentSeconds: persisted.playTimeAdjustmentSeconds ?? 0,
      playTimeAdjustmentUpdatedAt: persisted.playTimeAdjustmentUpdatedAt
    };
  });
}

module.exports = {
  applyUnknownFreeze,
  clearSessionIfCurrent,
  elapsedSecondsSince,
  findActiveSessionForGame,
  freezeSessionCompletion,
  markSessionStarted,
  mergeAuthoritativePlayState,
  persistCompletedSession,
  persistStartedSession,
  releaseGameLaunch,
  reserveGameLaunch,
  resumeFromFreeze
};
