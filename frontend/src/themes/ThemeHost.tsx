import React, { Suspense, useEffect, useRef, useState } from "react";
import { normalizeApiError } from "../api/client";
import { LayoutFallback } from "../components/LayoutFallback";
import { isExternalFileDrag } from "../domain/dragProtocol";
import { isGameNsfw } from "../domain/nsfw";
import type { Game } from "../domain/types";
import { useUiStore } from "../stores/uiStore";
import { layouts, loadThemeAssets } from "./themeRegistry";
import { useThemeProjection } from "./useThemeProjection";

export interface ThemeHostProps {
  onLaunchGame?: (game: Game) => void;
  onAddGame?: () => void;
  onExportBackup?: () => void;
  onImportBackup?: () => void;
  onExternalFileDrop?: (files: FileList) => void;
  children?: React.ReactNode;
}

export function ThemeHost({
  onLaunchGame,
  onAddGame,
  onExportBackup,
  onImportBackup,
  onExternalFileDrop,
  children
}: ThemeHostProps) {
  const activeTheme = useUiStore((s) => s.activeTheme);
  const isFullscreen = useUiStore((s) => s.isFullscreen);
  const isInfoOpen = useUiStore((s) => s.isInfoOpen);
  const pushErrorNotice = useUiStore((s) => s.pushErrorNotice);

  const { viewProps, selected } = useThemeProjection({
    onLaunchGame,
    onAddGame,
    onExportBackup,
    onImportBackup
  });

  const [themeAssetsReady, setThemeAssetsReady] = useState(activeTheme === "cinema");
  const [themeAssetError, setThemeAssetError] = useState<string | null>(null);
  const [isDragActive, setIsDragActive] = useState(false);
  const dragDepthRef = useRef(0);

  useEffect(() => {
    document.documentElement.dataset.theme = activeTheme;
    let cancelled = false;
    setThemeAssetError(null);
    if (activeTheme === "cinema") {
      setThemeAssetsReady(true);
      return;
    }
    setThemeAssetsReady(false);
    void loadThemeAssets(activeTheme)
      .then(() => {
        if (!cancelled) setThemeAssetsReady(true);
      })
      .catch((error) => {
        if (cancelled) return;
        const normalized = normalizeApiError(error, "主题样式加载失败");
        setThemeAssetError(normalized.message);
        pushErrorNotice({
          id: "theme-assets",
          title: "主题外观未能完整加载",
          guidance: "点击“重新加载主题”。你的游戏和游玩记录不会受影响。",
          details: normalized.message,
          actionLabel: "重新加载主题",
          onRecover: async () => {
            await loadThemeAssets(activeTheme);
            setThemeAssetError(null);
            setThemeAssetsReady(true);
          }
        });
        setThemeAssetsReady(true);
      });
    return () => {
      cancelled = true;
    };
  }, [activeTheme, pushErrorNotice]);

  const usesCoverFallback = selected
    ? !selected.backgroundPath || selected.backgroundPath === selected.coverPath
    : false;
  const ActiveLayout = layouts[activeTheme] ?? layouts.cinema;

  return (
    <div
      className={`app-shell ${usesCoverFallback ? "cover-fallback-mode" : "keyvisual-mode"} ${isInfoOpen ? "info-open" : ""} ${isFullscreen ? "immersive-fullscreen" : ""}`}
      data-selected-nsfw={selected && isGameNsfw(selected) ? "true" : "false"}
      data-selected-manual-nsfw={selected?.nsfw === true ? "true" : "false"}
      onDragEnter={(event) => {
        if (!isExternalFileDrag(event.dataTransfer)) return;
        event.preventDefault();
        dragDepthRef.current += 1;
        setIsDragActive(true);
      }}
      onDragOver={(event) => {
        if (isExternalFileDrag(event.dataTransfer)) event.preventDefault();
      }}
      onDragLeave={(event) => {
        if (!isExternalFileDrag(event.dataTransfer)) return;
        dragDepthRef.current = Math.max(0, dragDepthRef.current - 1);
        if (dragDepthRef.current === 0) setIsDragActive(false);
      }}
      onDrop={(event) => {
        dragDepthRef.current = 0;
        setIsDragActive(false);
        if (!isExternalFileDrag(event.dataTransfer)) return;
        event.preventDefault();
        if (onExternalFileDrop && event.dataTransfer.files.length > 0) {
          onExternalFileDrop(event.dataTransfer.files);
        }
      }}
    >
      {isDragActive && (
        <div className="global-drop-hint" aria-live="polite">
          松开以导入启动文件、文件夹或 ISO 镜像
        </div>
      )}
      {themeAssetError && (
        <div className="theme-asset-error" role="status">
          主题样式加载失败，当前显示的是默认外观
        </div>
      )}
      <Suspense fallback={<LayoutFallback />}>
        {themeAssetsReady ? <ActiveLayout view={viewProps} /> : <LayoutFallback />}
      </Suspense>
      {children}
    </div>
  );
}
