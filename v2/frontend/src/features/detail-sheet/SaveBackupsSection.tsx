import { useCallback, useEffect, useRef, useState } from "react";
import { Archive, CloudDownload, CloudUpload, Edit3, Pin, PinOff, RotateCcw, Trash2 } from "lucide-react";
import { getLauncherApi, normalizeApiError } from "../../api/client";
import { formatDate } from "../../domain/gameUtils";
import type { Game, SaveBackup, SavePathCandidate } from "../../domain/types";
import { useLibraryStore } from "../../stores/libraryStore";
import { useUiStore } from "../../stores/uiStore";
import { ArchiveGamePanel } from "./ArchiveGamePanel";

const REASON_LABELS: Record<SaveBackup["reason"], string> = {
  manual: "手动备份",
  "before-restore": "恢复前快照",
  "auto-exit": "退出自动备份",
  archive: "封存终版",
  "cloud-pull": "云端拉取"
};

export function SaveBackupsSection({ game }: { game: Game }) {
  const pushErrorNotice = useUiStore((s) => s.pushErrorNotice);
  const showToast = useUiStore((s) => s.showToast);
  const patchGame = useLibraryStore((s) => s.patchGame);

  const [backups, setBackups] = useState<SaveBackup[]>([]);
  const [loading, setLoading] = useState(false);
  const [busy, setBusy] = useState(false);
  const [discovering, setDiscovering] = useState(false);
  const [discoveredCandidates, setDiscoveredCandidates] = useState<SavePathCandidate[] | null>(null);
  const [editingNoteId, setEditingNoteId] = useState<string | null>(null);
  const [noteDraft, setNoteDraft] = useState("");
  const [confirmDeleteId, setConfirmDeleteId] = useState<string | null>(null);
  const currentGameIdRef = useRef(game.id);
  currentGameIdRef.current = game.id;

  const hasSavePaths = Boolean(game.savePaths && game.savePaths.length > 0);

  const loadBackups = useCallback(async () => {
    setLoading(true);
    try {
      const list = await getLauncherApi().backup.listSaveBackups(game.id);
      setBackups(Array.isArray(list) ? list : []);
    } catch (error) {
      pushErrorNotice({
        title: "读取存档备份列表失败",
        guidance: "请检查存档目录权限后重试。",
        details: normalizeApiError(error).message,
        actionLabel: "重试读取",
        onRecover: () => loadBackups()
      });
    } finally {
      setLoading(false);
    }
  }, [game.id, pushErrorNotice]);

  useEffect(() => {
    setEditingNoteId(null);
    setConfirmDeleteId(null);
    setDiscoveredCandidates(null);
    setDiscovering(false);
    void loadBackups();
  }, [loadBackups]);

  async function handleDiscoverSaves() {
    const targetId = game.id;
    setDiscovering(true);
    try {
      const api = getLauncherApi().backup;
      let candidates: SavePathCandidate[] = [];
      if (typeof api.discoverSavePathCandidates === "function") {
        candidates = await api.discoverSavePathCandidates(targetId);
      } else {
        const paths = await api.findSavePathCandidates(targetId);
        candidates = (paths || []).map((path) => ({
          path,
          portablePath: path,
          reason: "常见存档目录",
          fileCount: 0,
          confidence: "medium" as const
        }));
      }
      if (currentGameIdRef.current !== targetId) return;
      setDiscoveredCandidates(candidates);
      if (!candidates.length) {
        showToast("未自动探测到本作存档，可点击“选择存档位置”手动指定。");
      }
    } catch (error) {
      if (currentGameIdRef.current !== targetId) return;
      pushErrorNotice({
        title: "自动探测存档位置失败",
        guidance: "你仍可在编辑资料中手动指定存档目录。",
        details: normalizeApiError(error).message
      });
    } finally {
      if (currentGameIdRef.current === targetId) setDiscovering(false);
    }
  }

  async function handleApplyDiscoveredSave(candidate: SavePathCandidate) {
    setBusy(true);
    try {
      const nextPath = candidate.portablePath || candidate.path;
      const existing = Array.isArray(game.savePaths) ? game.savePaths : [];
      const norm = (v: string) => v.trim().replace(/\//g, "\\").replace(/\\+$/, "").toLowerCase();
      const merged = existing.some((p) => norm(p) === norm(nextPath) || norm(p) === norm(candidate.path))
        ? existing
        : [...existing, nextPath];
      await patchGame(game.id, { mode: "manual", savePaths: merged });
      setDiscoveredCandidates((cur) => cur?.filter((item) => item.path !== candidate.path) ?? null);
      showToast("已绑定探测到的存档位置");
    } catch (error) {
      pushErrorNotice({
        title: "保存存档路径失败",
        guidance: "请重试或在编辑资料中手动保存。",
        details: normalizeApiError(error).message
      });
    } finally {
      setBusy(false);
    }
  }

  async function handleCreate() {
    setBusy(true);
    try {
      const created = await getLauncherApi().backup.createSaveBackup(game.id);
      setBackups((current) => [created, ...current]);
      showToast("已创建存档备份");
    } catch (error) {
      pushErrorNotice({
        title: "创建存档备份失败",
        guidance: "请确认配置的存档路径存在且可读。",
        details: normalizeApiError(error).message,
        actionLabel: "重试备份",
        onRecover: () => handleCreate(),
        secondaryLabel: "编辑存档路径",
        onSecondary: () => useUiStore.getState().openEditor(game.id)
      });
    } finally {
      setBusy(false);
    }
  }

  async function handleRestore(backupId: string) {
    setBusy(true);
    try {
      const res = await getLauncherApi().backup.restoreSaveBackup(game.id, backupId);
      const pre = res.preRestoreBackup;
      if (pre?.id) {
        setBackups((current) => [pre, ...current.filter((item) => item.id !== pre.id)]);
        showToast("已恢复存档备份（并自动保留恢复前快照）");
      } else {
        showToast("已恢复存档备份");
      }
    } catch (error) {
      pushErrorNotice({
        title: "恢复存档备份失败",
        guidance: normalizeApiError(error).message,
        actionLabel: "查看备份列表",
        onRecover: () => loadBackups(),
        secondaryLabel: "检查存档路径",
        onSecondary: () => useUiStore.getState().openEditor(game.id)
      });
    } finally {
      setBusy(false);
    }
  }

  async function handlePinToggle(item: SaveBackup, nextPinned: boolean, nextNote: string) {
    setBusy(true);
    try {
      const updated = await getLauncherApi().backup.pinSaveBackup(game.id, item.id, nextPinned, nextNote);
      setBackups((cur) => cur.map((b) => (b.id === item.id ? updated : b)));
      setEditingNoteId(null);
      showToast(nextPinned ? "已锁定该存档快照" : "已更新存档标记");
    } catch (error) {
      pushErrorNotice({ title: "更新存档锁定/备注失败", guidance: "请重试。", details: normalizeApiError(error).message });
    } finally {
      setBusy(false);
    }
  }

  async function handleDeleteBackup(backupId: string) {
    setBusy(true);
    try {
      await getLauncherApi().backup.deleteSaveBackup(game.id, backupId);
      setBackups((cur) => cur.filter((b) => b.id !== backupId));
      setConfirmDeleteId(null);
      showToast("已删除存档备份");
    } catch (error) {
      pushErrorNotice({ title: "删除存档备份失败", guidance: "若已锁定请先解锁。", details: normalizeApiError(error).message });
    } finally {
      setBusy(false);
    }
  }

  async function handleCloudSync(direction: "push" | "pull") {
    setBusy(true);
    try {
      const res = await getLauncherApi().backup.syncGameSaves(game.id, direction);
      if (Array.isArray(res.backups)) setBackups(res.backups);
      else await loadBackups();
      showToast(
        direction === "push"
          ? (res.uploaded ? `已上传 ${res.uploaded} 份快照` : res.skipped ? `云端已有这 ${res.skipped} 份快照，无需上传` : "还没有可上传的本地快照，请先备份存档")
          : (res.downloaded ? `已下载 ${res.downloaded} 份快照；选择一份恢复后才会写入游戏` : res.skipped ? `本机已有云端的全部 ${res.skipped} 份快照，无需下载` : "此游戏的云端目录中没有快照。请先在保存进度的电脑上备份并推送。")
      );
    } catch (error) {
      pushErrorNotice({
        title: direction === "push" ? "云端推送失败" : "云端拉取失败",
        guidance: "请先在设置「数据与备份」中配置并测试云同步目录或 WebDAV。",
        details: normalizeApiError(error).message,
        actionLabel: direction === "push" ? "重试推送" : "重试拉取",
        onRecover: () => handleCloudSync(direction),
        secondaryLabel: "前往云同步设置",
        onSecondary: () => useUiStore.getState().setIsThemeOpen(true, "data")
      });
    } finally {
      setBusy(false);
    }
  }

  return (
    <details className="session-collapsible" open={Boolean(game.archived)}>
      <summary>
        <Archive size={16} />
        存档备份与封存
        {backups.length > 0 ? <span>{backups.length} 份</span> : null}
      </summary>
      <div className="session-collapsible-body">
        <div className="save-toolbar-row">
          {hasSavePaths && !game.archived && (
            <button type="button" className="soft-button" disabled={busy || loading} onClick={() => void handleCreate()}>
              {busy ? "处理中…" : "立即备份存档"}
            </button>
          )}
          <button type="button" className="soft-button" disabled={busy} onClick={() => void handleCloudSync("push")}>
            <CloudUpload size={13} /> 云端推送
          </button>
          <button type="button" className="soft-button" disabled={busy} onClick={() => void handleCloudSync("pull")}>
            <CloudDownload size={13} /> 云端拉取
          </button>
        </div>

        {!hasSavePaths && !game.archived && (
          <div className="sheet-hint" style={{ marginTop: 8 }}>
            <div className="save-toolbar-row">
              <span>尚未配置存档路径。</span>
              <button
                type="button"
                className="soft-button"
                disabled={busy || discovering}
                onClick={() => void handleDiscoverSaves()}
              >
                {discovering ? "探测中…" : "自动探测存档位置"}
              </button>
              <button type="button" className="soft-button" onClick={() => useUiStore.getState().openEditor(game.id)}>
                选择存档位置
              </button>
            </div>
            {Boolean(discoveredCandidates?.length) && (
              <div className="save-candidate-box">
                <span>发现以下疑似存档目录，点击即可一键绑定：</span>
                <div className="save-candidate-list">
                  {discoveredCandidates?.map((candidate) => (
                    <button
                      type="button"
                      key={candidate.path}
                      className="soft-button save-candidate-chip"
                      disabled={busy}
                      onClick={() => void handleApplyDiscoveredSave(candidate)}
                      title={candidate.path}
                    >
                      <span className="save-candidate-path">绑定：{candidate.path}</span>
                      <small className="save-candidate-meta">
                        {[
                          candidate.engine,
                          candidate.reason,
                          candidate.fileCount > 0 ? `${candidate.fileCount} 个文件` : ""
                        ]
                          .filter(Boolean)
                          .join(" · ")}
                      </small>
                    </button>
                  ))}
                </div>
              </div>
            )}
          </div>
        )}

        {backups.length > 0 ? (
          <div className="sessions-list" style={{ marginTop: 8 }}>
            {backups.map((item) => (
              <div key={item.id} className="session-item save-backup-row">
                <div className="save-backup-meta">
                  <span className="session-date">
                    {item.pinned && <Pin size={12} aria-label="已锁定" />} {formatDate(item.createdAt)} · {REASON_LABELS[item.reason] || "手动备份"}
                  </span>
                  {item.note && <small className="save-backup-note">{item.note}</small>}
                  {editingNoteId === item.id && (
                    <div className="save-note-editor">
                      <input
                        value={noteDraft}
                        onChange={(e) => setNoteDraft(e.target.value)}
                        placeholder="备注"
                        aria-label="备份备注"
                      />
                      <button
                        type="button"
                        className="soft-button"
                        disabled={busy}
                        onClick={() => void handlePinToggle(item, Boolean(item.pinned), noteDraft)}
                      >
                        保存
                      </button>
                      <button type="button" className="soft-button" onClick={() => setEditingNoteId(null)}>取消</button>
                    </div>
                  )}
                </div>
                <div className="save-backup-actions">
                  <button
                    type="button"
                    className="text-button"
                    disabled={busy}
                    title={item.pinned ? "解锁存档" : "锁定存档"}
                    onClick={() => void handlePinToggle(item, !item.pinned, item.note || "")}
                  >
                    {item.pinned ? <PinOff size={13} /> : <Pin size={13} />}
                  </button>
                  <button
                    type="button"
                    className="text-button"
                    disabled={busy}
                    title="编辑备注"
                    onClick={() => {
                      setEditingNoteId(item.id);
                      setNoteDraft(item.note || "");
                    }}
                  >
                    <Edit3 size={13} />
                  </button>
                  {!game.archived && (
                    <button type="button" className="text-button" disabled={busy} onClick={() => void handleRestore(item.id)}>
                      <RotateCcw size={13} /> 恢复
                    </button>
                  )}
                  {confirmDeleteId === item.id ? (
                    <>
                      <button type="button" className="text-button danger" disabled={busy} onClick={() => void handleDeleteBackup(item.id)}>确认</button>
                      <button type="button" className="text-button" onClick={() => setConfirmDeleteId(null)}>取消</button>
                    </>
                  ) : (
                    <button
                      type="button"
                      className="text-button"
                      disabled={busy || Boolean(item.pinned)}
                      title={item.pinned ? "请先解锁后再删除" : "删除备份"}
                      onClick={() => setConfirmDeleteId(item.id)}
                    >
                      <Trash2 size={13} />
                    </button>
                  )}
                </div>
              </div>
            ))}
          </div>
        ) : (
          <p className="sheet-hint" style={{ marginTop: 8 }}>
            {loading ? "正在读取存档备份…" : "暂无存档备份"}
          </p>
        )}

        <ArchiveGamePanel
          game={game}
          backups={backups}
          busy={busy}
          onBusyChange={setBusy}
          onBackupCreated={(created) => setBackups((cur) => [created, ...cur])}
        />
      </div>
    </details>
  );
}
