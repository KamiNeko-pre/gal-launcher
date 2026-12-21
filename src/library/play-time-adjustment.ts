/**
 * Plan T13 / ADJ-01..05: manual play-time correction.
 *
 * The rule the plan is explicit about: `totalPlaySeconds` keeps its existing
 * meaning as the automatic total. A correction is a separate signed field, and
 * what the user sees is automatic + adjustment + the in-flight session. The
 * correction is never baked into the automatic total, so clearing it restores
 * the original number and automatic tracking keeps accumulating on top.
 */

// A target has to be a real, reachable duration. Anything else is refused
// rather than clamped, so the user is never left with a value they did not ask
// for (ADJ-02).
/** The only fields the correction rules need, so this module stays free of a
 * dependency on the whole Game type. */
export interface PlayTimeGame {
  totalPlaySeconds?: number;
  playTimeAdjustmentSeconds?: number;
  playTimeAdjustmentUpdatedAt?: string | null;
  currentSessionStartedAt?: string | null;
  currentSessionObservedSeconds?: number;
  currentSessionObservedAt?: string;
  currentSessionMonitoringState?: 'running' | 'frozen' | 'untracked';
}

const MAX_ADJUSTMENT_SECONDS = 100 * 365 * 24 * 3600; // 100 years

export interface PlayTimeTargetInput {
  hours: string | number;
  minutes: string | number;
}

/**
 * Parses the hour/minute inputs from the correction form.
 * Returns null when the target is not usable; callers must keep the stored
 * value untouched in that case.
 */
export function parseTargetSeconds({ hours, minutes }: PlayTimeTargetInput): number | null {
  const hourValue = Number(hours);
  const minuteValue = Number(minutes);
  if (!Number.isFinite(hourValue) || !Number.isFinite(minuteValue)) return null;
  // Reject rather than round a fractional hour into a surprising number.
  if (!Number.isInteger(hourValue) || !Number.isInteger(minuteValue)) return null;
  if (hourValue < 0 || minuteValue < 0) return null;
  if (minuteValue > 59) return null;
  const seconds = hourValue * 3600 + minuteValue * 60;
  if (seconds > MAX_ADJUSTMENT_SECONDS) return null;
  return seconds;
}

/**
 * The correction needed to make the game show `targetSeconds` as its total.
 *
 * `displaySeconds` must be what the user currently sees (automatic + the
 * running session), otherwise setting "2 hours" while a session is live would
 * make the total drift as the session continues.
 */
export function adjustmentForTarget(displaySeconds: number, targetSeconds: number): number | null {
  const current = Number.isFinite(displaySeconds) && displaySeconds > 0 ? displaySeconds : 0;
  const target = Number.isFinite(targetSeconds) && targetSeconds >= 0 ? targetSeconds : null;
  if (target === null) return null;
  const adjustment = target - current;
  if (Math.abs(adjustment) > MAX_ADJUSTMENT_SECONDS) return null;
  return adjustment;
}

/**
 * What every surface must show. Kept in one place because the plan requires the
 * detail sheet, the collection list and every theme to agree (ADJ-04).
 */
export function displayPlaySeconds(game: PlayTimeGame | null | undefined, nowMs = Date.now()): number {
  const stored = game?.totalPlaySeconds;
  const automatic = typeof stored === "number" && Number.isFinite(stored) && stored > 0 ? stored : 0;
  const raw = game?.playTimeAdjustmentSeconds;
  const adjustment = typeof raw === "number" && Number.isFinite(raw) ? raw : 0;
  const live = liveSessionSeconds(game, nowMs);
  return Math.max(0, automatic + adjustment + live);
}

export function liveSessionSeconds(game: PlayTimeGame | null | undefined, nowMs = Date.now()): number {
  if (!game?.currentSessionStartedAt) return 0;
  if (Number.isFinite(game.currentSessionObservedSeconds)) {
    const observed = Math.max(0, game.currentSessionObservedSeconds!);
    // The main process owns elapsed time and measures it with a monotonic clock.
    // Extrapolating with Date.now here would reintroduce clock jumps and count
    // periods in which process observation has stopped.
    return observed;
  }
  const startedMs = new Date(game.currentSessionStartedAt).getTime();
  if (!Number.isFinite(startedMs)) return 0;
  return Math.max(0, Math.round((nowMs - startedMs) / 1000));
}

/** ADJ-01/ADJ-05: has a correction ever been applied? */
export function hasPlayTimeAdjustment(game?: PlayTimeGame | null): boolean {
  const raw = game?.playTimeAdjustmentSeconds;
  return typeof raw === "number" && Number.isFinite(raw) && raw !== 0;
}

/**
 * ADJ-02: a game that is running right now must not be corrected silently,
 * because the live session would keep adding on top of a target the user can
 * no longer predict. The caller shows this reason instead of applying.
 */
export function adjustmentBlockedReason(game?: PlayTimeGame | null): string {
  if (game?.currentSessionStartedAt) return "running";
  if (hasPlayTimeAdjustment(game)) return "";
  return "";
}
