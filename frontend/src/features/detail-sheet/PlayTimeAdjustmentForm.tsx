import React, { useEffect, useId, useRef, useState } from "react";
import { SlidersHorizontal } from "lucide-react";
import { getLauncherApi, normalizeApiError } from "../../api/client";
import { displayPlaySeconds, hasPlayTimeAdjustment, parseTargetSeconds, splitPlayTimeDisplay } from "../../domain/playTime";
import type { Game } from "../../domain/types";
import { useLibraryStore } from "../../stores/libraryStore";
import { useUiStore } from "../../stores/uiStore";

export interface PlayTimeAdjustmentFormProps {
  game: Game;
  totalSeconds: number;
  isRunning: boolean;
  sessionId?: string;
  monitoringState?: string;
  frozenReason?: string;
}

export function PlayTimeAdjustmentForm({
  game,
  totalSeconds,
  isRunning,
  sessionId,
  monitoringState,
  frozenReason
}: PlayTimeAdjustmentFormProps) {
  const applyAuthoritativeGame = useLibraryStore((s) => s.applyAuthoritativeGame);
  const pushErrorNotice = useUiStore((s) => s.pushErrorNotice);
  const showToast = useUiStore((s) => s.showToast);

  const formId = useId();
  const hoursInputRef = useRef<HTMLInputElement>(null);

  const [open, setOpen] = useState(false);
  const [hours, setHours] = useState("");
  const [minutes, setMinutes] = useState("");
  const [error, setError] = useState("");
  const [saving, setSaving] = useState(false);
  const [forcingEnd, setForcingEnd] = useState(false);

  useEffect(() => {
    setOpen(false);
    setHours("");
    setMinutes("");
    setError("");
  }, [game.id]);

  const adjusted = hasPlayTimeAdjustment(game);
  const showEditor = open && !isRunning;
  const playParts = splitPlayTimeDisplay(totalSeconds);

  function prefill(seconds: number) {
    setHours(String(Math.floor(seconds / 3600)));
    setMinutes(String(Math.floor((seconds % 3600) / 60)));
  }

  async function handleSubmit(event: React.FormEvent) {
    event.preventDefault();
    setError("");
    const target = parseTargetSeconds({ hours, minutes });
    if (target === null || target < 60) {
      setError("请输入有效的非负小时和分钟（至少 1 分钟，分钟需在 0–59 之间）");
      return;
    }
    setSaving(true);
    try {
      const res = await getLauncherApi().session.applyPlayTimeAdjustment({
        gameId: game.id,
        targetSeconds: target
      });
      if (res.ok && res.game) {
        applyAuthoritativeGame(res.game);
        setOpen(false);
        setHours("");
        setMinutes("");
        showToast("已保存手动时长修正");
      } else {
        setError(res.message || "修正未生效，请稍后重试");
      }
    } catch (err) {
      const normalized = normalizeApiError(err, "保存时长修正失败");
      setError(normalized.message);
      pushErrorNotice({
        title: "时长修正保存失败",
        guidance: "原有自动计时记录未被修改，请稍后重试。",
        details: normalized.message,
        actionLabel: "重试保存",
        onRecover: () => handleSubmit(event)
      });
    } finally {
      setSaving(false);
    }
  }

  async function handleQuickDelta(deltaSeconds: number, label: string) {
    setError("");
    const target = Math.max(60, Math.round(totalSeconds) + deltaSeconds);
    setSaving(true);
    try {
      const res = await getLauncherApi().session.applyPlayTimeAdjustment({
        gameId: game.id,
        targetSeconds: target
      });
      if (res.ok && res.game) {
        applyAuthoritativeGame(res.game);
        prefill(displayPlaySeconds(res.game));
        showToast(`已调整时长（${label}）`);
      } else {
        setError(res.message || "修正未生效，请稍后重试");
      }
    } catch (err) {
      const normalized = normalizeApiError(err, "保存时长修正失败");
      setError(normalized.message);
      pushErrorNotice({
        title: "时长修正保存失败",
        guidance: "原有自动计时记录未被修改，请稍后重试。",
        details: normalized.message,
        actionLabel: "重试",
        onRecover: () => handleQuickDelta(deltaSeconds, label)
      });
    } finally {
      setSaving(false);
    }
  }

  async function handleClear() {
    setError("");
    setSaving(true);
    try {
      const res = await getLauncherApi().session.applyPlayTimeAdjustment({
        gameId: game.id,
        clear: true
      });
      if (res.ok && res.game) {
        applyAuthoritativeGame(res.game);
        setHours("");
        setMinutes("");
        setOpen(false);
        showToast("已清除手动修正，恢复自动累计时长");
      } else {
        setError(res.message || "清除未生效，请稍后重试");
      }
    } catch (err) {
      const normalized = normalizeApiError(err, "清除时长修正失败");
      setError(normalized.message);
      pushErrorNotice({
        title: "清除时长修正失败",
        guidance: "请稍后重试。",
        details: normalized.message,
        actionLabel: "重试清除",
        onRecover: () => handleClear()
      });
    } finally {
      setSaving(false);
    }
  }

  async function handleForceEndSession() {
    if (!sessionId || forcingEnd) return;
    const forceEnd = getLauncherApi().session.forceEndSession;
    if (typeof forceEnd !== "function") {
      pushErrorNotice({
        severity: "modal",
        title: "强制结束异常会话不可用",
        guidance: "当前后端接口未提供强制结束异常会话方法，请重启启动器后再试。"
      });
      return;
    }
    setForcingEnd(true);
    try {
      await forceEnd(sessionId);
      showToast("已强制结束异常会话");
    } catch (err) {
      pushErrorNotice({
        severity: "modal",
        title: "强制结束异常会话失败",
        guidance: "请确认异常进程状态后重试。",
        details: normalizeApiError(err).message,
        actionLabel: "重试强制结束",
        onRecover: () => handleForceEndSession()
      });
    } finally {
      setForcingEnd(false);
    }
  }

  return (
    <div className="playtime-hero">
      <div className="playtime-main">
        <strong className="playtime-value" aria-label={`总游玩时长 ${playParts.prefix ?? ""}${playParts.value} ${playParts.unit}`}>
          {playParts.prefix && <span className="playtime-unit">{playParts.prefix}</span>}
          <span className="playtime-num">{playParts.value}</span>
          <span className="playtime-unit">{playParts.unit}</span>
        </strong>
      </div>
      {(adjusted || (!showEditor && !isRunning)) && (
        <div className="playtime-meta-row">
          {adjusted && <small className="playtime-adjusted">含手动修正</small>}
          {!showEditor && !isRunning && (
            <button
              type="button"
              className="playtime-adjust-open"
              aria-label="手动修正时长"
              title="调整或手动修正游玩时长"
              aria-expanded={showEditor}
              aria-controls={formId}
              disabled={saving}
              onClick={() => {
                setOpen(true);
                prefill(totalSeconds);
                window.setTimeout(() => {
                  hoursInputRef.current?.focus();
                  hoursInputRef.current?.select();
                }, 0);
              }}
            >
              <SlidersHorizontal size={11} aria-hidden="true" />
              <span>修正时长</span>
            </button>
          )}
        </div>
      )}
      {monitoringState === "frozen" && (
        <div role="status" className="sheet-hint playtime-frozen-hint" style={{ display: "grid", gap: "6px" }}>
          <span>进程监测中断，计时已暂停{frozenReason ? `（${frozenReason}）` : ""}。</span>
          {sessionId && (
            <button
              type="button"
              className="soft-button"
              disabled={forcingEnd}
              onClick={() => void handleForceEndSession()}
            >
              {forcingEnd ? "正在结束…" : "强制结束异常会话"}
            </button>
          )}
        </div>
      )}
      {showEditor && (
        <div
          id={formId}
          className="playtime-adjust-panel"
          onKeyDown={(e) => {
            if (e.nativeEvent.isComposing) return;
            if (e.key === "Escape") {
              e.preventDefault();
              e.stopPropagation();
              setOpen(false);
              setError("");
            }
          }}
        >
          <div className="playtime-adjust-quick">
            <span className="playtime-adjust-caption">快捷增加</span>
            <div className="playtime-quick-row" role="group" aria-label="快捷调整时长">
              <button
                type="button"
                className="soft-button playtime-chip"
                disabled={saving}
                onClick={() => void handleQuickDelta(1800, "+30m")}
              >
                +30m
              </button>
              <button
                type="button"
                className="soft-button playtime-chip"
                disabled={saving}
                onClick={() => void handleQuickDelta(3600, "+1h")}
              >
                +1h
              </button>
            </div>
          </div>
          <form className="playtime-adjust" onSubmit={(e) => void handleSubmit(e)}>
            <label htmlFor="playtime-adjust-hours">修正为</label>
            <input
              ref={hoursInputRef}
              id="playtime-adjust-hours"
              name="hours"
              type="number"
              inputMode="numeric"
              min={0}
              max={99999}
              value={hours}
              onChange={(e) => setHours(e.target.value)}
              placeholder="时"
              disabled={saving}
            />
            <span>时</span>
            <input
              aria-label="分钟"
              name="minutes"
              type="number"
              inputMode="numeric"
              min={0}
              max={59}
              value={minutes}
              onChange={(e) => setMinutes(e.target.value)}
              placeholder="分"
              disabled={saving}
            />
            <span>分</span>
            <button type="submit" className="soft-button playtime-adjust-save" disabled={saving}>
              {saving ? "保存中…" : "保存"}
            </button>
            <button
              type="button"
              className="soft-button"
              disabled={saving}
              onClick={() => {
                setOpen(false);
                setError("");
              }}
            >
              取消
            </button>
            {adjusted && (
              <button type="button" className="soft-button" disabled={saving} onClick={() => void handleClear()}>
                清除修正
              </button>
            )}
            {error && (
              <em className="playtime-adjust-error" role="alert">
                {error}
              </em>
            )}
          </form>
        </div>
      )}
    </div>
  );
}
