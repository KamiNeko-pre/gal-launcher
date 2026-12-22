import { useState } from "react";
import { Download, ExternalLink, FolderOpen, RefreshCw, Sparkles, X } from "lucide-react";
import { getLauncherApi, normalizeApiError } from "../../api/client";
import { useSessionStore } from "../../stores/sessionStore";
import { useUiStore } from "../../stores/uiStore";

function formatUpdateBytes(bytes?: number): string {
  if (!bytes || bytes <= 0) return "";
  if (bytes >= 1024 * 1024) return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
  if (bytes >= 1024) return `${Math.round(bytes / 1024)} KB`;
  return `${bytes} B`;
}

function formatDateLabel(raw?: string): string {
  if (!raw) return "";
  const d = new Date(raw);
  if (Number.isNaN(d.getTime())) return raw;
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
}

export function UpdateModal() {
  const isOpen = useUiStore((s) => s.isUpdateModalOpen);
  const setIsOpen = useUiStore((s) => s.setIsUpdateModalOpen);
  const appVersion = useUiStore((s) => s.appVersion);
  const updateSettings = useUiStore((s) => s.updateSettings);
  const setUpdateSettings = useUiStore((s) => s.setUpdateSettings);
  const latestRelease = useUiStore((s) => s.latestRelease);
  const pendingUpdate = useUiStore((s) => s.pendingUpdate);
  const setPendingUpdate = useUiStore((s) => s.setPendingUpdate);
  const updateProgress = useUiStore((s) => s.updateProgress);
  const setUpdateProgress = useUiStore((s) => s.setUpdateProgress);
  const updateBusy = useUiStore((s) => s.updateBusy);
  const setUpdateBusy = useUiStore((s) => s.setUpdateBusy);
  const updatePillDismissed = useUiStore((s) => s.updatePillDismissed);
  const setUpdatePillDismissed = useUiStore((s) => s.setUpdatePillDismissed);
  const showToast = useUiStore((s) => s.showToast);

  const activeSessionCount = useSessionStore((s) => Object.keys(s.activeSessions).length);

  const [errorMessage, setErrorMessage] = useState("");
  const [applying, setApplying] = useState(false);

  const hasAvailableUpdate = Boolean(latestRelease?.updateAvailable);
  const isIgnored = Boolean(
    latestRelease?.tagName &&
      updateSettings.ignoredVersion &&
      latestRelease.tagName.toLowerCase() === updateSettings.ignoredVersion.toLowerCase()
  );
  const showFloatingPill =
    !isOpen &&
    !updatePillDismissed &&
    (Boolean(pendingUpdate) || (hasAvailableUpdate && !isIgnored));

  async function handleDownload() {
    const targetRelease = useUiStore.getState().latestRelease;
    if (!targetRelease || useUiStore.getState().updateBusy) return;
    const downloadFn = getLauncherApi().window.downloadUpdate;
    if (typeof downloadFn !== "function") return;
    setErrorMessage("");
    setUpdateBusy(true);
    setUpdateProgress({
      stage: "downloading",
      percent: 0,
      message: "正在连接国内加速镜像下载更新包…"
    });
    try {
      const result = await downloadFn(targetRelease);
      setPendingUpdate(result);
      setUpdateProgress({
        stage: "ready",
        sourceLabel: result.sourceLabel,
        percent: 100,
        message: `已通过 ${result.sourceLabel} 下载并校验完成`
      });
    } catch (err) {
      const msg = normalizeApiError(err, "更新下载失败").message;
      if (msg.includes("已取消")) {
        setUpdateProgress(null);
        showToast("已取消更新下载");
      } else {
        setErrorMessage(msg);
        if (!useUiStore.getState().isUpdateModalOpen) {
          useUiStore.getState().setUpdateProgress({
            stage: "error",
            message: msg
          });
          useUiStore.getState().pushErrorNotice({
            id: "update-download-failed",
            severity: "modal",
            title: "更新下载失败",
            guidance: "更新窗口已关闭，下载过程中出现错误。你可以重新打开更新窗口或重试下载。",
            details: msg,
            actions: [
              {
                label: "重试下载",
                variant: "primary",
                run: () => handleDownload()
              },
              {
                label: "打开更新弹窗",
                variant: "secondary",
                run: () => {
                  useUiStore.getState().setIsUpdateModalOpen(true);
                }
              }
            ]
          });
        }
      }
    } finally {
      setUpdateBusy(false);
    }
  }

  async function handleCancelDownload() {
    const cancelFn = getLauncherApi().window.cancelUpdateDownload;
    if (typeof cancelFn !== "function") return;
    try {
      await cancelFn();
    } catch (err) {
      const msg = normalizeApiError(err, "取消更新下载失败").message;
      useUiStore.getState().pushErrorNotice({
        id: "update-cancel-failed",
        severity: "modal",
        title: "取消更新下载失败",
        guidance: "下载可能仍在继续或已完成，请稍后重试。",
        details: msg,
        actions: [{ label: "重试取消", variant: "primary", run: () => handleCancelDownload() }]
      });
    }
  }

  async function handleApplyAndRestart() {
    if (!pendingUpdate || applying) return;
    const applyFn = getLauncherApi().window.applyUpdateAndRestart;
    if (typeof applyFn !== "function") return;
    setErrorMessage("");
    setApplying(true);
    try {
      const res = await applyFn(pendingUpdate.stagedExePath);
      if (res.manualRequired && res.downloadDir) {
        setPendingUpdate({
          ...pendingUpdate,
          canAutoReplace: false,
          manualOnlyReason: res.message
        });
        showToast(res.message);
      } else if (res.applied) {
        showToast(res.message || "更新已完成，正在重启…");
      }
    } catch (err) {
      setErrorMessage(normalizeApiError(err, "应用更新失败").message);
    } finally {
      setApplying(false);
    }
  }

  async function handleIgnoreVersion() {
    if (!latestRelease?.tagName) return;
    const tag = latestRelease.tagName;
    const prevIgnored = updateSettings.ignoredVersion;
    const prevDismissed = updatePillDismissed;
    const prevOpen = isOpen;
    setUpdateSettings({ ignoredVersion: tag });
    setUpdatePillDismissed(true);
    setIsOpen(false);
    try {
      await getLauncherApi().window.setMachinePreferences({
        update: { ignoredVersion: tag }
      });
      showToast(`已忽略 ${tag}，后续新版本仍会提醒`);
    } catch (err) {
      setUpdateSettings({ ignoredVersion: prevIgnored });
      setUpdatePillDismissed(prevDismissed);
      setIsOpen(prevOpen);
      const msg = normalizeApiError(err, "保存忽略版本失败").message;
      useUiStore.getState().pushErrorNotice({
        id: "update-ignore-failed",
        severity: "modal",
        title: "忽略此版本失败",
        guidance: "未能保存忽略偏好，已恢复原更新提示状态，请重试。",
        details: msg,
        actions: [{ label: "重试忽略", variant: "primary", run: () => handleIgnoreVersion() }]
      });
    }
  }

  async function handleOpenReleasePage() {
    const url = latestRelease?.releaseUrl || "https://github.com/KamiNeko-pre/gal-launcher/releases/latest";
    try {
      await getLauncherApi().window.openExternalUrl(url);
    } catch (err) {
      setErrorMessage(normalizeApiError(err, "无法打开发布页面").message);
    }
  }

  async function handleOpenDownloadDir() {
    const dir = pendingUpdate?.downloadDir;
    if (!dir) return;
    try {
      await getLauncherApi().window.openPath(dir);
    } catch (err) {
      setErrorMessage(normalizeApiError(err, "无法打开更新目录").message);
    }
  }

  const versionLabel = pendingUpdate?.tagName || latestRelease?.tagName || "";
  const currentLabel = latestRelease?.currentVersion || appVersion || "2.0.0";
  const progressPct = Math.max(0, Math.min(100, updateProgress?.percent ?? 0));
  const isReady = Boolean(pendingUpdate && (!latestRelease || pendingUpdate.version === latestRelease.latestVersion));

  const effectiveRelease = latestRelease ?? (pendingUpdate
    ? {
        currentVersion: appVersion || "2.0.0",
        latestVersion: pendingUpdate.version,
        tagName: pendingUpdate.tagName,
        name: `新版本 ${pendingUpdate.tagName}`,
        releaseUrl: `https://github.com/KamiNeko-pre/gal-launcher/releases/tag/${pendingUpdate.tagName}`,
        assetName: "Gal-Launcher.exe",
        downloadUrl: "",
        updateAvailable: true,
        checkedSource: pendingUpdate.sourceLabel,
        checkedAt: "",
        canAutoReplace: pendingUpdate.canAutoReplace
      }
    : null);

  return (
    <>
      {showFloatingPill && (
        <div className="update-available-pill" role="status" aria-live="polite">
          <button
            type="button"
            className="update-available-pill-main"
            onClick={() => {
              setErrorMessage("");
              setIsOpen(true);
            }}
          >
            <Sparkles size={14} aria-hidden="true" />
            <span>
              {pendingUpdate ? `新版本 ${versionLabel} 已就绪 · 点击重启更新` : `发现新版本 ${versionLabel} · 查看更新`}
            </span>
          </button>
          <button
            type="button"
            className="update-available-pill-close"
            aria-label="暂时收起更新提示"
            title="暂时收起"
            onClick={() => setUpdatePillDismissed(true)}
          >
            <X size={13} aria-hidden="true" />
          </button>
        </div>
      )}

      {isOpen && effectiveRelease && (
        <div
          className="modal-backdrop"
          onClick={(e) => {
            if (e.target === e.currentTarget && !applying) {
              setIsOpen(false);
            }
          }}
        >
          <section className="modal update-modal" role="dialog" aria-modal="true" aria-labelledby="app-update-title">
            <div className="modal-header">
              <h2 id="app-update-title">{effectiveRelease.name || `发现新版本 ${effectiveRelease.tagName}`}</h2>
              <button
                type="button"
                className="icon-button"
                aria-label="关闭更新窗口"
                disabled={applying}
                onClick={() => setIsOpen(false)}
              >
                <X size={18} />
              </button>
            </div>

            <div className="update-modal-body">
              <div className="update-version-row">
                <div className="update-version-badges">
                  <span className="update-version-chip">当前 v{currentLabel}</span>
                  <span aria-hidden="true">→</span>
                  <span className="update-version-chip is-new">最新 {effectiveRelease.tagName}</span>
                  {effectiveRelease.size ? (
                    <span className="update-source-meta">{formatUpdateBytes(effectiveRelease.size)}</span>
                  ) : null}
                </div>
                <span className="update-source-meta">
                  {[formatDateLabel(effectiveRelease.publishedAt), effectiveRelease.checkedSource]
                    .filter(Boolean)
                    .join(" · ")}
                </span>
              </div>

              {effectiveRelease.notes && <div className="update-notes-box">{effectiveRelease.notes}</div>}

              {(updateBusy || (updateProgress && updateProgress.stage !== "checking" && updateProgress.stage !== "cancelled")) && (
                <div className="update-progress-box" aria-live="polite">
                  <div className="update-progress-head">
                    <span>
                      {updateProgress?.message || "正在下载更新…"}
                      {updateProgress?.downloadedBytes
                        ? ` (${formatUpdateBytes(updateProgress.downloadedBytes)}${
                            updateProgress.totalBytes ? ` / ${formatUpdateBytes(updateProgress.totalBytes)}` : ""
                          })`
                        : ""}
                    </span>
                    <strong>{progressPct}%</strong>
                  </div>
                  <div className="update-progress-track">
                    <div className="update-progress-fill" style={{ width: `${progressPct}%` }} />
                  </div>
                </div>
              )}

              {isReady && activeSessionCount > 0 && (
                <div className="update-alert-box" role="alert">
                  当前有 {activeSessionCount} 款游戏正在运行。建议先退出游戏再点击「立即重启并更新」，以免中断本局游玩时长统计。
                </div>
              )}

              {isReady && pendingUpdate && !pendingUpdate.canAutoReplace && (
                <div className="update-alert-box" role="status">
                  {pendingUpdate.manualOnlyReason ||
                    "当前程序所在目录不支持自动覆盖，请打开更新目录后关闭启动器手动替换。"}
                </div>
              )}

              {errorMessage && (
                <div className="update-alert-box is-error" role="alert">
                  {errorMessage}
                </div>
              )}
            </div>

            <div className="update-modal-actions">
              <div className="update-modal-actions-group">
                {!updateBusy && !isReady && (
                  <button type="button" className="soft-button" onClick={() => void handleIgnoreVersion()}>
                    忽略此版本
                  </button>
                )}
                <button type="button" className="soft-button" onClick={() => void handleOpenReleasePage()}>
                  <ExternalLink size={14} aria-hidden="true" /> 打开发布页
                </button>
              </div>

              <div className="update-modal-actions-group">
                {updateBusy ? (
                  <button type="button" className="soft-button" onClick={() => void handleCancelDownload()}>
                    取消下载
                  </button>
                ) : isReady && pendingUpdate ? (
                  pendingUpdate.canAutoReplace ? (
                    <>
                      <button
                        type="button"
                        className="soft-button"
                        disabled={applying}
                        onClick={() => setIsOpen(false)}
                      >
                        稍后重启
                      </button>
                      <button
                        type="button"
                        className="play-button"
                        disabled={applying || activeSessionCount > 0}
                        onClick={() => void handleApplyAndRestart()}
                      >
                        <RefreshCw size={15} aria-hidden="true" />
                        {applying ? "正在应用更新…" : "立即重启并更新"}
                      </button>
                    </>
                  ) : (
                    <button type="button" className="play-button" onClick={() => void handleOpenDownloadDir()}>
                      <FolderOpen size={15} aria-hidden="true" /> 打开更新目录
                    </button>
                  )
                ) : (
                  <button type="button" className="play-button" onClick={() => void handleDownload()}>
                    <Download size={15} aria-hidden="true" />
                    {errorMessage ? "重试下载" : "立即下载并更新"}
                  </button>
                )}
              </div>
            </div>
          </section>
        </div>
      )}
    </>
  );
}
