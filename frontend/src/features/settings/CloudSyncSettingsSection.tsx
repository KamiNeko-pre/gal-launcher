import { useCallback, useEffect, useRef, useState } from "react";
import { Cloud, Trash2 } from "lucide-react";
import { getLauncherApi, normalizeApiError } from "../../api/client";
import type { SaveCloudSyncSettingsRequest } from "../../domain/types";
import { useUiStore } from "../../stores/uiStore";

export function CloudSyncSettingsSection({ onDirtyChange }: { onDirtyChange?: (dirty: boolean) => void } = {}) {
  const showToast = useUiStore((s) => s.showToast);
  const pushErrorNotice = useUiStore((s) => s.pushErrorNotice);

  const [enabled, setEnabled] = useState(false);
  const [provider, setProvider] = useState<"" | "local" | "webdav">("local");
  const [localFolderPath, setLocalFolderPath] = useState("");
  const [webdavUrl, setWebdavUrl] = useState("");
  const [webdavUsername, setWebdavUsername] = useState("");
  const [webdavPassword, setWebdavPassword] = useState("");
  const [hasPassword, setHasPassword] = useState(false);
  const [autoBackupOnExit, setAutoBackupOnExit] = useState(false);
  const [autoSyncAfterBackup, setAutoSyncAfterBackup] = useState(false);
  const [maxBackupsPerGame, setMaxBackupsPerGame] = useState(10);
  const [busy, setBusy] = useState(false);
  const [purging, setPurging] = useState(false);
  const [testResult, setTestResult] = useState("");
  const [loadError, setLoadError] = useState("");
  const [ready, setReady] = useState(false);
  const [hydrated, setHydrated] = useState(false);
  const loadSeqRef = useRef(0);
  const savedSnapshotRef = useRef({
    enabled: false,
    provider: "local" as "" | "local" | "webdav",
    localFolderPath: "",
    webdavUrl: "",
    webdavUsername: "",
    autoBackupOnExit: false,
    autoSyncAfterBackup: false,
    maxBackupsPerGame: 10
  });

  const loadSettings = useCallback(async () => {
    const seq = ++loadSeqRef.current;
    setLoadError("");
    setReady(false);
    setHydrated(false);
    try {
      const res = await getLauncherApi().backup.getCloudSyncSettings();
      if (seq !== loadSeqRef.current) return;
      const next = {
        enabled: Boolean(res.enabled),
        provider: (res.provider || "local") as "" | "local" | "webdav",
        localFolderPath: res.localFolderPath || "",
        webdavUrl: res.webdavUrl || "",
        webdavUsername: res.webdavUsername || "",
        autoBackupOnExit: Boolean(res.autoBackupOnExit),
        autoSyncAfterBackup: Boolean(res.autoSyncAfterBackup),
        maxBackupsPerGame: res.maxBackupsPerGame || 10
      };
      savedSnapshotRef.current = next;
      setEnabled(next.enabled);
      setProvider(next.provider);
      setLocalFolderPath(next.localFolderPath);
      setWebdavUrl(next.webdavUrl);
      setWebdavUsername(next.webdavUsername);
      setHasPassword(Boolean(res.hasPassword));
      setAutoBackupOnExit(next.autoBackupOnExit);
      setAutoSyncAfterBackup(next.autoSyncAfterBackup);
      setMaxBackupsPerGame(next.maxBackupsPerGame);
      setReady(true);
      setHydrated(true);
    } catch (err) {
      if (seq !== loadSeqRef.current) return;
      setLoadError(normalizeApiError(err, "读取云同步设置失败").message);
      setReady(false);
      setHydrated(false);
    }
  }, []);

  useEffect(() => {
    void loadSettings();
  }, [loadSettings]);

  const isDirty =
    hydrated &&
    (enabled !== savedSnapshotRef.current.enabled ||
      provider !== savedSnapshotRef.current.provider ||
      localFolderPath.trim() !== savedSnapshotRef.current.localFolderPath ||
      webdavUrl.trim() !== savedSnapshotRef.current.webdavUrl ||
      webdavUsername.trim() !== savedSnapshotRef.current.webdavUsername ||
      webdavPassword.length > 0 ||
      autoBackupOnExit !== savedSnapshotRef.current.autoBackupOnExit ||
      autoSyncAfterBackup !== savedSnapshotRef.current.autoSyncAfterBackup ||
      (Math.max(1, Number(maxBackupsPerGame) || 10) !== savedSnapshotRef.current.maxBackupsPerGame));

  useEffect(() => {
    onDirtyChange?.(isDirty);
  }, [isDirty, onDirtyChange]);

  function buildReq(clearPassword = false): SaveCloudSyncSettingsRequest {
    return {
      enabled,
      provider,
      localFolderPath: localFolderPath.trim(),
      webdavUrl: webdavUrl.trim(),
      webdavUsername: webdavUsername.trim(),
      webdavPassword: webdavPassword || undefined,
      clearPassword,
      autoBackupOnExit,
      autoSyncAfterBackup,
      maxBackupsPerGame: Math.max(1, Number(maxBackupsPerGame) || 10)
    };
  }

  async function handlePickLocalFolder() {
    try {
      const folder = await getLauncherApi().import.pickFolder();
      if (folder) setLocalFolderPath(folder);
    } catch (err) {
      pushErrorNotice({ title: "选择同步目录失败", guidance: "请重试。", details: normalizeApiError(err).message });
    }
  }

  async function handleTest() {
    if (!ready) return;
    setBusy(true);
    setTestResult("");
    try {
      const res = await getLauncherApi().backup.testCloudSyncConnection(buildReq(false));
      setTestResult(res.ok ? `连接成功：${res.message}` : `连接失败：${res.message}`);
    } catch (err) {
      setTestResult(`连接失败：${normalizeApiError(err).message}`);
    } finally {
      setBusy(false);
    }
  }

  async function handleSave(clearPassword = false) {
    if (!ready) return;
    setBusy(true);
    try {
      const req = buildReq(clearPassword);
      const saved = await getLauncherApi().backup.saveCloudSyncSettings(req);
      savedSnapshotRef.current = {
        enabled: Boolean(saved.enabled),
        provider: (saved.provider || provider || "local") as "" | "local" | "webdav",
        localFolderPath: saved.localFolderPath ?? req.localFolderPath ?? "",
        webdavUrl: saved.webdavUrl ?? req.webdavUrl ?? "",
        webdavUsername: saved.webdavUsername ?? req.webdavUsername ?? "",
        autoBackupOnExit: Boolean(saved.autoBackupOnExit),
        autoSyncAfterBackup: Boolean(saved.autoSyncAfterBackup),
        maxBackupsPerGame: saved.maxBackupsPerGame || req.maxBackupsPerGame
      };
      setHasPassword(Boolean(saved.hasPassword));
      setWebdavPassword("");
      showToast("云同步与自动备份设置已保存");
    } catch (err) {
      pushErrorNotice({
        title: "保存云同步设置失败",
        guidance: "请检查网址或目录权限。",
        details: normalizeApiError(err).message,
        actionLabel: "重试保存",
        onRecover: () => handleSave(clearPassword)
      });
    } finally {
      setBusy(false);
    }
  }

  async function handlePurgeOrphans() {
    setPurging(true);
    try {
      const count = await getLauncherApi().backup.purgeOrphanAssets();
      showToast(count > 0 ? `已清理 ${count} 个未引用的孤儿封面素材` : "没有需要清理的孤儿素材");
    } catch (err) {
      pushErrorNotice({
        title: "清理孤儿素材失败",
        guidance: "请重试。",
        details: normalizeApiError(err).message,
        actionLabel: "重试清理",
        onRecover: () => handlePurgeOrphans()
      });
    } finally {
      setPurging(false);
    }
  }

  return (
    <section className="cache-settings" aria-labelledby="cloud-sync-title">
      <div className="cache-settings-head">
        <strong id="cloud-sync-title"><Cloud size={15} /> 存档自动备份与云同步</strong>
        <small>支持本地同步目录（OneDrive/网盘盘符）或 WebDAV（坚果云需使用第三方应用密码）。</small>
      </div>
      {loadError && (
        <p className="provider-blocked" role="alert">
          读取云同步设置失败：{loadError}（已锁定编辑，避免空白配置覆盖现有凭据）{" "}
          <button type="button" className="text-button" onClick={() => void loadSettings()}>
            重试加载
          </button>
        </p>
      )}

      <label className="display-setting-row">
        <input type="checkbox" checked={autoBackupOnExit} disabled={!ready || busy} onChange={(e) => setAutoBackupOnExit(e.target.checked)} />
        <span>退出游戏自动备份存档<small>在配置了存档路径的游戏退出后静默创建快照</small></span>
      </label>

      <div className="cache-settings-limit">
        <label>
          单作品自动备份保留上限
          <input
            type="number"
            min={1}
            max={100}
            value={maxBackupsPerGame}
            disabled={!ready || busy}
            onChange={(e) => setMaxBackupsPerGame(Number(e.target.value))}
          />
        </label>
        <label className="display-setting-row">
          <input type="checkbox" checked={enabled} disabled={!ready || busy} onChange={(e) => setEnabled(e.target.checked)} />
          <span>启用云端同步</span>
        </label>
      </div>

      <div className="cloud-sync-fields">
        <label>
          同步方式
          <select value={provider} disabled={!ready || busy} onChange={(e) => setProvider(e.target.value as "local" | "webdav")}>
            <option value="local">本地同步目录</option>
            <option value="webdav">WebDAV</option>
          </select>
        </label>

        {provider === "local" ? (
          <div className="archive-path-row">
            <input
              value={localFolderPath}
              disabled={!ready || busy}
              onChange={(e) => setLocalFolderPath(e.target.value)}
              placeholder="本地同步目录（如 D:\OneDrive\GalSaves）"
              aria-label="本地同步目录"
            />
            <button type="button" className="soft-button" disabled={!ready || busy} onClick={() => void handlePickLocalFolder()}>选择目录</button>
          </div>
        ) : (
          <div className="cloud-webdav-grid">
            <input
              value={webdavUrl}
              disabled={!ready || busy}
              onChange={(e) => setWebdavUrl(e.target.value)}
              placeholder="WebDAV 网址（如 https://dav.jianguoyun.com/dav/gal-saves/）"
              aria-label="WebDAV 网址"
            />
            <input
              value={webdavUsername}
              disabled={!ready || busy}
              onChange={(e) => setWebdavUsername(e.target.value)}
              placeholder="账号"
              aria-label="WebDAV 账号"
            />
            <input
              type="password"
              value={webdavPassword}
              disabled={!ready || busy}
              onChange={(e) => setWebdavPassword(e.target.value)}
              placeholder={hasPassword ? "已加密保存密码（留空保持不变）" : "应用密码"}
              aria-label="WebDAV 应用密码"
            />
          </div>
        )}

        <label className="display-setting-row">
          <input type="checkbox" checked={autoSyncAfterBackup} disabled={!ready || busy} onChange={(e) => setAutoSyncAfterBackup(e.target.checked)} />
          <span>备份后自动推送到云端</span>
        </label>

        <div className="cloud-sync-actions">
          <button type="button" className="soft-button" disabled={!ready || busy} onClick={() => void handleTest()}>测试连接</button>
          <button type="button" className="play-button" disabled={!ready || busy} onClick={() => void handleSave(false)}>保存云同步设置</button>
          {hasPassword && provider === "webdav" && (
            <button type="button" className="soft-button" disabled={!ready || busy} onClick={() => void handleSave(true)}>清除已存密码</button>
          )}
        </div>
        {testResult && <small className="sheet-hint">{testResult}</small>}
        {isDirty && (
          <p className="settings-dirty-hint" role="status">
            云同步配置有未保存的改动，请点击「保存云同步设置」生效。
          </p>
        )}
      </div>

      <div className="cache-settings-location" style={{ marginTop: 12 }}>
        <div>
          <span>清理孤儿封面素材</span>
          <small>删除未被游戏库或最近移除引用的旧版图片文件</small>
        </div>
        <button type="button" className="soft-button" disabled={purging} onClick={() => void handlePurgeOrphans()}>
          <Trash2 size={14} /> {purging ? "清理中…" : "清理孤儿封面素材"}
        </button>
      </div>
    </section>
  );
}
