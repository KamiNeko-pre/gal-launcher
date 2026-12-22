import { useEffect, useRef, useState } from "react";
import { AlertCircle, ChevronDown, ChevronUp, Loader2, RefreshCw, X } from "lucide-react";
import { getLauncherApi, normalizeApiError } from "../../api/client";
import { resolveDisplayTitle } from "../../domain/displayTitle";
import { useFilterStore } from "../../stores/filterStore";
import { useLibraryStore } from "../../stores/libraryStore";
import { useTaskStore } from "../../stores/taskStore";
import { useUiStore } from "../../stores/uiStore";

/** Lightweight main-screen banner surfacing background metadata scraping progress, reviews, and per-game failure recovery. */
export function MetadataQueueBanner() {
  const metadataQueue = useTaskStore((s) => s.metadataQueue);
  const setMetadataQueueSnapshot = useTaskStore((s) => s.setMetadataQueueSnapshot);
  const gamesById = useLibraryStore((s) => s.gamesById);
  const displayTitlePreference = useFilterStore((s) => s.displayTitlePreference);
  const openMetadataPicker = useUiStore((s) => s.openMetadataPicker);
  const showToast = useUiStore((s) => s.showToast);

  const [collapsed, setCollapsed] = useState(false);
  const [failuresExpanded, setFailuresExpanded] = useState(true);
  const [dismissed, setDismissed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [retryingGameId, setRetryingGameId] = useState<string | null>(null);
  const [dismissingGameId, setDismissingGameId] = useState<string | null>(null);
  const [bannerError, setBannerError] = useState("");
  const syncedMissingTasksRef = useRef(false);

  const { summary, tasksById } = metadataQueue;
  const tasks = Object.values(tasksById);
  const reviewTasks = tasks.filter((t) => t.status === "review");
  const unmatchedTasks = tasks.filter((t) => t.status === "unmatched");
  const failedTasks = tasks.filter((t) => t.status === "failed");
  const actionableTasks = tasks.filter(
    (t) => t.status === "failed" || t.status === "unmatched" || t.status === "review"
  );

  const processingCount = summary.processing ?? 0;
  const pendingCount = summary.pending ?? 0;
  const isCancelled = Boolean(summary.cancelled);
  const activeCount = isCancelled ? processingCount : processingCount + pendingCount;
  const remainingCount = processingCount + pendingCount;
  const reviewCount = Math.max(summary.review ?? 0, reviewTasks.length);
  const unmatchedCount = Math.max(summary.unmatched ?? 0, unmatchedTasks.length);
  const failedCount = Math.max(summary.failed ?? 0, failedTasks.length);
  const total = Math.max(summary.total ?? 0, summary.processed ?? 0);
  const processed = summary.processed ?? 0;
  const canDismiss = isCancelled || activeCount === 0;

  const queueError = metadataQueue.error || "";
  const hasVisibleWork =
    activeCount > 0 ||
    (isCancelled && pendingCount > 0) ||
    reviewCount > 0 ||
    unmatchedCount > 0 ||
    failedCount > 0 ||
    Boolean(queueError);

  useEffect(() => {
    if (!isCancelled && activeCount > 0 && dismissed) {
      setDismissed(false);
    }
  }, [isCancelled, activeCount, dismissed]);

  useEffect(() => {
    const missingDetails =
      failedCount > failedTasks.length ||
      unmatchedCount > unmatchedTasks.length ||
      reviewCount > reviewTasks.length;
    if (missingDetails && !syncedMissingTasksRef.current) {
      syncedMissingTasksRef.current = true;
      void getLauncherApi()
        .metadata.getMetadataQueue()
        .then((snapshot) => setMetadataQueueSnapshot(snapshot.summary, snapshot.tasks))
        .catch((err) => {
          setBannerError(normalizeApiError(err, "读取失败任务明细失败").message);
        });
    } else if (failedCount === 0 && unmatchedCount === 0 && reviewCount === 0) {
      syncedMissingTasksRef.current = false;
    }
  }, [failedCount, failedTasks.length, unmatchedCount, unmatchedTasks.length, reviewCount, reviewTasks.length, setMetadataQueueSnapshot]);

  if (!hasVisibleWork || (canDismiss && dismissed)) {
    return null;
  }

  const percent = total > 0 ? Math.min(100, Math.round((processed / total) * 100)) : 0;

  async function refreshSnapshot() {
    const snapshot = await getLauncherApi().metadata.getMetadataQueue();
    setMetadataQueueSnapshot(snapshot.summary, snapshot.tasks);
    return snapshot;
  }

  async function handleOpenReview() {
    setBannerError("");
    if (reviewTasks[0]) {
      openMetadataPicker(reviewTasks[0].gameId, true);
      return;
    }
    setBusy(true);
    try {
      const snapshot = await refreshSnapshot();
      const next = snapshot.tasks.find((t) => t.status === "review");
      if (next) openMetadataPicker(next.gameId, true);
      else showToast("当前没有待确认的资料任务");
    } catch (error) {
      setBannerError(normalizeApiError(error, "读取待确认资料失败").message);
    } finally {
      setBusy(false);
    }
  }

  async function handleRetrySingle(gameId: string) {
    setBannerError("");
    setRetryingGameId(gameId);
    try {
      await getLauncherApi().metadata.enqueueMetadata([gameId]);
      await refreshSnapshot().catch((refreshErr) => {
        setBannerError(normalizeApiError(refreshErr, "刷新资料队列状态失败").message);
      });
      const game = gamesById[gameId];
      const title = game ? resolveDisplayTitle(game, displayTitlePreference) : gameId;
      showToast(`已重新匹配《${title}》的资料`);
    } catch (error) {
      setBannerError(normalizeApiError(error, "重试单条资料任务失败").message);
    } finally {
      setRetryingGameId(null);
    }
  }

  async function handleDismissTask(gameId: string) {
    setBannerError("");
    setDismissingGameId(gameId);
    try {
      const api = getLauncherApi().metadata;
      if (typeof api.dismissMetadataTask === "function") {
        await api.dismissMetadataTask(gameId);
      } else {
        await api.resolveMetadataReview(gameId, { kind: "dismiss" });
      }
      await refreshSnapshot().catch((refreshErr) => {
        setBannerError(normalizeApiError(refreshErr, "刷新资料队列状态失败").message);
      });
      const game = gamesById[gameId];
      const title = game ? resolveDisplayTitle(game, displayTitlePreference) : gameId;
      showToast(`已忽略并保留《${title}》的本地资料`);
    } catch (error) {
      setBannerError(normalizeApiError(error, "忽略资料任务失败").message);
    } finally {
      setDismissingGameId(null);
    }
  }

  async function handleRetryFailures() {
    setBannerError("");
    setBusy(true);
    try {
      const retried = await getLauncherApi().metadata.retryMetadataFailures();
      await refreshSnapshot().catch((refreshErr) => {
        setBannerError(normalizeApiError(refreshErr, "刷新资料队列状态失败").message);
      });
      showToast(retried.length > 0 ? `已重新入队 ${retried.length} 个失败任务` : "没有需要重试的失败任务");
    } catch (error) {
      setBannerError(normalizeApiError(error, "重试资料补全失败").message);
    } finally {
      setBusy(false);
    }
  }

  async function handleCancelQueue() {
    setBannerError("");
    setBusy(true);
    try {
      const nextSummary = await getLauncherApi().metadata.cancelMetadataQueue();
      setMetadataQueueSnapshot(nextSummary, Object.values(useTaskStore.getState().metadataQueue.tasksById));
      showToast("已取消后台资料匹配，可关闭浮窗后按需手动补全");
    } catch (error) {
      setBannerError(normalizeApiError(error, "取消资料匹配失败").message);
    } finally {
      setBusy(false);
    }
  }

  async function handleResumeQueue() {
    setBannerError("");
    setBusy(true);
    try {
      const nextSummary = await getLauncherApi().metadata.resumeMetadataQueue();
      setDismissed(false);
      setMetadataQueueSnapshot(nextSummary, Object.values(useTaskStore.getState().metadataQueue.tasksById));
      showToast("已继续后台资料匹配");
    } catch (error) {
      setBannerError(normalizeApiError(error, "继续资料匹配失败").message);
    } finally {
      setBusy(false);
    }
  }

  return (
    <aside
      className={`metadata-queue-banner ${collapsed ? "collapsed" : ""}`}
      role="status"
      aria-live="polite"
      aria-label="后台资料刮削队列"
    >
      <div className="metadata-queue-head">
        <span className="metadata-queue-title">
          {!isCancelled && activeCount > 0 ? (
            <Loader2 size={14} className="spinning" aria-hidden="true" />
          ) : isCancelled || failedCount > 0 ? (
            <AlertCircle size={14} aria-hidden="true" />
          ) : (
            <RefreshCw size={14} aria-hidden="true" />
          )}
          <strong>
            {!isCancelled && activeCount > 0
              ? `正在匹配资料 (${processed}/${total})`
              : isCancelled
                ? processingCount > 0
                  ? `已取消匹配 (${processingCount} 项收尾中，剩余 ${pendingCount} 项)`
                  : pendingCount > 0
                    ? `已取消匹配 (剩余 ${pendingCount} 项待手动补全)`
                    : failedCount > 0
                      ? `已取消匹配 (${failedCount} 项失败)`
                      : "已取消资料匹配"
                : failedCount > 0
                  ? `资料匹配部分失败 (${failedCount} 项)`
                  : unmatchedCount > 0
                    ? `资料匹配未找到 (${unmatchedCount} 项)`
                    : "资料匹配需要处理"}
          </strong>
        </span>
        <div className="metadata-queue-head-actions">
          <button
            type="button"
            className="metadata-queue-icon-btn"
            aria-label={collapsed ? "展开资料队列" : "收起资料队列"}
            onClick={() => setCollapsed((v) => !v)}
          >
            {collapsed ? <ChevronUp size={14} /> : <ChevronDown size={14} />}
          </button>
          {canDismiss && (
            <button
              type="button"
              className="metadata-queue-icon-btn"
              aria-label="关闭资料队列提示"
              onClick={() => setDismissed(true)}
            >
              <X size={14} />
            </button>
          )}
        </div>
      </div>

      {!collapsed && (
        <div className="metadata-queue-body">
          {activeCount > 0 && (
            <div className="metadata-queue-progress">
              <div className="metadata-queue-progress-track">
                <div className="metadata-queue-progress-fill" style={{ width: `${percent}%` }} />
              </div>
              <small>{isCancelled ? `剩余 ${remainingCount} 项（已停止领取新任务）` : `剩余 ${remainingCount} 项`}</small>
            </div>
          )}

          <div className="metadata-queue-counts">
            {summary.autoCompleted > 0 && <span>已自动补全 {summary.autoCompleted}</span>}
            {reviewCount > 0 && <span>待确认 {reviewCount}</span>}
            {unmatchedCount > 0 && <span>未匹配 {unmatchedCount}</span>}
            {failedCount > 0 && <span>失败 {failedCount}</span>}
            {isCancelled && pendingCount > 0 && <span>未开始 {pendingCount}</span>}
          </div>

          {(bannerError || queueError) && (
            <div className="provider-blocked" role="alert" style={{ marginTop: 0, display: "flex", justifyContent: "space-between", gap: 6, alignItems: "center" }}>
              <span>{bannerError || queueError}</span>
              <button
                type="button"
                className="text-button"
                aria-label="关闭队列操作错误"
                onClick={() => {
                  setBannerError("");
                  useTaskStore.getState().setMetadataQueueError(null);
                }}
              >
                关闭
              </button>
            </div>
          )}

          {actionableTasks.length > 0 && (
            <div style={{ display: "grid", gap: "6px" }}>
              <button
                type="button"
                className="text-button"
                style={{ justifySelf: "start", fontSize: "12px" }}
                aria-expanded={failuresExpanded}
                onClick={() => setFailuresExpanded((v) => !v)}
              >
                {failuresExpanded ? "收起待处理明细" : `展开待处理明细 (${actionableTasks.length})`}
              </button>
              {failuresExpanded && (
                <ul
                  aria-label={failedTasks.length > 0 ? "资料匹配失败明细" : "资料匹配待处理明细"}
                  style={{
                    listStyle: "none",
                    margin: 0,
                    padding: 0,
                    display: "grid",
                    gap: "6px",
                    maxHeight: "180px",
                    overflowY: "auto"
                  }}
                >
                  {actionableTasks.map((task) => {
                    const game = gamesById[task.gameId];
                    const gameTitle = game ? resolveDisplayTitle(game, displayTitlePreference) : task.gameId;
                    const statusReason: "unmatched" | "failed" | "review" =
                      task.status === "unmatched"
                        ? "unmatched"
                        : task.status === "review"
                          ? "review"
                          : "failed";
                    const reason =
                      statusReason === "unmatched"
                        ? "未找到高置信度匹配，请改用日文原名/链接手动搜索或保留本地资料"
                        : statusReason === "review"
                          ? "发现多条相近候选，请确认正确作品或保留本地资料"
                          : task.error?.message || "资料源请求失败，请检查网络或代理设置";
                    const isRetryingThis = retryingGameId === task.gameId;
                    const isDismissingThis = dismissingGameId === task.gameId;
                    const rowBusy = busy || isRetryingThis || isDismissingThis;
                    return (
                      <li
                        key={task.id}
                        style={{
                          display: "grid",
                          gap: "4px",
                          padding: "6px 8px",
                          borderRadius: "8px",
                          border: "1px solid var(--glass-border)",
                          background: "var(--modal-control-bg)"
                        }}
                      >
                        <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", gap: "8px" }}>
                          <strong style={{ fontSize: "12px", overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>
                            {gameTitle}
                          </strong>
                          <div style={{ display: "inline-flex", gap: "4px", flexShrink: 0 }}>
                            <button
                              type="button"
                              className="text-button"
                              disabled={rowBusy}
                              onClick={() =>
                                openMetadataPicker(task.gameId, statusReason === "review", {
                                  reason: statusReason,
                                  message: reason
                                })
                              }
                            >
                              {statusReason === "failed" ? "手动匹配" : "手动搜索"}
                            </button>
                            <button
                              type="button"
                              className="text-button"
                              disabled={rowBusy}
                              onClick={() => void handleRetrySingle(task.gameId)}
                            >
                              {isRetryingThis ? "重试中…" : "重试"}
                            </button>
                            <button
                              type="button"
                              className="text-button"
                              disabled={rowBusy}
                              onClick={() => void handleDismissTask(task.gameId)}
                            >
                              {isDismissingThis ? "处理中…" : "忽略/保留本地"}
                            </button>
                          </div>
                        </div>
                        <small style={{ color: statusReason === "failed" ? "var(--modal-danger-text, #f87171)" : "var(--text-muted, inherit)", fontSize: "11px", overflowWrap: "anywhere" }}>
                          {reason}
                        </small>
                      </li>
                    );
                  })}
                </ul>
              )}
            </div>
          )}

          <div className="metadata-queue-actions">
            {reviewCount > 0 && (
              <button type="button" disabled={busy} onClick={() => void handleOpenReview()}>
                确认待匹配 ({reviewCount})
              </button>
            )}
            {failedCount > 0 && (
              <button type="button" title="重试全部失败" disabled={busy} onClick={() => void handleRetryFailures()}>
                重试失败 ({failedCount})
              </button>
            )}
            {failedCount > 0 && (
              <button
                type="button"
                disabled={busy}
                onClick={() => useUiStore.getState().setIsThemeOpen(true, "data")}
              >
                检查资料源设置
              </button>
            )}
            {!isCancelled && activeCount > 0 && (
              <button type="button" disabled={busy} onClick={() => void handleCancelQueue()}>
                取消队列
              </button>
            )}
            {isCancelled && pendingCount > 0 && (
              <button type="button" disabled={busy} onClick={() => void handleResumeQueue()}>
                继续匹配 ({pendingCount})
              </button>
            )}
          </div>
        </div>
      )}
    </aside>
  );
}
