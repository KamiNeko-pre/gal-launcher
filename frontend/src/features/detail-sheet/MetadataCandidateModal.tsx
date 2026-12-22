import { useCallback, useEffect, useRef, useState } from "react";
import { AlertTriangle, Gamepad2, RefreshCw, Search, X } from "lucide-react";
import { getLauncherApi, normalizeApiError } from "../../api/client";
import { getLauncherEventBus } from "../../api/events";
import { classifyFault } from "../../components/faultDiagnostics";
import { formatSearchFailureSummary, metadataSourceLabel } from "../../domain/gameUtils";
import { thumbMediaUrl } from "../../domain/mediaUrl";
import { isGameNsfw } from "../../domain/nsfw";
import type { MetadataCandidate } from "../../domain/types";
import { useLibraryStore } from "../../stores/libraryStore";
import { useTaskStore } from "../../stores/taskStore";
import { useUiStore } from "../../stores/uiStore";

export function MetadataCandidateModal() {
  const gameId = useUiStore((s) => s.metadataPickerGameId);
  const reviewMode = useUiStore((s) => s.isMetadataReviewMode);
  const metadataPickerNotice = useUiStore((s) => s.metadataPickerNotice);
  const closeMetadataPicker = useUiStore((s) => s.closeMetadataPicker);
  const openEditor = useUiStore((s) => s.openEditor);
  const setIsThemeOpen = useUiStore((s) => s.setIsThemeOpen);
  const pushErrorNotice = useUiStore((s) => s.pushErrorNotice);
  const showToast = useUiStore((s) => s.showToast);

  const game = useLibraryStore((s) => (gameId ? s.gamesById[gameId] ?? null : null));
  const applyAuthoritativeGame = useLibraryStore((s) => s.applyAuthoritativeGame);
  const diagnostics = useTaskStore((s) => (gameId ? s.searchDiagnostics.metadata[gameId] ?? null : null));
  const setMetadataQueueSnapshot = useTaskStore((s) => s.setMetadataQueueSnapshot);
  const setSearchDiagnostics = useTaskStore((s) => s.setSearchDiagnostics);
  const clearSearchDiagnostics = useTaskStore((s) => s.clearSearchDiagnostics);

  const [keyword, setKeyword] = useState("");
  const [candidates, setCandidates] = useState<MetadataCandidate[]>([]);
  const [searching, setSearching] = useState(false);
  const [applyingCandidate, setApplyingCandidate] = useState<{ key: string; title: string } | null>(null);
  const [dismissing, setDismissing] = useState(false);
  const [elapsed, setElapsed] = useState(0);
  const [error, setError] = useState("");
  const [errorKind, setErrorKind] = useState("");
  const [dismissedPartialKey, setDismissedPartialKey] = useState("");
  const applying = applyingCandidate !== null || dismissing;

  const requestIdRef = useRef(0);
  const latestGameIdRef = useRef<string | null>(gameId);
  latestGameIdRef.current = gameId;

  const runSearch = useCallback(async (targetGameId: string, queryText: string) => {
    const reqId = ++requestIdRef.current;
    clearSearchDiagnostics("metadata", targetGameId);
    setSearching(true);
    setError("");
    setErrorKind("");
    setDismissedPartialKey("");
    try {
      const list = await getLauncherApi().metadata.searchMetadataCandidates(targetGameId, queryText);
      if (reqId !== requestIdRef.current || latestGameIdRef.current !== targetGameId) return;
      setCandidates(Array.isArray(list) ? list : []);
    } catch (err) {
      if (reqId !== requestIdRef.current || latestGameIdRef.current !== targetGameId) return;
      const normalized = normalizeApiError(err, "搜索资料候选失败");
      setError(normalized.message);
      setErrorKind(normalized.kind || "");
      setCandidates([]);
    } finally {
      if (reqId === requestIdRef.current) setSearching(false);
    }
  }, [clearSearchDiagnostics]);

  useEffect(() => {
    if (!gameId) return;
    const unsubDiag = getLauncherEventBus().on("metadata:searchDiagnostics", (ev) => {
      if (ev?.gameId === gameId) {
        setSearchDiagnostics(ev);
      }
    });
    return () => {
      unsubDiag();
    };
  }, [gameId, setSearchDiagnostics]);

  useEffect(() => {
    requestIdRef.current += 1;
    setSearching(false);
    setApplyingCandidate(null);
    setDismissing(false);
    setError("");
    setErrorKind("");
    setDismissedPartialKey("");
    if (!game) {
      setCandidates([]);
      return;
    }
    const initial = game.originalTitle || game.title || "";
    setKeyword(initial);
    setCandidates([]);
    if (reviewMode && Array.isArray(game.metadataReviewCandidates) && game.metadataReviewCandidates.length > 0) {
      setCandidates(game.metadataReviewCandidates);
      return;
    }
    void runSearch(game.id, initial);
    return () => {
      requestIdRef.current += 1;
    };
  }, [game?.id, reviewMode, runSearch]);

  useEffect(() => {
    if (!searching) {
      setElapsed(0);
      return;
    }
    const timer = window.setInterval(() => setElapsed((sec) => sec + 1), 1000);
    return () => window.clearInterval(timer);
  }, [searching]);

  if (!gameId || !game) return null;

  const failedSources = diagnostics?.failedSources ?? [];
  const failedSummaryText = failedSources.length > 0 ? formatSearchFailureSummary(failedSources) : "";
  const allSourcesDisabled =
    !searching &&
    candidates.length === 0 &&
    (errorKind === "provider_disabled" ||
      failedSources.some((item) => item.status === "disabled") ||
      (Boolean(error) && /所有.*已关闭|开启一个来源/.test(error)));
  const allSourcesFailed =
    !searching &&
    candidates.length === 0 &&
    !allSourcesDisabled &&
    (Boolean(error) || Boolean(diagnostics && diagnostics.totalSources > 0 && diagnostics.succeededSources === 0 && failedSources.length > 0));
  const partialFailed = !searching && candidates.length > 0 && failedSources.length > 0;
  const partialKey = failedSources.map((item) => `${item.source}:${item.status}`).join("|");
  const showPartialBanner = partialFailed && dismissedPartialKey !== partialKey;

  function handleClose() {
    requestIdRef.current += 1;
    setSearching(false);
    setApplyingCandidate(null);
    setDismissing(false);
    closeMetadataPicker();
  }

  async function handleApply(candidate: MetadataCandidate) {
    if (!game) return;
    const key = `${candidate.source}-${candidate.sourceId}`;
    setApplyingCandidate({ key, title: candidate.title });
    let appliedOk = false;
    try {
      const updated = await getLauncherApi().metadata.applyMetadataPatch({
        gameId: game.id,
        source: candidate.source,
        sourceId: candidate.sourceId,
        mode: "rebind",
        hydrate: true,
        patch: {
          title: candidate.title,
          originalTitle: candidate.originalTitle,
          developer: candidate.developer,
          releaseDate: candidate.releaseDate,
          coverPath: candidate.coverUrl || undefined,
          description: candidate.descriptionPreview || undefined
        }
      });
      applyAuthoritativeGame(updated);
      appliedOk = true;
      if (reviewMode) {
        void getLauncherApi()
          .metadata.getMetadataQueue()
          .then((snap) => setMetadataQueueSnapshot(snap.summary, snap.tasks))
          .catch(() => {});
      }
      handleClose();
      showToast(`已应用资料：${candidate.title}`);
    } catch (err) {
      const normalized = normalizeApiError(err, "应用资料候选失败");
      const diagnosis = classifyFault({
        error: err,
        code: normalized.code,
        kind: normalized.kind,
        message: normalized.message,
        scope: "metadata"
      });
      pushErrorNotice({
        severity: "modal",
        code: normalized.code,
        kind: normalized.kind,
        targetPath: normalized.path,
        diagnosticContext: "metadata.apply",
        title: appliedOk ? "更新待确认队列状态失败" : "应用资料候选失败",
        guidance: appliedOk
          ? `作品资料已应用，但未能同步刷新待确认队列。${diagnosis.summary}`
          : `原有游戏资料未被覆盖。${diagnosis.summary}`,
        details: normalized.message,
        actions: appliedOk
          ? [
              {
                label: "刷新队列状态",
                variant: "primary",
                run: () =>
                  void getLauncherApi()
                    .metadata.getMetadataQueue()
                    .then((snap) => setMetadataQueueSnapshot(snap.summary, snap.tasks))
                    .catch(() => {})
              }
            ]
          : [
              { label: "重试应用", variant: "primary", run: () => handleApply(candidate) },
              {
                label: "检查资料源与代理设置",
                variant: "secondary",
                run: () => {
                  handleClose();
                  setIsThemeOpen(true, "data");
                }
              },
              {
                label: "手动编辑资料",
                variant: "secondary",
                run: () => {
                  handleClose();
                  openEditor(game.id);
                }
              }
            ]
      });
    } finally {
      setApplyingCandidate(null);
    }
  }

  async function handleDismissReview() {
    if (!game) return;
    setDismissing(true);
    try {
      const resp = await getLauncherApi().metadata.resolveMetadataReview(game.id, { kind: "dismiss" });
      if (resp?.game) {
        applyAuthoritativeGame(resp.game);
      }
      await getLauncherApi()
        .metadata.getMetadataQueue()
        .then((snap) => setMetadataQueueSnapshot(snap.summary, snap.tasks))
        .catch(() => {});
      handleClose();
      showToast("已保留本地资料");
    } catch (err) {
      const msg = normalizeApiError(err, "跳过待确认资料失败").message;
      pushErrorNotice({
        severity: "modal",
        title: "保留本地资料状态更新失败",
        guidance: "本地资料未被修改，请重试。",
        details: msg,
        actions: [{ label: "重试", variant: "primary", run: () => handleDismissReview() }]
      });
    } finally {
      setDismissing(false);
    }
  }

  return (
    <div className="modal-backdrop" onClick={(e) => { if (e.target === e.currentTarget && !applying) handleClose(); }}>
      <section className="modal metadata-picker" role="dialog" aria-modal="true" aria-label="确认作品资料">
        <div className="modal-header">
          <h2>{reviewMode ? "确认待匹配资料" : "确认作品资料"}</h2>
          <button type="button" className="icon-button" aria-label="关闭资料候选" onClick={handleClose}>
            <X size={18} />
          </button>
        </div>

        <div className="metadata-search-row">
          <input
            value={keyword}
            onChange={(e) => setKeyword(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter" && !searching) {
                e.preventDefault();
                void runSearch(game.id, keyword);
              }
            }}
            placeholder="输入标题，或粘贴 VNDB/Bangumi/月幕/Steam/DLsite 链接或 ID（如 v19073、GA22374、RJ123456）"
          />
          <button type="button" className="soft-button" disabled={searching} onClick={() => void runSearch(game.id, keyword)}>
            <Search size={18} />
            搜索
          </button>
        </div>

        {metadataPickerNotice && (
          <div
            className="metadata-review-explanation"
            role={metadataPickerNotice.reason === "failed" ? "alert" : "status"}
            style={metadataPickerNotice.reason === "failed" ? { color: "var(--modal-danger-text, #f87171)" } : undefined}
          >
            {metadataPickerNotice.message}
          </div>
        )}

        {reviewMode && !metadataPickerNotice && (
          <p className="metadata-review-explanation">
            候选分数接近，系统没有自动覆盖《{game.title}》的本地资料。请选择正确作品，或保留本地资料。
          </p>
        )}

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
              padding: "8px 14px",
              marginBottom: "8px",
              borderBottom: "1px solid var(--modal-divider)"
            }}
          >
            <span style={{ display: "inline-flex", alignItems: "center", gap: "6px", fontSize: "12px" }}>
              <AlertTriangle size={14} aria-hidden="true" />
              {failedSources.length} 个资料源响应失败：{failedSummaryText}
            </span>
            <div style={{ display: "inline-flex", alignItems: "center", gap: "6px" }}>
              <button type="button" className="text-button" disabled={searching} onClick={() => void runSearch(game.id, keyword)}>
                重新搜索
              </button>
              <button
                type="button"
                className="icon-button"
                aria-label="关闭部分资料源失败提示"
                onClick={() => setDismissedPartialKey(partialKey)}
              >
                <X size={14} />
              </button>
            </div>
          </div>
        )}

        {applying && (
          <div className="metadata-applying-banner" role="status" aria-live="polite">
            <RefreshCw size={15} className="spinning" aria-hidden="true" />
            <span>
              {applyingCandidate
                ? `正在应用《${applyingCandidate.title}》的资料并下载简介与封面，请稍候…`
                : "正在保留本地资料，请稍候…"}
            </span>
          </div>
        )}

        <div className="metadata-candidate-list">
          {candidates.map((candidate) => {
            const key = `${candidate.source}-${candidate.sourceId}`;
            const isApplyingThis = applyingCandidate?.key === key;
            return (
              <button
                key={key}
                type="button"
                className={`metadata-candidate${isApplyingThis ? " is-applying" : ""}`}
                data-nsfw={isGameNsfw(game) || candidate.source === "dlsite" ? "true" : undefined} data-manual-nsfw={game.nsfw === true ? "true" : undefined}
                disabled={applying}
                aria-busy={isApplyingThis}
                onClick={() => void handleApply(candidate)}
              >
                <div className="metadata-cover">
                  {candidate.coverUrl ? (
                    <img src={thumbMediaUrl(candidate.coverUrl)} alt="" decoding="async" draggable={false} />
                  ) : (
                    <Gamepad2 size={30} />
                  )}
                </div>
                <div>
                  <strong>{candidate.title}</strong>
                  <span>原名：{candidate.originalTitle || "未知"}</span>
                  <small>
                    发售日期：{candidate.releaseDate || "未知"} · 会社：{candidate.developer || "未知"} · 来源：
                    {metadataSourceLabel(candidate.source)} · 匹配度 {Math.round(candidate.confidence * 100)}%
                  </small>
                  {isApplyingThis && <em className="metadata-applying-tag">正在应用并同步简介与封面…</em>}
                  <p>{candidate.descriptionPreview || "暂无简介预览"}</p>
                </div>
              </button>
            );
          })}
          {searching && <p className="candidate-empty">正在搜索资料候选，已等待 {elapsed} 秒…</p>}
          {!searching && candidates.length === 0 && (
            <div className="search-recovery" role={allSourcesFailed || allSourcesDisabled ? "alert" : "status"}>
              {allSourcesDisabled ? (
                <p className="provider-blocked">
                  所有基础资料源均已关闭，未发起搜索。请在「检查资料源设置」开启至少一个来源后重试，或直接手动填写。
                </p>
              ) : allSourcesFailed ? (
                <p className="provider-blocked">
                  资料搜索失败{diagnostics && diagnostics.totalSources > 0 ? `（${failedSources.length || diagnostics.totalSources}/${diagnostics.totalSources} 个资料源失败）` : ""}：
                  {failedSummaryText || error || "网络请求失败或限流"}。原有资料已保留，可重试、检查资料源与代理设置，或修改关键词。
                </p>
              ) : (
                <p>
                  没有找到匹配的作品资料。游戏和已有资料会保留。可以在上方换日文原名或英文名搜索，也可以直接手动填写。
                </p>
              )}
              <div className="search-recovery-actions">
                {(allSourcesDisabled || allSourcesFailed) && (
                  <button
                    type="button"
                    className="soft-button"
                    onClick={() => {
                      handleClose();
                      setIsThemeOpen(true, "data");
                    }}
                  >
                    检查资料源与代理设置
                  </button>
                )}
                {allSourcesFailed && (
                  <button
                    type="button"
                    className="soft-button"
                    onClick={() => void runSearch(game.id, keyword)}
                  >
                    重试搜索
                  </button>
                )}
                {game.originalTitle && (
                  <button
                    type="button"
                    className="soft-button"
                    onClick={() => {
                      setKeyword(game.originalTitle || "");
                      void runSearch(game.id, game.originalTitle || "");
                    }}
                  >
                    用日文原名搜索
                  </button>
                )}
                <button
                  type="button"
                  className="soft-button"
                  onClick={() => {
                    handleClose();
                    openEditor(game.id);
                  }}
                >
                  手动填写资料
                </button>
              </div>
            </div>
          )}
        </div>

        {reviewMode && (
          <div className="metadata-review-actions">
            <button type="button" className="soft-button" disabled={applying} onClick={() => void handleDismissReview()}>
              都不是，保留本地资料
            </button>
          </div>
        )}
      </section>
    </div>
  );
}
