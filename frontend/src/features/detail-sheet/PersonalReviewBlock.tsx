import React, { useEffect, useId, useRef, useState } from "react";
import { PenLine } from "lucide-react";
import { normalizeApiError } from "../../api/client";
import { parseRatingInput } from "../../domain/gameUtils";
import type { Game } from "../../domain/types";
import { useLibraryStore } from "../../stores/libraryStore";
import { useUiStore } from "../../stores/uiStore";

export interface PersonalReviewBlockProps {
  game: Game;
}

export function PersonalReviewBlock({ game }: PersonalReviewBlockProps) {
  const patchGame = useLibraryStore((s) => s.patchGame);
  const pushErrorNotice = useUiStore((s) => s.pushErrorNotice);
  const showToast = useUiStore((s) => s.showToast);

  const ratingInputId = useId();
  const noteInputId = useId();
  const errorId = useId();
  const ratingInputRef = useRef<HTMLInputElement>(null);

  const currentRating =
    typeof game.rating === "number" && Number.isFinite(game.rating) && game.rating > 0
      ? Math.round(Math.min(10, game.rating) * 10) / 10
      : 0;
  const currentNote = (game.ratingNote || "").trim();

  const [editing, setEditing] = useState(false);
  const [ratingText, setRatingText] = useState(currentRating > 0 ? String(currentRating) : "");
  const [noteText, setNoteText] = useState(game.ratingNote || "");
  const [error, setError] = useState("");
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    setEditing(false);
    setRatingText(currentRating > 0 ? String(currentRating) : "");
    setNoteText(game.ratingNote || "");
    setError("");
  }, [game.id]);

  useEffect(() => {
    if (!editing) {
      setRatingText(currentRating > 0 ? String(currentRating) : "");
      setNoteText(game.ratingNote || "");
      setError("");
    }
  }, [editing, currentRating, game.ratingNote]);

  function openEditor() {
    setRatingText(currentRating > 0 ? String(currentRating) : "");
    setNoteText(game.ratingNote || "");
    setError("");
    setEditing(true);
    window.setTimeout(() => {
      ratingInputRef.current?.focus();
      ratingInputRef.current?.select();
    }, 0);
  }

  function cancelEdit() {
    setEditing(false);
    setError("");
  }

  async function saveValues(nextRating: number, nextNote: string, cleared = false) {
    setSaving(true);
    try {
      await patchGame(game.id, {
        mode: "manual",
        rating: nextRating,
        ratingNote: nextNote
      });
      setEditing(false);
      setError("");
      if (cleared) {
        showToast("已清空个人评分与评语");
      } else if (nextRating > 0 && nextNote) {
        showToast(`已保存评分 ${nextRating.toFixed(1)} 与评语`);
      } else if (nextRating > 0) {
        showToast(`已保存个人评分 ${nextRating.toFixed(1)}`);
      } else if (nextNote) {
        showToast("已保存个人评语");
      } else {
        showToast("已清空个人评分与评语");
      }
    } catch (err) {
      pushErrorNotice({
        title: "保存个人评分失败",
        guidance: "请稍后重试。",
        details: normalizeApiError(err).message,
        actionLabel: "重试保存",
        onRecover: () => saveValues(nextRating, nextNote, cleared)
      });
    } finally {
      setSaving(false);
    }
  }

  async function handleSubmit(event?: React.FormEvent) {
    event?.preventDefault();
    const parsed = parseRatingInput(ratingText);
    if (parsed === null) {
      setError("请输入 0–10 之间的评分（如 8.5），留空表示未评分");
      ratingInputRef.current?.focus();
      return;
    }
    const trimmedNote = noteText.trim();
    if (parsed === currentRating && trimmedNote === currentNote) {
      setEditing(false);
      setError("");
      return;
    }
    await saveValues(parsed, trimmedNote);
  }

  async function handleClear() {
    setRatingText("");
    setNoteText("");
    setError("");
    await saveValues(0, "", true);
  }

  function handleFormKeyDown(event: React.KeyboardEvent<HTMLFormElement>) {
    if (event.nativeEvent.isComposing) return;
    if (event.key === "Escape") {
      event.preventDefault();
      event.stopPropagation();
      cancelEdit();
    }
  }

  const hasContent = currentRating > 0 || Boolean(currentNote);

  return (
    <div className="personal-review-block">
      {!editing ? (
        <>
          <div className="personal-review-head">
            <div className="personal-review-score-group">
              <span className="personal-review-label">我的评分</span>
              <button
                type="button"
                className="personal-review-score-trigger"
                aria-expanded={false}
                aria-label="编辑我的评分与评语"
                onClick={openEditor}
              >
                {currentRating > 0 ? (
                  <strong className="personal-review-score">
                    <span className="personal-review-num">{currentRating.toFixed(1)}</span>
                    <span className="personal-review-denom"> / 10</span>
                  </strong>
                ) : (
                  <span className="personal-review-empty">未评分</span>
                )}
              </button>
            </div>
            <button
              type="button"
              className="text-button personal-review-edit-btn"
              aria-expanded={false}
              onClick={openEditor}
            >
              <PenLine size={12} aria-hidden="true" />
              <span>{hasContent ? "编辑评语" : "评分 / 评语"}</span>
            </button>
          </div>
          {currentNote && <p className="personal-review-note">{currentNote}</p>}
        </>
      ) : (
        <form className="personal-review-form" onSubmit={(e) => void handleSubmit(e)} onKeyDown={handleFormKeyDown}>
          <div className="personal-review-inputs">
            <div className="personal-review-score-field">
              <label htmlFor={ratingInputId}>我的评分</label>
              <div className="personal-review-input-wrap">
                <input
                  ref={ratingInputRef}
                  id={ratingInputId}
                  name="rating"
                  type="text"
                  inputMode="decimal"
                  enterKeyHint="done"
                  autoComplete="off"
                  spellCheck={false}
                  value={ratingText}
                  placeholder="0–10"
                  disabled={saving}
                  aria-invalid={error ? "true" : undefined}
                  aria-describedby={error ? errorId : undefined}
                  onChange={(e) => {
                    const next = e.target.value;
                    setRatingText(next);
                    if (error && parseRatingInput(next) !== null) {
                      setError("");
                    }
                  }}
                  onBlur={() => {
                    if (ratingText.trim() && parseRatingInput(ratingText) === null) {
                      setError("请输入 0–10 之间的评分（如 8.5），留空表示未评分");
                    }
                  }}
                />
                <span className="personal-review-suffix">/ 10</span>
              </div>
            </div>
            <div className="personal-review-actions">
              <button type="submit" className="personal-review-save" disabled={saving}>
                {saving ? "保存中…" : "保存"}
              </button>
              <button type="button" className="personal-review-cancel" disabled={saving} onClick={cancelEdit}>
                取消
              </button>
              {hasContent && (
                <button type="button" className="personal-review-clear" disabled={saving} onClick={() => void handleClear()}>
                  清空
                </button>
              )}
            </div>
          </div>
          {error && (
            <em id={errorId} className="playtime-adjust-error" role="alert">
              {error}
            </em>
          )}
          <label htmlFor={noteInputId} className="visually-hidden">
            个人评语
          </label>
          <textarea
            id={noteInputId}
            name="ratingNote"
            className="personal-review-textarea"
            rows={2}
            maxLength={500}
            value={noteText}
            disabled={saving}
            placeholder="写下简评或通关感想（可选，Ctrl+Enter 保存）…"
            onChange={(e) => setNoteText(e.target.value)}
            onKeyDown={(e) => {
              if (e.nativeEvent.isComposing) return;
              if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) {
                e.preventDefault();
                void handleSubmit();
              }
            }}
          />
        </form>
      )}
    </div>
  );
}
