import React, { useEffect, useRef, useState } from "react";
import { Crosshair, Maximize2, Minimize2, RotateCcw } from "lucide-react";
import { normalizeApiError } from "../../api/client";
import { heroMediaUrl } from "../../domain/mediaUrl";
import type { Game, HeroFitMode } from "../../domain/types";
import { useLibraryStore } from "../../stores/libraryStore";
import { useUiStore } from "../../stores/uiStore";
import { clampHeroFocal } from "../../themes/useNaturalAspectRatio";

interface HeroFramingPanelProps {
  game: Game;
}

export function HeroFramingPanel({ game }: HeroFramingPanelProps) {
  const patchGame = useLibraryStore((s) => s.patchGame);
  const showToast = useUiStore((s) => s.showToast);
  const pushErrorNotice = useUiStore((s) => s.pushErrorNotice);

  const sourcePath = game.backgroundPath || game.coverPath || "";
  const previewSrc = heroMediaUrl(sourcePath);

  const savedFit: HeroFitMode = game.heroFit === "cover" ? "cover" : "contain";
  const savedX = clampHeroFocal(game.heroFocalX, 50);
  const savedY = clampHeroFocal(game.heroFocalY, 50);

  const [fitMode, setFitMode] = useState<HeroFitMode>(savedFit);
  const [focalX, setFocalX] = useState<number>(savedX);
  const [focalY, setFocalY] = useState<number>(savedY);
  const [saving, setSaving] = useState(false);
  const [dragging, setDragging] = useState(false);
  const [previewFailed, setPreviewFailed] = useState(false);

  const stageRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    setFitMode(savedFit);
    setFocalX(savedX);
    setFocalY(savedY);
  }, [game.id, savedFit, savedX, savedY]);

  useEffect(() => {
    setPreviewFailed(false);
  }, [game.id, previewSrc]);

  if (!previewSrc) return null;

  const isDirty = fitMode !== savedFit || focalX !== savedX || focalY !== savedY;

  function updateFocalFromClientPoint(clientX: number, clientY: number) {
    const el = stageRef.current;
    if (!el) return;
    const rect = el.getBoundingClientRect();
    if (rect.width <= 0 || rect.height <= 0) return;
    const nextX = clampHeroFocal(((clientX - rect.left) / rect.width) * 100, 50);
    const nextY = clampHeroFocal(((clientY - rect.top) / rect.height) * 100, 50);
    setFocalX(nextX);
    setFocalY(nextY);
  }

  async function persistFraming(nextFit: HeroFitMode, nextX: number, nextY: number, toastMsg: string) {
    setSaving(true);
    try {
      await patchGame(game.id, {
        mode: "manual",
        heroFit: nextFit,
        heroFocalX: clampHeroFocal(nextX, 50),
        heroFocalY: clampHeroFocal(nextY, 50)
      });
      showToast(toastMsg);
    } catch (err) {
      setFitMode(savedFit);
      pushErrorNotice({
        severity: "modal",
        title: "保存主图构图失败",
        guidance: "原有构图设置未丢失，已恢复当前模式，请稍后重试。",
        details: normalizeApiError(err).message,
        actionLabel: "重试保存",
        onRecover: () => persistFraming(nextFit, nextX, nextY, toastMsg)
      });
    } finally {
      setSaving(false);
    }
  }

  function handleSelectMode(nextMode: HeroFitMode) {
    setFitMode(nextMode);
    if (nextMode === "contain" && savedFit === "cover") {
      void persistFraming("contain", 50, 50, "已恢复当前主图完整展示（不裁剪）");
    }
  }

  function handleStagePointerDown(e: React.PointerEvent<HTMLDivElement>) {
    e.preventDefault();
    setDragging(true);
    if (typeof e.currentTarget.setPointerCapture === "function") {
      try {
        e.currentTarget.setPointerCapture(e.pointerId);
      } catch (err) {
        console.debug("[hero-framing] setPointerCapture skipped", err);
      }
    }
    updateFocalFromClientPoint(e.clientX, e.clientY);
  }

  function handleStagePointerMove(e: React.PointerEvent<HTMLDivElement>) {
    if (!dragging) return;
    updateFocalFromClientPoint(e.clientX, e.clientY);
  }

  function handleStagePointerUp(e: React.PointerEvent<HTMLDivElement>) {
    if (!dragging) return;
    setDragging(false);
    if (typeof e.currentTarget.releasePointerCapture === "function") {
      try {
        e.currentTarget.releasePointerCapture(e.pointerId);
      } catch (err) {
        console.debug("[hero-framing] releasePointerCapture skipped", err);
      }
    }
  }

  function handleStageKeyDown(e: React.KeyboardEvent<HTMLDivElement>) {
    const step = e.shiftKey ? 10 : 5;
    if (e.key === "ArrowLeft") {
      e.preventDefault();
      setFocalX((x) => clampHeroFocal(x - step, 50));
    } else if (e.key === "ArrowRight") {
      e.preventDefault();
      setFocalX((x) => clampHeroFocal(x + step, 50));
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      setFocalY((y) => clampHeroFocal(y - step, 50));
    } else if (e.key === "ArrowDown") {
      e.preventDefault();
      setFocalY((y) => clampHeroFocal(y + step, 50));
    }
  }

  return (
    <div className="hero-framing-panel" role="region" aria-label="当前主图构图与焦点调整">
      <div className="hero-framing-bar">
        <div className="hero-framing-title">
          <Crosshair size={15} aria-hidden="true" />
          <strong>当前主图构图</strong>
          <span>
            {fitMode === "cover"
              ? `铺满 16:9 画框 · 焦点 ${Math.round(focalX)}% × ${Math.round(focalY)}%`
              : "完整展示（默认，不裁剪）"}
          </span>
        </div>
        <div className="hero-framing-seg" role="group" aria-label="主图展示模式">
          <button
            type="button"
            className={fitMode === "contain" ? "active" : undefined}
            aria-pressed={fitMode === "contain"}
            disabled={saving}
            onClick={() => handleSelectMode("contain")}
          >
            <Minimize2 size={13} aria-hidden="true" />
            完整展示
          </button>
          <button
            type="button"
            className={fitMode === "cover" ? "active" : undefined}
            aria-pressed={fitMode === "cover"}
            disabled={saving}
            onClick={() => handleSelectMode("cover")}
          >
            <Maximize2 size={13} aria-hidden="true" />
            铺满画框
          </button>
        </div>
      </div>

      {fitMode === "cover" && (
        <div className="hero-framing-editor">
          <div
            ref={stageRef}
            className={`hero-framing-stage ${dragging ? "is-dragging" : ""}`}
            role="slider"
            tabIndex={0}
            aria-label="拖动或点击设置铺满焦点位置"
            aria-valuemin={0}
            aria-valuemax={100}
            aria-valuenow={Math.round(focalX)}
            aria-valuetext={`水平 ${Math.round(focalX)}%，垂直 ${Math.round(focalY)}%`}
            onPointerDown={handleStagePointerDown}
            onPointerMove={handleStagePointerMove}
            onPointerUp={handleStagePointerUp}
            onPointerCancel={handleStagePointerUp}
            onKeyDown={handleStageKeyDown}
          >
            {previewFailed ? (
              <div
                className="hero-framing-broken"
                role="alert"
                style={{
                  position: "absolute",
                  inset: 0,
                  display: "flex",
                  flexDirection: "column",
                  alignItems: "center",
                  justifyContent: "center",
                  gap: 6,
                  padding: 12,
                  textAlign: "center",
                  fontSize: 12,
                  opacity: 0.9
                }}
              >
                <strong>预览图加载失败</strong>
                <span>当前主图无法读取或已损坏，请在上方重新搜索或选择/拖入本地图片。</span>
              </div>
            ) : (
              <>
                <img
                  src={previewSrc}
                  alt="当前主图构图预览"
                  draggable={false}
                  style={{ objectFit: "cover", objectPosition: `${focalX}% ${focalY}%` }}
                  onError={() => setPreviewFailed(true)}
                />
                <span
                  className="hero-framing-reticle"
                  aria-hidden="true"
                  style={{ left: `${focalX}%`, top: `${focalY}%` }}
                />
              </>
            )}
          </div>

          <div className="hero-framing-controls">
            <p className="hero-framing-hint">
              点击或拖动左侧 16:9 画面指定人物焦点（适合 3840×1240 等超宽条幅裁掉多余空白，不切角色）。
            </p>
            <div className="hero-framing-presets" role="group" aria-label="快捷焦点预设">
              <button type="button" className="soft-button" onClick={() => { setFocalX(20); setFocalY(50); }}>
                偏左
              </button>
              <button type="button" className="soft-button" onClick={() => { setFocalX(50); setFocalY(50); }}>
                居中
              </button>
              <button type="button" className="soft-button" onClick={() => { setFocalX(80); setFocalY(50); }}>
                偏右
              </button>
              <button type="button" className="soft-button" onClick={() => setFocalY(22)}>
                偏上防切头
              </button>
            </div>
            <div className="hero-framing-actions">
              <button
                type="button"
                className="soft-button primary"
                disabled={saving || !isDirty}
                onClick={() => void persistFraming("cover", focalX, focalY, "已保存主图铺满与焦点构图")}
              >
                {saving ? "保存中…" : isDirty ? "保存构图" : "已是当前构图"}
              </button>
              <button
                type="button"
                className="soft-button"
                disabled={saving || (focalX === 50 && focalY === 50)}
                onClick={() => {
                  setFocalX(50);
                  setFocalY(50);
                }}
              >
                <RotateCcw size={13} aria-hidden="true" />
                重置居中
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
