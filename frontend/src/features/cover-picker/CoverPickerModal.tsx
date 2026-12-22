import { useCallback, useEffect, useRef, useState } from "react";
import { AlertTriangle, Edit3, Gamepad2, ImagePlus, Search, X } from "lucide-react";
import { getLauncherApi, normalizeApiError } from "../../api/client";
import { getLauncherEventBus } from "../../api/events";
import { classifyFault } from "../../components/faultDiagnostics";
import { formatSearchFailureSummary } from "../../domain/gameUtils";
import {
  extractDroppedImagePath,
  hasExternalDropPayload,
  pickSupportedImagePath,
  UNSUPPORTED_IMAGE_DROP_MESSAGE
} from "../../domain/imageDrop";
import { thumbMediaUrl } from "../../domain/mediaUrl";
import { isGameNsfw } from "../../domain/nsfw";
import type { CoverCandidate } from "../../domain/types";
import { useLibraryStore } from "../../stores/libraryStore";
import { useTaskStore } from "../../stores/taskStore";
import { useUiStore } from "../../stores/uiStore";
import { HeroFramingPanel } from "./HeroFramingPanel";

function formatCandidateAspectTag(width: number, height: number): { label: string; kind: "standard" | "classic" | "ultrawide" } | null {
  if (!width || !height) return null;
  const ratio = width / height;
  if (ratio >= 1.45 && ratio <= 1.95) {
    return { label: "标准横图", kind: "standard" };
  }
  if ((ratio >= 1.25 && ratio < 1.45) || (ratio > 1.95 && ratio <= 2.25)) {
    return { label: ratio < 1.45 ? "4:3 横图" : "宽幅横图", kind: "classic" };
  }
  if (ratio > 2.25) {
    return { label: "超宽条幅", kind: "ultrawide" };
  }
  return null;
}

const SEARCH_SAFETY_TIMEOUT_MS = 22000;

const SOURCE_COLORS: Record<string, string> = {
  SteamGridDB: "#1b74e4",
  Steam: "#1a9fff",
  月幕主图: "#ff6b9d",
  官网: "#4caf50",
  DLsite: "#00bcd4",
  VNDB截图: "#5c9ce0",
  VNDB封面: "#5c9ce0",
  "2DFan": "#3f51b5",
  量子ACG: "#e91e63",
  本地文件夹: "#ff9800",
  当前横版图: "#9c27b0",
  Bangumi: "#f44336"
};

export function CoverPickerModal() {
  const isOpen = useUiStore((s) => s.isCoverPickerOpen);
  const gameId = useUiStore((s) => s.coverPickerGameId);
  const closeCoverPicker = useUiStore((s) => s.closeCoverPicker);
  const openEditor = useUiStore((s) => s.openEditor);
  const pushErrorNotice = useUiStore((s) => s.pushErrorNotice);
  const showToast = useUiStore((s) => s.showToast);

  const game = useLibraryStore((s) => (gameId ? s.gamesById[gameId] ?? null : null));
  const patchGame = useLibraryStore((s) => s.patchGame);
  const applyAuthoritativeGame = useLibraryStore((s) => s.applyAuthoritativeGame);
  const diagnostics = useTaskStore((s) => (gameId ? s.searchDiagnostics.cover[gameId] ?? null : null));
  const setSearchDiagnostics = useTaskStore((s) => s.setSearchDiagnostics);
  const clearSearchDiagnostics = useTaskStore((s) => s.clearSearchDiagnostics);

  const [candidates, setCandidates] = useState<CoverCandidate[]>([]);
  const [busy, setBusy] = useState(false);
  const [picking, setPicking] = useState(false);
  const [elapsed, setElapsed] = useState(0);
  const [stoppedByUser, setStoppedByUser] = useState(false);
  const [error, setError] = useState("");
  const [errorKind, setErrorKind] = useState("");
  const [dropWarning, setDropWarning] = useState("");
  const [dismissedPartialKey, setDismissedPartialKey] = useState("");
  const [targetField, setTargetField] = useState<"backgroundPath" | "coverPath">("backgroundPath");
  const [loaded, setLoaded] = useState<Set<string>>(new Set());
  const [failed, setFailed] = useState<Set<string>>(new Set());

  const requestIdRef = useRef(0);
  const safetyTimerRef = useRef<number | null>(null);
  const searchInFlightRef = useRef(false);
  const activeContextRef = useRef<{ isOpen: boolean; gameId: string | null }>({ isOpen: false, gameId: null });
  const applyImageRef = useRef<(imagePath: string) => Promise<void>>(async () => {});
  activeContextRef.current = { isOpen, gameId };

  const clearSafetyTimer = useCallback(() => {
    if (safetyTimerRef.current !== null) {
      window.clearTimeout(safetyTimerRef.current);
      safetyTimerRef.current = null;
    }
  }, []);

  const cancelBackendSearch = useCallback(() => {
    if (!searchInFlightRef.current) return;
    searchInFlightRef.current = false;
    void getLauncherApi()
      .cover.cancelCoverSearch()
      .catch((err) => {
        console.debug("[cover] cancelCoverSearch failed", normalizeApiError(err).message);
      });
  }, []);

  const invalidatePending = useCallback(() => {
    requestIdRef.current += 1;
    clearSafetyTimer();
    cancelBackendSearch();
    setBusy(false);
  }, [clearSafetyTimer, cancelBackendSearch]);

  const runSearch = useCallback(
    async (targetGameId: string, forceRefresh: boolean) => {
      const reqId = ++requestIdRef.current;
      clearSafetyTimer();
      clearSearchDiagnostics("cover", targetGameId);
      searchInFlightRef.current = true;
      setBusy(true);
      setStoppedByUser(false);
      setError("");
      setErrorKind("");
      setDropWarning("");
      setDismissedPartialKey("");
      setLoaded(new Set());
      setFailed(new Set());

      safetyTimerRef.current = window.setTimeout(() => {
        if (
          reqId !== requestIdRef.current ||
          !activeContextRef.current.isOpen ||
          activeContextRef.current.gameId !== targetGameId
        ) {
          return;
        }
        requestIdRef.current += 1;
        cancelBackendSearch();
        setBusy(false);
        setError("搜图等待超时，已自动停止等待。你可以重新搜索、检查图源与代理设置，或选择本地图片。");
      }, SEARCH_SAFETY_TIMEOUT_MS);

      try {
        const list = await getLauncherApi().cover.findCoverCandidates(targetGameId, forceRefresh);
        if (
          reqId !== requestIdRef.current ||
          !activeContextRef.current.isOpen ||
          activeContextRef.current.gameId !== targetGameId
        ) {
          return;
        }
        searchInFlightRef.current = false;
        clearSafetyTimer();
        setCandidates(Array.isArray(list) ? list : []);
      } catch (err) {
        if (
          reqId !== requestIdRef.current ||
          !activeContextRef.current.isOpen ||
          activeContextRef.current.gameId !== targetGameId
        ) {
          return;
        }
        searchInFlightRef.current = false;
        clearSafetyTimer();
        const normalized = normalizeApiError(err, "搜索封面失败");
        setError(normalized.message);
        setErrorKind(normalized.kind || "");
        setCandidates([]);
      } finally {
        if (reqId === requestIdRef.current) {
          searchInFlightRef.current = false;
          clearSafetyTimer();
          setBusy(false);
        }
      }
    },
    [clearSafetyTimer, cancelBackendSearch, clearSearchDiagnostics]
  );

  useEffect(() => {
    if (!isOpen || !gameId) {
      invalidatePending();
      return;
    }
    const unsubDiag = getLauncherEventBus().on("cover:searchDiagnostics", (ev) => {
      if (ev?.gameId === gameId) {
        setSearchDiagnostics(ev);
      }
    });
    setCandidates([]);
    setStoppedByUser(false);
    setDropWarning("");
    setDismissedPartialKey("");
    void runSearch(gameId, false);
    return () => {
      unsubDiag();
      requestIdRef.current += 1;
      clearSafetyTimer();
      cancelBackendSearch();
    };
  }, [isOpen, gameId, runSearch, invalidatePending, clearSafetyTimer, cancelBackendSearch, setSearchDiagnostics]);

  useEffect(() => {
    if (!busy) {
      setElapsed(0);
      return;
    }
    const timer = window.setInterval(() => setElapsed((sec) => sec + 1), 1000);
    return () => window.clearInterval(timer);
  }, [busy]);

  useEffect(() => {
    if (!isOpen || !gameId) return;
    const onNativeImageDrop = (event: Event) => {
      const detail = (event as CustomEvent<{ target?: string; paths?: string[] }>).detail;
      if (!detail || detail.target !== "cover-picker") return;
      const paths = Array.isArray(detail.paths) ? detail.paths : [];
      const matched = pickSupportedImagePath(paths);
      if (matched) {
        setDropWarning("");
        void applyImageRef.current(matched);
      } else if (paths.length > 0) {
        setDropWarning(UNSUPPORTED_IMAGE_DROP_MESSAGE);
        showToast(UNSUPPORTED_IMAGE_DROP_MESSAGE);
      }
    };
    window.addEventListener("gal:native-image-drop", onNativeImageDrop);
    return () => window.removeEventListener("gal:native-image-drop", onNativeImageDrop);
  }, [isOpen, gameId, showToast]);

  if (!isOpen || !gameId || !game) return null;

  const broken = candidates.filter((c) => !c.path || failed.has(c.id)).length;
  const failedSources = diagnostics?.failedSources ?? [];
  const allSourcesDisabled =
    !busy &&
    !stoppedByUser &&
    candidates.length === 0 &&
    (errorKind === "provider_disabled" ||
      failedSources.some((item) => item.status === "disabled") ||
      (Boolean(error) && /所有.*已关闭|开启至少一个/.test(error)));
  const allSourcesFailed =
    !busy &&
    !stoppedByUser &&
    candidates.length === 0 &&
    !allSourcesDisabled &&
    (Boolean(error) || Boolean(diagnostics && diagnostics.totalSources > 0 && diagnostics.succeededSources === 0 && failedSources.length > 0));
  const partialFailed =
    !busy && candidates.length > 0 && failedSources.length > 0;
  const partialKey = failedSources.map((item) => `${item.source}:${item.status}`).join("|");
  const showPartialBanner = partialFailed && dismissedPartialKey !== partialKey;
  const failedSummaryText = failedSources.length > 0 ? formatSearchFailureSummary(failedSources) : "";

  function renderStatusMessage(): string {
    if (busy) {
      if (elapsed < 4) {
        return "正在从已启用的资料源检索候选横版图与封面…";
      }
      if (elapsed < 12) {
        return "部分远程图源响应较慢，仍在检索中；你也可以先选择/拖入本地图片，或点击「停止等待」。";
      }
      return "等待时间较长，建议点击「停止等待」先选本地图片，或在「编辑资料」调整原名关键词后重试。";
    }
    if (stoppedByUser) {
      return "已停止等待网络搜图。你可以选择或拖入本地图片、调整图源设置，或修改关键词后点击「重新搜索」。";
    }
    if (allSourcesDisabled) {
      return "当前所有图片资料源均已关闭，未发起网络搜图。请前往「检查图源与代理设置」开启至少一个图源，或直接选择/拖入本地图片。";
    }
    if (allSourcesFailed) {
      const reasonPart = failedSummaryText || error || "网络请求失败或超时";
      const countPart = diagnostics && diagnostics.totalSources > 0
        ? `（${failedSources.length || diagnostics.totalSources}/${diagnostics.totalSources} 个图源失败）`
        : "";
      return `搜图失败${countPart}：${reasonPart}。原有封面已保留，请重试、检查图源与代理设置，或选择本地图片。`;
    }
    if (!candidates.length) {
      return "没有找到可用的图片。已有图片会保留，你可以更换标题/原名关键词后重搜、检查图源设置，或直接选择/拖入本地图片。";
    }
    if (broken === candidates.length) {
      return `全部 ${broken} 张候选图片加载损坏，无法应用。请重新搜索、检查网络/代理设置，或直接选择/拖入本地图片。`;
    }
    if (broken) {
      return `${broken} 张图片无法显示，不能应用；其他候选图片可直接点击应用。`;
    }
    return "点击任意候选图片即可立即应用；也可以切换应用目标，或直接拖入本地图片。";
  }

  async function applyImage(imagePath: string) {
    if (!game) return;
    try {
      if (targetField === "coverPath") {
        const updated = await getLauncherApi().cover.applyCover(game.id, imagePath);
        applyAuthoritativeGame(updated);
      } else {
        await patchGame(game.id, {
          mode: "manual",
          backgroundPath: imagePath,
          heroFit: "contain",
          heroFocalX: 50,
          heroFocalY: 50
        });
      }
      invalidatePending();
      closeCoverPicker();
      showToast(targetField === "coverPath" ? "已应用竖版封面" : "已应用横版主图");
    } catch (err) {
      const normalized = normalizeApiError(err, "应用图片失败");
      const diagnosis = classifyFault({
        error: err,
        code: normalized.code,
        kind: normalized.kind,
        message: normalized.message,
        scope: "cover",
        targetPath: normalized.path || imagePath
      });
      pushErrorNotice({
        severity: "modal",
        code: normalized.code,
        kind: normalized.kind,
        targetPath: normalized.path || imagePath,
        diagnosticContext: "cover.apply",
        title: targetField === "coverPath" ? "应用竖版封面失败" : "应用横版主图失败",
        guidance: `原有封面已保留。${diagnosis.summary}`,
        details: normalized.message,
        actions: [
          { label: "重试应用", variant: "primary", run: () => applyImage(imagePath) },
          { label: "选择本地图片", variant: "secondary", run: () => handleLocalPick() }
        ]
      });
    }
  }

  applyImageRef.current = applyImage;

  async function handleLocalPick() {
    setPicking(true);
    try {
      const picked = await getLauncherApi().import.pickImage();
      if (picked) await applyImage(picked);
    } catch (err) {
      const msg = normalizeApiError(err, "选择本地图片失败").message;
      pushErrorNotice({
        severity: "modal",
        title: "选择本地图片失败",
        guidance: "原有封面已保留，请确认图片文件可读后重试。",
        details: msg,
        actions: [
          { label: "重新选择图片", variant: "primary", run: () => handleLocalPick() }
        ]
      });
    } finally {
      setPicking(false);
    }
  }

  function handleStopWaiting() {
    invalidatePending();
    setStoppedByUser(true);
  }

  function handleClose() {
    invalidatePending();
    closeCoverPicker();
  }

  return (
    <div
      className="modal-backdrop"
      onClick={(e) => {
        if (e.target === e.currentTarget) handleClose();
      }}
      onDragOver={(e) => {
        e.preventDefault();
        e.stopPropagation();
      }}
      onDrop={(e) => {
        e.preventDefault();
        e.stopPropagation();
        const dropped = extractDroppedImagePath(e.dataTransfer);
        if (dropped) {
          setDropWarning("");
          void applyImage(dropped);
        } else if (hasExternalDropPayload(e.dataTransfer)) {
          setDropWarning(UNSUPPORTED_IMAGE_DROP_MESSAGE);
          showToast(UNSUPPORTED_IMAGE_DROP_MESSAGE);
        }
      }}
    >
      <section className="modal cover-picker" role="dialog" aria-modal="true" aria-label="选择横版封面" data-nsfw={isGameNsfw(game) ? "true" : undefined} data-manual-nsfw={game.nsfw === true ? "true" : undefined}>
        <div className="modal-header">
          <h2>选择封面与主视觉 · {game.title}</h2>
          <button type="button" className="icon-button" aria-label="关闭封面搜索" onClick={handleClose}>
            <X size={18} />
          </button>
        </div>

        <div className="search-recovery" role={allSourcesFailed || allSourcesDisabled ? "alert" : "status"}>
          <p className={allSourcesFailed || allSourcesDisabled ? "provider-blocked" : undefined}>
            {renderStatusMessage()}
          </p>
          {dropWarning && (
            <p className="provider-blocked" role="alert">
              {dropWarning}
            </p>
          )}
          <div className="search-recovery-actions">
            <select
              aria-label="应用目标"
              value={targetField}
              onChange={(e) => setTargetField(e.target.value as "backgroundPath" | "coverPath")}
            >
              <option value="backgroundPath">应用为横版主图</option>
              <option value="coverPath">应用为竖版封面</option>
            </select>
            {busy ? (
              <button type="button" className="soft-button danger" onClick={handleStopWaiting}>
                停止等待
              </button>
            ) : (
              <button
                type="button"
                className="soft-button"
                disabled={picking}
                onClick={() => void runSearch(gameId, true)}
              >
                <Search size={16} />
                重新搜索
              </button>
            )}
            {(allSourcesFailed || allSourcesDisabled) && (
              <button
                type="button"
                className="soft-button"
                onClick={() => {
                  handleClose();
                  useUiStore.getState().setIsThemeOpen(true, "data");
                }}
              >
                检查图源与代理设置
              </button>
            )}
            <button type="button" className="soft-button" disabled={picking} onClick={() => void handleLocalPick()}>
              <ImagePlus size={16} />
              {picking ? "正在选择图片…" : "选择本地图片"}
            </button>
            <button
              type="button"
              className="soft-button"
              onClick={() => {
                handleClose();
                openEditor(game.id);
              }}
            >
              <Edit3 size={16} />
              {allSourcesFailed ? "修改标题关键词" : "换关键词"}
            </button>
          </div>
        </div>

        {targetField === "backgroundPath" && <HeroFramingPanel game={game} />}

        {showPartialBanner && (
          <div
            className="search-recovery"
            role="status"
            style={{
              display: "flex",
              alignItems: "center",
              justifyContent: "space-between",
              gap: "10px",
              flexWrap: "wrap",
              paddingTop: "6px",
              paddingBottom: "8px",
              borderBottom: "1px solid var(--modal-divider)"
            }}
          >
            <span style={{ display: "inline-flex", alignItems: "center", gap: "6px", fontSize: "12px" }}>
              <AlertTriangle size={14} aria-hidden="true" />
              {failedSources.length} 个图源响应失败：{failedSummaryText}
            </span>
            <div style={{ display: "inline-flex", alignItems: "center", gap: "6px" }}>
              <button type="button" className="text-button" onClick={() => void runSearch(gameId, true)}>
                重新搜索
              </button>
              <button
                type="button"
                className="icon-button"
                aria-label="关闭部分图源失败提示"
                onClick={() => setDismissedPartialKey(partialKey)}
              >
                <X size={14} />
              </button>
            </div>
          </div>
        )}

        <div className="candidate-grid">
          {busy
            ? Array.from({ length: 8 }, (_, i) => (
                <div key={i} className="candidate-card skeleton">
                  <div className="candidate-image skeleton-pulse" />
                  <div className="skeleton-line" />
                </div>
              ))
            : candidates.map((candidate) => {
                const src = thumbMediaUrl(candidate.path);
                const unavailable = !src || failed.has(candidate.id);
                const isDecoded = loaded.has(candidate.id);
                return (
                  <button
                    key={candidate.id}
                    type="button"
                    className={`candidate-card ${isDecoded ? "is-loaded" : ""}`}
                    disabled={unavailable}
                    onClick={() => void applyImage(candidate.path)}
                  >
                    <div className="candidate-image">
                      {unavailable ? (
                        <Gamepad2 size={30} />
                      ) : (
                        <img
                          src={src}
                          alt={`${candidate.source}候选图片`}
                          decoding="async"
                          draggable={false}
                          onLoad={() => setLoaded((cur) => new Set(cur).add(candidate.id))}
                          onError={() => setFailed((cur) => new Set(cur).add(candidate.id))}
                        />
                      )}
                    </div>
                    <span
                      className="source-badge"
                      style={{ "--badge-color": SOURCE_COLORS[candidate.source] || "#888" } as React.CSSProperties}
                    >
                      {candidate.source}
                    </span>
                    <span className="candidate-dims">
                      {candidate.width} × {candidate.height}
                      {(() => {
                        const tag = formatCandidateAspectTag(candidate.width, candidate.height);
                        return tag ? (
                          <em className={`candidate-ratio-tag is-${tag.kind}`}>{tag.label}</em>
                        ) : null;
                      })()}
                    </span>
                    <small>{unavailable ? "图片无法显示，请重新搜索或选择本地图片" : candidate.reason}</small>
                  </button>
                );
              })}
        </div>
      </section>
    </div>
  );
}
