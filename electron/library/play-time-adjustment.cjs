/**
 * Plan T13 / ADJ-01..05: applying a manual play-time correction.
 *
 * The correction is computed here, in the main process, from the value the user
 * actually sees. The renderer sends a target; it must not compute the delta,
 * because a stale render snapshot would produce the wrong offset and the plan
 * explicitly forbids the renderer from rewriting timing.
 *
 * `totalPlaySeconds`, `playCount`, `lastPlayedAt` and `sessions` are never
 * touched: the correction lives in its own field so clearing it restores the
 * original number and automatic tracking keeps accumulating on top.
 */
const MAX_ADJUSTMENT_SECONDS = 100 * 365 * 24 * 3600;
const MIN_TARGET_SECONDS = 0;

function displaySecondsFor(game, nowMs) {
  const stored = game?.totalPlaySeconds;
  const automatic = typeof stored === "number" && Number.isFinite(stored) && stored > 0 ? stored : 0;
  const raw = game?.playTimeAdjustmentSeconds;
  const adjustment = typeof raw === "number" && Number.isFinite(raw) ? raw : 0;
  let live = 0;
  if (game?.currentSessionStartedAt) {
    const startedMs = new Date(game.currentSessionStartedAt).getTime();
    if (Number.isFinite(startedMs)) live = Math.max(0, Math.round((nowMs - startedMs) / 1000));
  }
  return Math.max(0, automatic + adjustment + live);
}

/**
 * @returns {{ok: true, game: object, adjustmentSeconds: number, cleared: boolean}
 *          |{ok: false, reason: string}}
 */
function applyPlayTimeAdjustment(games, gameId, targetSeconds, options = {}) {
  const nowMs = options.nowMs ?? Date.now();
  const list = Array.isArray(games) ? games : [];
  const game = list.find(item => item?.id === gameId);
  if (!game) return { ok: false, reason: "not-found" };

  // ADJ-02: a live session would keep adding on top of a target the user can no
  // longer predict, so this is refused with a reason instead of applied.
  if (game.currentSessionStartedAt) {
    const startedMs = new Date(game.currentSessionStartedAt).getTime();
    if (Number.isFinite(startedMs)) return { ok: false, reason: "running" };
  }

  // Clearing is an explicit action, not a target of zero: setting the total to
  // zero would be a different and destructive request. It is checked before the
  // target range because the caller deliberately sends no target at all.
  if (options.clear) {
    const cleared = { ...game, playTimeAdjustmentSeconds: 0, playTimeAdjustmentUpdatedAt: new Date(nowMs).toISOString() };
    return {
      ok: true,
      game: cleared,
      adjustmentSeconds: 0,
      cleared: true
    };
  }

  // Infinity is out of range rather than merely invalid: the user asked for
  // something too large, which is a different message from a typo.
  const target = Number(targetSeconds);
  if (target === Infinity || target > MAX_ADJUSTMENT_SECONDS) return { ok: false, reason: "out-of-range" };
  if (!Number.isFinite(target) || target < 0) return { ok: false, reason: "invalid-target" };
  const current = displaySecondsFor({ ...game, playTimeAdjustmentSeconds: 0 }, nowMs);
  const adjustment = target - current;
  if (!Number.isFinite(adjustment) || Math.abs(adjustment) > MAX_ADJUSTMENT_SECONDS) {
    return { ok: false, reason: "out-of-range" };
  }
  return {
    ok: true,
    game: {
      ...game,
      playTimeAdjustmentSeconds: adjustment,
      playTimeAdjustmentUpdatedAt: new Date(nowMs).toISOString()
    },
    adjustmentSeconds: adjustment,
    cleared: false
  };
}

module.exports = { applyPlayTimeAdjustment, displaySecondsFor, MAX_ADJUSTMENT_SECONDS, MIN_TARGET_SECONDS };
