import { useMemo, useState } from "react";
import { Archive, FolderSync, RotateCcw } from "lucide-react";
import { getLauncherApi, normalizeApiError } from "../../api/client";
import { formatDate } from "../../domain/gameUtils";
import type { Game, SaveBackup } from "../../domain/types";
import { useLibraryStore } from "../../stores/libraryStore";
import { useUiStore } from "../../stores/uiStore";

function normalizeLocalComparePath(raw?: string): string {
  const trimmed = (raw || "").trim();
  if (!trimmed || /^steam:\/\//i.test(trimmed)) return "";
  return trimmed.replace(/[/\\]+/g, "\\").replace(/\\+$/, "").toLowerCase();
}

function isSameOrWithinPath(baseDir: string, candidate: string): boolean {
  if (!baseDir || !candidate) return false;
  return candidate === baseDir || candidate.startsWith(`${baseDir}\\`);
}

function findSharedInstallGames(games: Game[], self: Game): Game[] {
  const targetDir = normalizeLocalComparePath(self.installPath);
  if (!targetDir) return [];
  return games.filter((other) => {
    if (other.id === self.id || other.archived) return false;
    return (
      isSameOrWithinPath(targetDir, normalizeLocalComparePath(other.installPath)) ||
      isSameOrWithinPath(normalizeLocalComparePath(other.installPath), targetDir) ||
      isSameOrWithinPath(targetDir, normalizeLocalComparePath(other.executablePath)) ||
      isSameOrWithinPath(targetDir, normalizeLocalComparePath(other.workingDirectory))
    );
  });
}

export function ArchiveGamePanel({
  game,
  backups,
  busy,
  onBusyChange,
  onBackupCreated
}: {
  game: Game;
  backups: SaveBackup[];
  busy: boolean;
  onBusyChange: (next: boolean) => void;
  onBackupCreated: (backup: SaveBackup) => void;
}) {
  const applyAuthoritativeGame = useLibraryStore((s) => s.applyAuthoritativeGame);
  const games = useLibraryStore((s) => s.games);
  const showToast = useUiStore((s) => s.showToast);
  const pushErrorNotice = useUiStore((s) => s.pushErrorNotice);

  const [archiveOpen, setArchiveOpen] = useState(false);
  const [pinSave, setPinSave] = useState(true);
  const [saveNote, setSaveNote] = useState("封存终版存档");
  const [moveFilesToRecycleBin, setMoveFilesToRecycleBin] = useState(false);
  const [confirmRecycleDelete, setConfirmRecycleDelete] = useState(false);

  const sharedInstallGames = useMemo(() => findSharedInstallGames(games, game), [games, game]);
  const hasSharedInstallDir = sharedInstallGames.length > 0;
  const hasSavePaths = Boolean(game.savePaths?.length);
  const effectivePinSave = pinSave && hasSavePaths;
  const effectiveMoveToRecycle = hasSharedInstallDir ? false : moveFilesToRecycleBin;

  const [rebindOpen, setRebindOpen] = useState(false);
  const [rebindExe, setRebindExe] = useState("");
  const [rebindDir, setRebindDir] = useState("");
  const [restoreBackupId, setRestoreBackupId] = useState("");

  async function executeArchive() {
    onBusyChange(true);
    try {
      const res = await getLauncherApi().backup.archiveGame({
        gameId: game.id,
        pinSave: effectivePinSave,
        saveNote: saveNote.trim() || undefined,
        moveFilesToRecycleBin: effectiveMoveToRecycle
      });
      applyAuthoritativeGame(res.game);
      if (res.backup) onBackupCreated(res.backup);
      setArchiveOpen(false);
      setConfirmRecycleDelete(false);
      const saveStatus = res.backup ? (res.backup.pinned ? "已创建并锁定终版存档" : "已创建存档快照，未锁定") : "本次未创建存档快照";
      if (res.recycleWarning) {
        pushErrorNotice({ title: "作品已封存，请核对本体目录", guidance: res.recycleWarning, details: saveStatus });
      } else {
        showToast(`已封存作品；${res.movedToRecycleBin ? "本体已移入回收站；" : ""}${saveStatus}。`);
      }
    } catch (err) {
      pushErrorNotice({
        title: "封存作品失败",
        guidance: normalizeApiError(err).message,
        actionLabel: "检查封存选项",
        onRecover: () => { setConfirmRecycleDelete(false); setArchiveOpen(true); }
      });
    } finally {
      onBusyChange(false);
    }
  }

  async function handleArchiveSubmit(e: React.FormEvent) {
    e.preventDefault();
    if (effectiveMoveToRecycle && !confirmRecycleDelete) {
      setConfirmRecycleDelete(true);
      return;
    }
    await executeArchive();
  }

  async function handlePickRebindExe() {
    try {
      const picked = await getLauncherApi().import.pickLaunchFile();
      if (picked?.executablePath) {
        setRebindExe(picked.executablePath);
        setRebindDir(picked.installPath || "");
      }
    } catch (err) {
      pushErrorNotice({ title: "选择启动文件失败", guidance: "请重试。", details: normalizeApiError(err).message });
    }
  }

  async function handleUnarchiveSubmit(e: React.FormEvent) {
    e.preventDefault();
    if (!rebindExe.trim()) {
      showToast("请先选择重新下载后的游戏启动文件");
      return;
    }
    onBusyChange(true);
    try {
      const res = await getLauncherApi().backup.unarchiveAndRebindGame(
        game.id,
        rebindExe.trim(),
        rebindDir.trim(),
        restoreBackupId
      );
      applyAuthoritativeGame(res.game);
      setRebindOpen(false);
      showToast(res.restoredBackup ? "已恢复本地路径并还原托管存档" : "已恢复本地路径，解除封存");
    } catch (err) {
      pushErrorNotice({
        title: "恢复绑定失败",
        guidance: normalizeApiError(err).message,
        actionLabel: "返回检查绑定选项",
        onRecover: () => setRebindOpen(true)
      });
    } finally {
      onBusyChange(false);
    }
  }

  if (game.archived) {
    return (
      <div className="archive-panel">
        <p className="sheet-hint">该作品已封存，游玩记录保留。{game.archivedInstallPath && <>原安装目录：{game.archivedInstallPath}。</>}可在下面查看实际可用的存档快照。</p>
        {!rebindOpen ? (
          <button
            type="button"
            className="soft-button"
            disabled={busy}
            onClick={() => {
              setRestoreBackupId("");
              setRebindOpen(true);
            }}
          >
            <FolderSync size={14} /> 重新绑定本地游戏（可选恢复存档）
          </button>
        ) : (
          <form className="archive-form" onSubmit={(e) => void handleUnarchiveSubmit(e)}>
            <div className="archive-path-row">
              <input
                value={rebindExe}
                onChange={(e) => setRebindExe(e.target.value)}
                placeholder="选择新的 .exe 启动文件"
                aria-label="新游戏启动文件"
              />
              <button type="button" className="soft-button" onClick={() => void handlePickRebindExe()}>
                浏览
              </button>
            </div>
            {backups.length > 0 && (
              <select
                aria-label="同时恢复存档快照"
                value={restoreBackupId}
                onChange={(e) => setRestoreBackupId(e.target.value)}
              >
                <option value="">暂不恢复存档，仅重绑路径</option>
                {backups.map((bk) => (
                  <option key={bk.id} value={bk.id}>
                    {formatDate(bk.createdAt)} {bk.pinned ? "[锁定]" : ""} {bk.note ? `· ${bk.note}` : ""}
                  </option>
                ))}
              </select>
            )}
            <div className="archive-actions">
              <button type="button" className="soft-button" onClick={() => setRebindOpen(false)}>取消</button>
              <button type="submit" className="play-button" disabled={busy}>
                <RotateCcw size={13} /> 确认解除封存
              </button>
            </div>
          </form>
        )}
      </div>
    );
  }

  return (
    <div className="archive-panel">
      {!archiveOpen ? (
        <button type="button" className="soft-button" disabled={busy} onClick={() => setArchiveOpen(true)}>
          <Archive size={14} /> 封存作品（可选备份存档或回收本体）
        </button>
      ) : (
        <form className="archive-form" onSubmit={(e) => void handleArchiveSubmit(e)}>
          <label className="archive-check">
            <input type="checkbox" checked={effectivePinSave} disabled={!hasSavePaths} onChange={(e) => setPinSave(e.target.checked)} />
            <span>锁定终版存档（不会被自动轮转清理）</span>
          </label>
          {!hasSavePaths && <p className="sheet-hint" role="note">尚未配置存档位置，本次只封存记录，不会备份存档。若要保留进度，请先在编辑资料中添加存档位置。</p>}
          {effectivePinSave && (
            <input
              value={saveNote}
              onChange={(e) => setSaveNote(e.target.value)}
              placeholder="存档备注（例如：全线通关终版）"
              aria-label="封存存档备注"
            />
          )}
          <label className="archive-check warn">
            <input
              type="checkbox"
              disabled={hasSharedInstallDir}
              checked={effectiveMoveToRecycle}
              onChange={(e) => {
                setMoveFilesToRecycleBin(e.target.checked);
                setConfirmRecycleDelete(false);
              }}
            />
            <span>将游戏安装目录移入 Windows 回收站（清空回收站后才释放空间）</span>
          </label>
          {hasSharedInstallDir && (
            <p className="sheet-hint" style={{ color: "var(--modal-warn-text)" }} role="alert">
              检测到共享安装目录：与未封存作品「{sharedInstallGames.map((g) => g.title || g.id).join("、")}」共用目录「{game.installPath}」，将仅封存本作品记录并保留目录文件。
            </p>
          )}
          {!hasSharedInstallDir && effectiveMoveToRecycle && (
            <p className="sheet-hint" style={{ color: "var(--modal-warn-text)" }}>
              将移入回收站：{game.installPath || "当前游戏安装目录"}。{!hasSavePaths && "未备份的随游戏存放的存档也会一起移动。"}
            </p>
          )}
          {!hasSharedInstallDir && confirmRecycleDelete && (
            <p className="sheet-hint" style={{ color: "var(--modal-danger-text)" }} role="alert">
              请再次确认：即将把游戏本体目录移入回收站并完成封存！
            </p>
          )}
          <div className="archive-actions">
            <button
              type="button"
              className="soft-button"
              onClick={() => {
                setArchiveOpen(false);
                setConfirmRecycleDelete(false);
              }}
            >
              取消
            </button>
            <button type="submit" className="play-button" disabled={busy}>
              {confirmRecycleDelete ? "确认移入回收站并封存" : "确认封存"}
            </button>
          </div>
        </form>
      )}
    </div>
  );
}
