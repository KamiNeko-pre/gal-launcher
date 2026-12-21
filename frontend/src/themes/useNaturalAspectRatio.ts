import { useCallback, useEffect, useRef, useState } from "react";
import type React from "react";
import type { HeroFitMode } from "../domain/types";

const DEFAULT_HERO_RATIO = 16 / 9;
const MIN_HERO_RATIO = 0.5;
const MAX_HERO_RATIO = 4.0;
const MAX_RATIO_CACHE_ENTRIES = 256;

const ratioCache = new Map<string, number>();

export interface HeroFramingConfig {
  heroFit?: HeroFitMode;
  heroFocalX?: number;
  heroFocalY?: number;
}

export function clampHeroFocal(value: number | undefined, fallback: number): number {
  if (typeof value !== "number" || !Number.isFinite(value)) {
    return fallback;
  }
  return Math.round(Math.min(100, Math.max(0, value)) * 10) / 10;
}

export function cinemaBackdropPosition(framing?: HeroFramingConfig | null): string {
  const fx = clampHeroFocal(framing?.heroFocalX, 50);
  const fy = clampHeroFocal(framing?.heroFocalY, 22);
  return `${fx}% ${fy}%`;
}

function clampHeroRatio(width: number, height: number): number | null {
  if (!Number.isFinite(width) || !Number.isFinite(height) || width <= 0 || height <= 0) {
    return null;
  }
  const ratio = width / height;
  if (!Number.isFinite(ratio) || ratio <= 0) {
    return null;
  }
  return Math.min(MAX_HERO_RATIO, Math.max(MIN_HERO_RATIO, ratio));
}

function cacheRatio(src: string, ratio: number) {
  if (ratioCache.has(src)) {
    ratioCache.delete(src);
  } else if (ratioCache.size >= MAX_RATIO_CACHE_ENTRIES) {
    const oldestKey = ratioCache.keys().next().value;
    if (oldestKey !== undefined) {
      ratioCache.delete(oldestKey);
    }
  }
  ratioCache.set(src, ratio);
}

/**
 * Measures the natural aspect ratio of a hero `<img>` so framed themes can
 * shrink-wrap the image edge-to-edge without cropping or blurred bars, while
 * honoring explicit per-game `heroFit: "cover"` + focal point overrides.
 */
export function useNaturalAspectRatio(
  src: string | undefined,
  framing?: HeroFramingConfig | null
) {
  const imgRef = useRef<HTMLImageElement | null>(null);
  const [measured, setMeasured] = useState<{ src: string; ratio: number } | null>(() => {
    if (!src) return null;
    const cached = ratioCache.get(src);
    return cached !== undefined ? { src, ratio: cached } : null;
  });

  useEffect(() => {
    if (!src) {
      setMeasured(null);
      return;
    }
    const cached = ratioCache.get(src);
    if (cached !== undefined) {
      setMeasured({ src, ratio: cached });
      return;
    }
    const el = imgRef.current;
    if (el && el.complete && el.naturalWidth > 0 && el.naturalHeight > 0) {
      const next = clampHeroRatio(el.naturalWidth, el.naturalHeight);
      if (next !== null) {
        cacheRatio(src, next);
        setMeasured({ src, ratio: next });
      }
    }
  }, [src]);

  const onLoad = useCallback(
    (event: React.SyntheticEvent<HTMLImageElement>) => {
      if (!src) return;
      const img = event.currentTarget;
      const next = clampHeroRatio(img.naturalWidth, img.naturalHeight);
      if (next !== null) {
        cacheRatio(src, next);
        setMeasured({ src, ratio: next });
      }
    },
    [src]
  );

  const isCoverFit = framing?.heroFit === "cover";
  const naturalRatio =
    (src ? ratioCache.get(src) : undefined) ??
    (src && measured?.src === src ? measured.ratio : undefined) ??
    DEFAULT_HERO_RATIO;

  const ratio = isCoverFit ? DEFAULT_HERO_RATIO : naturalRatio;
  const focalX = clampHeroFocal(framing?.heroFocalX, 50);
  const focalY = clampHeroFocal(framing?.heroFocalY, 50);

  const ratioStyle = {
    "--hero-ratio": String(Number(ratio.toFixed(4)))
  } as React.CSSProperties;

  const imgStyle: React.CSSProperties | undefined = isCoverFit
    ? {
        objectFit: "cover",
        objectPosition: `${focalX}% ${focalY}%`
      }
    : undefined;

  return { imgRef, ratio, naturalRatio, isCoverFit, focalX, focalY, onLoad, ratioStyle, imgStyle };
}
