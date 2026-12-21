import { useEffect, useId, useState } from "react";
import { createPortal } from "react-dom";
import { Sparkles, X } from "lucide-react";
import type { MagpiePresetId, MagpiePresetOption } from "../../domain/types";

export const LAST_MAGPIE_PRESET_STORAGE_KEY = "gal_launcher_last_magpie_preset";

export const FALLBACK_MAGPIE_PRESETS: readonly MagpiePresetOption[] = [
  {
    id: "light",
    label: "轻量",
    target: "轻量超分（自适应画幅）",
    description: "中下负载，适合原生 720p / 较低分辨率 Galgame；随 Magpie 当前缩放模式适配全屏或窗口尺寸",
    recommendation: "建议核显（Iris Xe / Radeon 780M）或入门独显（GTX 1050 / RX 560 及以上）"
  },
  {
    id: "balanced",
    label: "均衡",
    target: "均衡超分（自适应画幅）",
    description: "中等负载，兼顾文字锐度、人物线条与稳定帧率；默认触发全屏缩放，需窗口缩放可按 Alt+Shift+Q 切换",
    recommendation: "建议主流独显（GTX 1660 / RTX 3050 / RX 6600 及以上）"
  },
  {
    id: "quality",
    label: "高清",
    target: "高清超分（自适应画幅）",
    description: "高负载，强化线条与 CG 细节，适合 2K / 4K 高分辨率屏幕；需窗口缩放可按 Alt+Shift+Q 切换",
    recommendation: "建议中高端独显（RTX 3060 / RTX 4060 / RX 6700 XT 及以上）"
  },
  {
    id: "fourK",
    label: "4K",
    target: "极高画质（适合 4K 全屏）",
    description: "很高负载，双路 Anime4K 强化输出，优先保证 4K 全屏画质；长时间运行前请观察显存与帧率",
    recommendation: "建议高性能独显（RTX 4070 / RTX 3080 / RX 7800 XT 及以上）"
  }
];

const VALID_PRESET_IDS: readonly MagpiePresetId[] = ["light", "balanced", "quality", "fourK"];

export function isMagpiePresetId(value: string | null | undefined): value is MagpiePresetId {
  return Boolean(value && (VALID_PRESET_IDS as readonly string[]).includes(value));
}

export function readLastMagpiePreset(): MagpiePresetId | null {
  try {
    const raw = window.localStorage.getItem(LAST_MAGPIE_PRESET_STORAGE_KEY);
    return isMagpiePresetId(raw) ? raw : null;
  } catch (error) {
    console.warn("[magpie] failed to read last Magpie preset from localStorage", error);
    return null;
  }
}

export function rememberLastMagpiePreset(presetId: MagpiePresetId): void {
  try {
    window.localStorage.setItem(LAST_MAGPIE_PRESET_STORAGE_KEY, presetId);
  } catch (error) {
    console.warn("[magpie] failed to persist last Magpie preset to localStorage", error);
  }
}

export function resolveMagpiePresetLabel(
  presetId: MagpiePresetId | undefined,
  presets: readonly MagpiePresetOption[] = FALLBACK_MAGPIE_PRESETS
): string {
  const effectiveId: MagpiePresetId = isMagpiePresetId(presetId) ? presetId : "balanced";
  const matched = presets.find((p) => p.id === effectiveId) ?? FALLBACK_MAGPIE_PRESETS.find((p) => p.id === effectiveId);
  return matched?.label || "均衡";
}

export interface MagpiePresetModalProps {
  open: boolean;
  mode: "enable" | "change";
  gameTitle: string;
  presets: readonly MagpiePresetOption[];
  initialPresetId: MagpiePresetId;
  currentPresetId?: MagpiePresetId;
  lastUsedPresetId?: MagpiePresetId | null;
  saving?: boolean;
  onConfirm: (presetId: MagpiePresetId) => void | Promise<void>;
  onClose: () => void;
}

export function MagpiePresetModal({
  open,
  mode,
  gameTitle,
  presets,
  initialPresetId,
  currentPresetId,
  lastUsedPresetId,
  saving = false,
  onConfirm,
  onClose
}: MagpiePresetModalProps) {
  const titleId = useId();
  const [selected, setSelected] = useState<MagpiePresetId>(initialPresetId);

  useEffect(() => {
    if (open) {
      setSelected(initialPresetId);
    }
  }, [open, initialPresetId]);

  useEffect(() => {
    if (!open) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key !== "Escape" || event.defaultPrevented) return;
      if (saving) {
        event.preventDefault();
        return;
      }
      event.preventDefault();
      event.stopPropagation();
      onClose();
    };
    window.addEventListener("keydown", onKeyDown, true);
    return () => window.removeEventListener("keydown", onKeyDown, true);
  }, [open, saving, onClose]);

  if (!open || typeof document === "undefined") return null;

  const list = presets.length > 0 ? presets : FALLBACK_MAGPIE_PRESETS;

  return createPortal(
    <div
      className="modal-backdrop magpie-preset-backdrop"
      onClick={(event) => {
        if (event.target === event.currentTarget && !saving) {
          onClose();
        }
      }}
    >
      <section
        className="modal magpie-preset-modal"
        role="dialog"
        aria-modal="true"
        aria-labelledby={titleId}
      >
        <div className="modal-header">
          <div className="magpie-preset-head-title">
            <h2 id={titleId}>
              <Sparkles size={17} aria-hidden="true" />
              <span>{mode === "enable" ? "选择超分方案" : "切换超分方案"}</span>
            </h2>
            <p className="magpie-preset-subtitle">
              为「{gameTitle}」指定 Magpie 画质档位，选定后后续启动将直接复用。
            </p>
          </div>
          <button
            type="button"
            className="icon-button"
            aria-label="关闭超分方案弹窗"
            disabled={saving}
            onClick={onClose}
          >
            <X size={18} />
          </button>
        </div>

        <form
          className="magpie-preset-body"
          onSubmit={(event) => {
            event.preventDefault();
            if (!saving) {
              void onConfirm(selected);
            }
          }}
        >
          <fieldset className="magpie-preset-list">
            <legend className="visually-hidden">Magpie 超分画质方案</legend>
            {list.map((preset) => {
              const checked = selected === preset.id;
              const isCurrent = mode === "change" && currentPresetId === preset.id;
              const isLastUsed = mode === "enable" && lastUsedPresetId === preset.id;
              const isRecommended = preset.id === "balanced";
              return (
                <label
                  key={preset.id}
                  className={`magpie-preset-option ${checked ? "is-selected" : ""}`}
                >
                  <input
                    type="radio"
                    name="magpie-preset"
                    value={preset.id}
                    checked={checked}
                    disabled={saving}
                    onChange={() => setSelected(preset.id)}
                  />
                  <span className="magpie-preset-radio" aria-hidden="true" />
                  <span className="magpie-preset-copy">
                    <span className="magpie-preset-title-row">
                      <strong>{preset.label}</strong>
                      <span className="magpie-preset-target">{preset.target}</span>
                      {isCurrent ? (
                        <em className="magpie-preset-badge is-active">当前使用</em>
                      ) : isLastUsed ? (
                        <em className="magpie-preset-badge is-active">上次使用</em>
                      ) : isRecommended ? (
                        <em className="magpie-preset-badge">推荐</em>
                      ) : null}
                    </span>
                    <span className="magpie-preset-desc">{preset.description}</span>
                    {preset.recommendation && (
                      <small className="magpie-preset-rec">{preset.recommendation}</small>
                    )}
                  </span>
                </label>
              );
            })}
          </fieldset>

          <div className="modal-actions magpie-preset-actions">
            <small className="magpie-preset-tip">随时可点击「超分」按钮右侧的 ▾ 切换方案</small>
            <div className="magpie-preset-buttons">
              <button type="button" className="soft-button" disabled={saving} onClick={onClose}>
                取消
              </button>
              <button type="submit" className="play-button" disabled={saving}>
                {saving ? "保存中…" : mode === "enable" ? "启用超分" : "应用方案"}
              </button>
            </div>
          </div>
        </form>
      </section>
    </div>,
    document.body
  );
}
