import type { Game } from "./types";

export interface PlayTimeGame {
  totalPlaySeconds?: number;
  playTimeAdjustmentSeconds?: number;
  playTimeAdjustmentUpdatedAt?: string | null;
  currentSessionStartedAt?: string | null;
  currentSessionObservedSeconds?: number;
  currentSessionObservedAt?: string;
  currentSessionMonitoringState?: Game["currentSessionMonitoringState"];
  sessions?: Game["sessions"];
}

export interface PlayTimeTargetInput {
  hours: string | number;
  minutes: string | number;
}

const MAX_ADJUSTMENT_SECONDS = 100 * 365 * 24 * 3600;

/**
 * Parses hour/minute form input into whole seconds.
 * Rejects negative, fractional, or out-of-range inputs with null rather than clamping.
 */
export function parseTargetSeconds({ hours, minutes }: PlayTimeTargetInput): number | null {
  const hourValue = Number(hours);
  const minuteValue = Number(minutes);
  if (!Number.isFinite(hourValue) || !Number.isFinite(minuteValue)) return null;
  if (!Number.isInteger(hourValue) || !Number.isInteger(minuteValue)) return null;
  if (hourValue < 0 || minuteValue < 0 || minuteValue > 59) return null;
  const seconds = hourValue * 3600 + minuteValue * 60;
  if (seconds > MAX_ADJUSTMENT_SECONDS) return null;
  return seconds;
}

/**
 * Signed adjustment needed so `displaySeconds + adjustment === targetSeconds`.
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
 * Active session contribution. Uses backend-observed monotonic seconds when present;
 * otherwise computes elapsed seconds from `currentSessionStartedAt` without negative drift.
 */
export function liveSessionSeconds(game: PlayTimeGame | null | undefined, nowMs = Date.now()): number {
  if (!game?.currentSessionStartedAt) return 0;
  if (typeof game.currentSessionObservedSeconds === "number" && Number.isFinite(game.currentSessionObservedSeconds)) {
    return Math.max(0, game.currentSessionObservedSeconds);
  }
  const startedMs = Date.parse(game.currentSessionStartedAt);
  if (!Number.isFinite(startedMs)) return 0;
  return Math.max(0, Math.round((nowMs - startedMs) / 1000));
}

/**
 * Unified visible total: automatic total + manual correction + in-flight session.
 */
export function displayPlaySeconds(game: PlayTimeGame | null | undefined, nowMs = Date.now()): number {
  const stored = game?.totalPlaySeconds;
  const automatic = typeof stored === "number" && Number.isFinite(stored) && stored > 0 ? stored : 0;
  const rawAdjustment = game?.playTimeAdjustmentSeconds;
  const adjustment = typeof rawAdjustment === "number" && Number.isFinite(rawAdjustment) ? rawAdjustment : 0;
  const live = liveSessionSeconds(game, nowMs);
  return Math.max(0, automatic + adjustment + live);
}

export function hasPlayTimeAdjustment(game?: PlayTimeGame | null): boolean {
  const raw = game?.playTimeAdjustmentSeconds;
  return typeof raw === "number" && Number.isFinite(raw) && raw !== 0;
}

export function adjustmentBlockedReason(game?: PlayTimeGame | null): string {
  if (game?.currentSessionStartedAt) return "running";
  return "";
}

export function formatPlayTime(seconds = 0): string {
  const safe = Number.isFinite(seconds) && seconds > 0 ? seconds : 0;
  if (safe < 60) return safe > 0 ? "不到 1 小时" : "0 小时";
  const hours = safe / 3600;
  if (hours < 10) return `${hours.toFixed(1)} 小时`;
  return `${Math.round(hours)} 小时`;
}

export interface PlayTimeDisplayParts {
  prefix?: string;
  value: string;
  unit: string;
}

export function splitPlayTimeDisplay(seconds = 0): PlayTimeDisplayParts {
  const safe = Number.isFinite(seconds) && seconds > 0 ? seconds : 0;
  if (safe < 60) {
    return safe > 0 ? { prefix: "不到 ", value: "1", unit: "小时" } : { value: "0", unit: "小时" };
  }
  const hours = safe / 3600;
  return {
    value: hours < 10 ? hours.toFixed(1) : String(Math.round(hours)),
    unit: "小时"
  };
}

export function formatExactDuration(seconds = 0): string {
  const safe = Number.isFinite(seconds) && seconds > 0 ? Math.round(seconds) : 0;
  if (safe === 0) return "0分钟";
  if (safe < 60) return `${safe}秒`;
  const totalMinutes = Math.round(safe / 60);
  const hours = Math.floor(totalMinutes / 60);
  const mins = totalMinutes % 60;
  if (hours === 0) return `${mins}分钟`;
  if (mins === 0) return `${hours}小时`;
  return `${hours}小时${mins}分`;
}

/**
 * Recent 14-day play time from real sessions only; manual bookkeeping adjustments
 * must never inflate recent play figures.
 */
export function getRecentTwoWeeksSeconds(game: PlayTimeGame | null | undefined, nowMs = Date.now()): number {
  if (!game) return 0;
  const cutoff = nowMs - 14 * 24 * 60 * 60 * 1000;
  let total = 0;
  for (const session of game.sessions ?? []) {
    const started = Date.parse(session.startedAt);
    if (Number.isFinite(started) && started >= cutoff && Number.isFinite(session.durationSeconds)) {
      total += Math.max(0, session.durationSeconds);
    }
  }
  if (game.currentSessionStartedAt) {
    const started = Date.parse(game.currentSessionStartedAt);
    if (Number.isFinite(started) && started >= cutoff) {
      total += liveSessionSeconds(game, nowMs);
    }
  }
  return total;
}
