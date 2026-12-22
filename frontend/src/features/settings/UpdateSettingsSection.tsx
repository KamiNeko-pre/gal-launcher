import { useEffect, useState } from "react";
import { RefreshCw, Sparkles } from "lucide-react";
import { getLauncherApi, normalizeApiError } from "../../api/client";
import { useUiStore } from "../../stores/uiStore";

export function UpdateSettingsSection() {
  const appVersion = useUiStore((s) => s.appVersion);
  const updateSettings = useUiStore((s) => s.updateSettings);
  const setUpdateSettings = useUiStore((s) => s.setUpdateSettings);
  const latestRelease = useUiStore((s) => s.latestRelease);
  const setLatestRelease = useUiStore((s) => s.setLatestRelease);
  const pendingUpdate = useUiStore((s) => s.pendingUpdate);
  const setIsUpdateModalOpen = useUiStore((s) => s.setIsUpdateModalOpen);
  const setUpdatePillDismissed = useUiStore((s) => s.setUpdatePillDismissed);
  const showToast = useUiStore((s) => s.showToast);
  const pushErrorNotice = useUiStore((s) => s.pushErrorNotice);

  const [checking, setChecking] = useState(false);
  const [statusNote, setStatusNote] = useState("");
  const [mirrorDraft, setMirrorDraft] = useState(updateSettings.customMirrorBase || "");
  const [savingMirror, setSavingMirror] = useState(false);

  useEffect(() => {
    setMirrorDraft(updateSettings.customMirrorBase || "");
  }, [updateSettings.customMirrorBase]);

  const autoCheckEnabled = updateSettings.autoCheck !== false;

  async function handleCheckNow() {
    const checkFn = getLauncherApi().window.checkForUpdates;
    if (typeof checkFn !== "function" || checking) return;
    setChecking(true);
    setStatusNote("");
    try {
      const info = await checkFn(true);
      setLatestRelease(info);
      setUpdatePillDismissed(false);
      if (info.updateAvailable) {
        setStatusNote(`发现新版本 ${info.tagName}（来源：${info.checkedSource || "GitHub"}）`);
        setIsUpdateModalOpen(true);
      } else {
        setStatusNote(`当前 v${info.currentVersion || appVersion || "2.0.0"} 已是最新版本`);
        showToast("当前已是最新版本");
      }
    } catch (err) {
      const msg = normalizeApiError(err, "检查更新失败").message;
      setStatusNote(msg);
      pushErrorNotice({
        id: "update-check-failed",
        severity: "banner",
        title: "检查更新失败",
        guidance: "你可以稍后重试，或直接打开 GitHub 发布页查看。",
        details: msg,
        actionLabel: "打开发布页",
        onRecover: async () => {
          await getLauncherApi().window.openExternalUrl("https://github.com/KamiNeko-pre/gal-launcher/releases/latest");
        }
      });
    } finally {
      setChecking(false);
    }
  }

  async function handleAutoCheckToggle(enabled: boolean) {
    const prev = autoCheckEnabled;
    setUpdateSettings({ autoCheck: enabled });
    try {
      await getLauncherApi().window.setMachinePreferences({
        update: { autoCheck: enabled }
      });
      showToast(enabled ? "已开启启动时自动检查更新" : "已关闭自动检查更新");
    } catch (err) {
      setUpdateSettings({ autoCheck: prev });
      pushErrorNotice({
        title: "保存更新设置失败",
        guidance: "已恢复原有设置，请重试。",
        details: normalizeApiError(err).message
      });
    }
  }

  async function handleSaveMirror(nextRaw: string) {
    const trimmed = nextRaw.trim();
    if (trimmed && !/^https?:\/\//i.test(trimmed)) {
      showToast("自定义镜像地址须以 http:// 或 https:// 开头");
      return;
    }
    setSavingMirror(true);
    try {
      const saved = await getLauncherApi().window.setMachinePreferences({
        update: { customMirrorBase: trimmed }
      });
      const finalVal = saved.update?.customMirrorBase || "";
      setUpdateSettings({ customMirrorBase: finalVal });
      setMirrorDraft(finalVal);
      showToast(finalVal ? "已保存自定义更新镜像源" : "已恢复默认国内加速镜像");
    } catch (err) {
      pushErrorNotice({
        title: "保存镜像源失败",
        guidance: "请检查地址格式后重试。",
        details: normalizeApiError(err).message
      });
    } finally {
      setSavingMirror(false);
    }
  }

  return (
    <div className="settings-shortcuts settings-backup-row">
      <div style={{ flex: 1, minWidth: 0 }}>
        <strong>软件版本与在线更新（v{appVersion || "2.0.0"}）</strong>
        <small>
          {statusNote
            ? statusNote
            : pendingUpdate
              ? `新版本 ${pendingUpdate.tagName} 已下载就绪，可随时重启更新`
              : latestRelease?.updateAvailable
                ? `检测到新版本 ${latestRelease.tagName}`
                : "自动优先尝试多条国内镜像源并校验 SHA-256，支持应用内一键下载更新"}
        </small>
        <label className="checkbox-line" style={{ marginTop: 8 }}>
          <input
            type="checkbox"
            checked={autoCheckEnabled}
            onChange={(e) => void handleAutoCheckToggle(e.target.checked)}
          />
          <span>启动时在后台静默检查更新</span>
        </label>
        <details className="update-settings-mirror">
          <summary>自定义 GitHub 加速镜像前缀（可选）</summary>
          <div className="update-settings-mirror-row">
            <input
              type="url"
              aria-label="自定义更新镜像前缀"
              placeholder="例如 https://gh-proxy.com/（留空使用内置多镜像自动切换）"
              value={mirrorDraft}
              onChange={(e) => setMirrorDraft(e.target.value)}
            />
            <button
              type="button"
              className="soft-button"
              disabled={savingMirror}
              onClick={() => void handleSaveMirror(mirrorDraft)}
            >
              保存
            </button>
            {updateSettings.customMirrorBase && (
              <button
                type="button"
                className="soft-button"
                disabled={savingMirror}
                onClick={() => void handleSaveMirror("")}
              >
                清空
              </button>
            )}
          </div>
        </details>
      </div>
      <div>
        {(latestRelease?.updateAvailable || pendingUpdate) && (
          <button
            type="button"
            className="play-button"
            onClick={() => setIsUpdateModalOpen(true)}
          >
            <Sparkles size={14} aria-hidden="true" />
            {pendingUpdate ? "重启完成更新" : `查看 ${latestRelease?.tagName}`}
          </button>
        )}
        <button
          type="button"
          className="soft-button"
          disabled={checking}
          onClick={() => void handleCheckNow()}
        >
          <RefreshCw size={14} aria-hidden="true" />
          {checking ? "检查中…" : "检查更新"}
        </button>
      </div>
    </div>
  );
}
