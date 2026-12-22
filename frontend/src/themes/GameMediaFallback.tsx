import { useCallback, useMemo, useState } from "react";
import { Gamepad2, ImageOff } from "lucide-react";
import { heroMediaUrl, thumbMediaUrl } from "../domain/mediaUrl";
import type { Game } from "../domain/types";
import { useUiStore } from "../stores/uiStore";

interface FailureRecord {
  key: string;
  failed: string[];
}

function uniqueNonEmpty(urls: Array<string | undefined | null>): string[] {
  const out: string[] = [];
  for (const url of urls) {
    if (url && !out.includes(url)) {
      out.push(url);
    }
  }
  return out;
}

/**
 * Resolves a game's hero artwork with automatic fallback from `backgroundPath`
 * to `coverPath` on load error, resetting synchronously whenever either path changes.
 */
export function useGameHeroImage(game: Game | null, primaryHeroUrl: string) {
  const key = game ? `${game.id}|${game.backgroundPath ?? ""}|${game.coverPath ?? ""}` : "";
  const [record, setRecord] = useState<FailureRecord>({ key, failed: [] });

  const candidates = useMemo(() => {
    if (!game) return [] as string[];
    const coverHeroUrl = game.coverPath ? heroMediaUrl(game.coverPath) : "";
    const bgHeroUrl = game.backgroundPath ? heroMediaUrl(game.backgroundPath) : "";
    return uniqueNonEmpty([primaryHeroUrl, coverHeroUrl, bgHeroUrl]);
  }, [game, primaryHeroUrl]);

  const failedList = record.key === key ? record.failed : [];
  const resolvedSrc = candidates.find((url) => !failedList.includes(url)) ?? "";
  const hasAnySource = candidates.length > 0;
  const allFailed = hasAnySource && !resolvedSrc;

  const onError = useCallback(() => {
    if (!resolvedSrc) return;
    setRecord((cur) => {
      const prev = cur.key === key ? cur.failed : [];
      if (prev.includes(resolvedSrc)) return cur;
      return { key, failed: [...prev, resolvedSrc] };
    });
  }, [key, resolvedSrc]);

  return { resolvedSrc, hasAnySource, allFailed, onError };
}

/**
 * Renders a theme thumbnail `<img>` with fallback from `coverPath` to
 * `backgroundPath`, plus a clean non-button placeholder if both fail.
 * Safe to nest inside `<button>` cards.
 */
export function ThemeThumbImg({
  game,
  fallbackUrl,
  iconSize = 24,
  loading,
  showFailedLabel = true
}: {
  game: Game;
  fallbackUrl?: string;
  iconSize?: number;
  loading?: "eager" | "lazy";
  showFailedLabel?: boolean;
}) {
  const key = `${game.id}|${game.coverPath ?? ""}|${game.backgroundPath ?? ""}`;
  const [record, setRecord] = useState<FailureRecord>({ key, failed: [] });

  const candidates = useMemo(() => {
    const coverThumb = game.coverPath ? thumbMediaUrl(game.coverPath) : "";
    const bgThumb = game.backgroundPath ? thumbMediaUrl(game.backgroundPath) : "";
    return uniqueNonEmpty([fallbackUrl, coverThumb, bgThumb]);
  }, [game.coverPath, game.backgroundPath, fallbackUrl]);

  const failedList = record.key === key ? record.failed : [];
  const resolvedSrc = candidates.find((url) => !failedList.includes(url)) ?? "";
  const hasAnySource = candidates.length > 0;
  const allFailed = hasAnySource && !resolvedSrc;

  const handleError = useCallback(() => {
    if (!resolvedSrc) return;
    setRecord((cur) => {
      const prev = cur.key === key ? cur.failed : [];
      if (prev.includes(resolvedSrc)) return cur;
      return { key, failed: [...prev, resolvedSrc] };
    });
  }, [key, resolvedSrc]);

  if (resolvedSrc) {
    return (
      <img
        src={resolvedSrc}
        alt=""
        loading={loading}
        decoding="async"
        draggable={false}
        onError={handleError}
      />
    );
  }

  if (allFailed) {
    return (
      <span
        className="theme-thumb-fallback"
        aria-label="图片加载失败"
        style={{
          display: "inline-flex",
          flexDirection: "column",
          alignItems: "center",
          justifyContent: "center",
          gap: 4,
          fontSize: 11,
          opacity: 0.78
        }}
      >
        <ImageOff size={Math.max(18, iconSize - 2)} aria-hidden="true" />
        {showFailedLabel && <em>加载失败</em>}
      </span>
    );
  }

  return <Gamepad2 size={iconSize} />;
}

/**
 * Unobtrusive broken-image placeholder with a one-click recovery entry that
 * opens the cover picker for the affected game.
 */
export function HeroImageFallback({
  gameId,
  label = "图片加载失败"
}: {
  gameId: string;
  label?: string;
}) {
  return (
    <div
      className="theme-hero-fallback"
      role="group"
      aria-label={label}
      style={{
        position: "relative",
        zIndex: 2,
        display: "flex",
        flexDirection: "column",
        alignItems: "center",
        justifyContent: "center",
        gap: 8,
        padding: 16,
        textAlign: "center",
        fontSize: 12,
        opacity: 0.9
      }}
    >
      <ImageOff size={24} aria-hidden="true" />
      <span>{label}</span>
      <button
        type="button"
        className="theme-hero-recovery-btn"
        onClick={(e) => {
          e.stopPropagation();
          useUiStore.getState().openCoverPicker(gameId);
        }}
        style={{
          padding: "5px 14px",
          borderRadius: 999,
          border: "1px solid currentColor",
          background: "rgba(127, 127, 127, 0.16)",
          color: "inherit",
          fontSize: 12,
          cursor: "pointer"
        }}
      >
        换图
      </button>
    </div>
  );
}
