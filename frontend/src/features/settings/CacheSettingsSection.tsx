import { useCallback, useEffect, useMemo, useState } from "react";
import { getLauncherApi, normalizeApiError } from "../../api/client";
import { formatBytes } from "../../domain/gameUtils";
import type { CacheStats } from "../../domain/types";
import { useLibraryStore } from "../../stores/libraryStore";
import { useUiStore } from "../../stores/uiStore";

const LIMIT_OPTIONS = [
  { label: "256 MB", bytes: 256 * 1024 * 1024 },
  { label: "512 MB", bytes: 512 * 1024 * 1024 },
  { label: "1 GB", bytes: 1024 * 1024 * 1024 },
  { label: "2 GB", bytes: 2 * 1024 * 1024 * 1024 }
];

export function CacheSettingsSection() {
  const pushErrorNotice = useUiStore((s) => s.pushErrorNotice);
  const showToast = useUiStore((s) => s.showToast);
  const games = useLibraryStore((s) => s.games);
  const hydrate = useLibraryStore((s) => s.hydrate);

  const [stats, setStats] = useState<CacheStats | null>(null);
  const [limitBytes, setLimitBytes] = useState(1024 * 1024 * 1024);
  const [busy, setBusy] = useState(false);
  const [archiving, setArchiving] = useState(false);
  const [loadError, setLoadError] = useState("");

  const remoteCoverGameCount = useMemo(
    () =>
      games.filter(
        (g) =>
          /^https?:\/\//i.test(g.coverPath || "") || /^https?:\/\//i.test(g.backgroundPath || "")
      ).length,
    [games]
  );

  const loadStats = useCallback(async () => {
    setLoadError("");
    try {
      const res = await getLauncherApi().cover.getCacheStats();
      setStats(res);
      if (res.limitBytes) setLimitBytes(res.limitBytes);
    } catch (err) {
      setLoadError(normalizeApiError(err, "读取缓存统计失败").message);
    }
  }, []);

  useEffect(() => {
    void loadStats();
  }, [loadStats]);

  async function handleLimitChange(nextLimit: number) {
    const prevLimit = limitBytes;
    setBusy(true);
    setLimitBytes(nextLimit);
    try {
      const nextStats = await getLauncherApi().cover.setCacheLimit(nextLimit);
      setStats(nextStats);
      const maybeCleanup = nextStats as CacheStats & {
        skipped?: string[];
        skipReasons?: Array<{ path: string; reason: string; details?: string }>;
      };
      const skipped = maybeCleanup.skipped ?? [];
      const skipReasons = maybeCleanup.skipReasons ?? [];
      const overTarget = nextStats.totalBytes > nextLimit;
      if (skipped.length > 0 || skipReasons.length > 0 || overTarget) {
        const reasonLines = skipReasons.slice(0, 6).map(
          (item) => `${item.path}：${item.reason}${item.details ? `（${item.details}）` : ""}`
        );
        if (reasonLines.length === 0 && skipped.length > 0) {
          reasonLines.push(...skipped.slice(0, 6));
        }
        pushErrorNotice({
          severity: "modal",
          title: `缓存上限已设为 ${formatBytes(nextLimit)}，但清理未完全达标`,
          guidance: overTarget
            ? `当前临时缓存仍为 ${formatBytes(nextStats.totalBytes)}，部分文件可能正在使用或无权删除。`
            : `共有 ${skipped.length || skipReasons.length} 个文件被跳过未能删除。`,
          details: reasonLines.length > 0 ? reasonLines.join("\n") : undefined,
          actions: [{ label: "重试清理", variant: "primary", run: () => handleClean() }]
        });
      } else {
        showToast(`缓存上限已更新为 ${formatBytes(nextLimit)}`);
      }
    } catch (err) {
      setLimitBytes(prevLimit);
      pushErrorNotice({
        title: "保存缓存上限失败",
        guidance: "已恢复原有容量上限，请重试。",
        details: normalizeApiError(err).message,
        actionLabel: "重试保存",
        onRecover: () => handleLimitChange(nextLimit)
      });
    } finally {
      setBusy(false);
    }
  }

  async function handleClean() {
    setBusy(true);
    try {
      const res = await getLauncherApi().cover.cleanCache(limitBytes);
      await loadStats();
      const skipped = res.skipped ?? [];
      const skipReasons = res.skipReasons ?? [];
      const overTarget = res.limitBytes > 0 && res.afterBytes > res.limitBytes;
      if (skipped.length > 0 || skipReasons.length > 0 || overTarget) {
        const reasonLines = skipReasons.slice(0, 6).map(
          (item) => `${item.path}：${item.reason}${item.details ? `（${item.details}）` : ""}`
        );
        if (reasonLines.length === 0 && skipped.length > 0) {
          reasonLines.push(...skipped.slice(0, 6));
        }
        pushErrorNotice({
          severity: "modal",
          title: `缓存清理部分跳过（已删 ${res.deleted.length} 个，跳过 ${skipped.length || skipReasons.length} 个）`,
          guidance: overTarget
            ? `清理后仍为 ${formatBytes(res.afterBytes)}（目标上限 ${formatBytes(res.limitBytes)}），部分文件可能被占用或受保护。`
            : "部分缓存文件未能删除，已保留原状。",
          details: reasonLines.length > 0 ? reasonLines.join("\n") : undefined,
          actions: [{ label: "重试清理", variant: "primary", run: () => handleClean() }]
        });
      } else {
        showToast(`已清理 ${res.deleted.length} 个缓存文件`);
      }
    } catch (err) {
      pushErrorNotice({
        title: "清理缓存失败",
        guidance: "请重试。",
        details: normalizeApiError(err).message,
        actionLabel: "重试清理",
        onRecover: () => handleClean()
      });
    } finally {
      setBusy(false);
    }
  }

  async function handleMigrate() {
    setBusy(true);
    try {
      const target = await getLauncherApi().cover.pickCacheFolder();
      if (!target) return;
      setStats(await getLauncherApi().cover.migrateCache(target));
      showToast("缓存目录已迁移");
    } catch (err) {
      pushErrorNotice({
        title: "迁移缓存目录失败",
        guidance: "请确认目标目录可写。",
        details: normalizeApiError(err).message,
        actionLabel: "重新选择目录",
        onRecover: () => handleMigrate()
      });
    } finally {
      setBusy(false);
    }
  }

  async function handleArchiveRemoteCovers() {
    setArchiving(true);
    try {
      const res = await getLauncherApi().cover.archiveRemoteCovers();
      await Promise.all([hydrate(), loadStats()]);
      if (res.archived === 0 && res.failed === 0) {
        showToast("当前所有封面和主图均已保存在本地");
      } else if (res.failed > 0) {
        const failureLines = (res.failures ?? []).slice(0, 8).map((item) => {
          const title = item.gameTitle ? `《${item.gameTitle}》` : item.gameId || "未知作品";
          const fieldLabel =
            item.field === "background" ? "横版主图" : item.field === "cover" ? "竖版封面" : "图片";
          return `${title}（${fieldLabel}）：${item.reason || "下载或写入失败"}${item.url ? ` [${item.url}]` : ""}`;
        });
        if ((res.failures?.length ?? 0) > 8) {
          failureLines.push(`…另有 ${res.failures!.length - 8} 项失败`);
        }
        pushErrorNotice({
          id: "archive-remote-partial",
          severity: "modal",
          title: `外链封面归档存在失败（成功 ${res.archived} 张，失败 ${res.failed} 张）`,
          guidance: "失败的图片保留原外链未被覆盖；可检查网络或代理后重试。",
          details: failureLines.length > 0 ? failureLines.join("\n") : undefined,
          actions: [{ label: "重试归档", variant: "primary", run: () => handleArchiveRemoteCovers() }]
        });
      } else {
        showToast(`已归档 ${res.archived} 张外链图片到本地（更新 ${res.updatedGames} 部游戏）`);
      }
    } catch (err) {
      pushErrorNotice({
        title: "归档外链封面失败",
        guidance: "原有封面链接未被修改，请检查网络或代理后重试。",
        details: normalizeApiError(err).message,
        actionLabel: "重试归档",
        onRecover: () => handleArchiveRemoteCovers()
      });
    } finally {
      setArchiving(false);
    }
  }

  return (
    <section className="cache-settings" aria-labelledby="cache-settings-title">
      <div className="cache-settings-head">
        <strong id="cache-settings-title">存储与缓存</strong>
        <small>清理仅释放临时封面缓存，游戏资料和已保存图片会保留。</small>
      </div>
      {loadError && (
        <p className="provider-blocked" role="alert">
          读取缓存统计失败：{loadError}{" "}
          <button type="button" className="text-button" onClick={() => void loadStats()}>
            重试读取
          </button>
        </p>
      )}
      <div className="cache-settings-stats">
        <span>
          临时缓存 <b>{stats ? formatBytes(stats.totalBytes) : "—"}</b>
          <small>{stats ? `${stats.totalFiles} 个文件` : loadError ? "读取失败" : "正在读取…"}</small>
        </span>
        <span>
          游戏资料与图片 <b>{stats ? formatBytes(stats.protectedStorage?.bytes || 0) : "—"}</b>
          <small>保留，不参与清理</small>
        </span>
      </div>
      <div className="cache-settings-location">
        <div>
          <span>存储位置</span>
          <small className="cache-settings-path" title={stats?.root}>
            {stats?.root || (loadError ? "读取失败" : "读取中…")}
          </small>
        </div>
        <button type="button" className="soft-button" disabled={busy} onClick={() => void handleMigrate()}>
          更改位置
        </button>
      </div>
      <div className="cache-settings-limit">
        <label>
          缓存容量上限
          <select value={limitBytes} disabled={busy} onChange={(e) => void handleLimitChange(Number(e.target.value))}>
            {LIMIT_OPTIONS.map((o) => (
              <option key={o.bytes} value={o.bytes}>{o.label}</option>
            ))}
          </select>
        </label>
        <button type="button" className="soft-button" disabled={busy || archiving} onClick={() => void handleClean()}>
          清理到上限
        </button>
      </div>
      <div className="cache-settings-location" style={{ marginTop: 10 }}>
        <div>
          <span>外链封面本地化归档</span>
          <small>
            {remoteCoverGameCount > 0
              ? `发现 ${remoteCoverGameCount} 部游戏仍使用网络外链图片，归档后断网或外链失效也能正常显示。`
              : "所有已下载封面均已保存在本地素材库中。"}
          </small>
        </div>
        <button
          type="button"
          className="soft-button"
          disabled={busy || archiving}
          onClick={() => void handleArchiveRemoteCovers()}
        >
          {archiving ? "归档中…" : "归档外链封面到本地"}
        </button>
      </div>
    </section>
  );
}
