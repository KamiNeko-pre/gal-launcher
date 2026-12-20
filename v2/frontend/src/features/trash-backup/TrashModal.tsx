import { useCallback, useEffect, useState } from "react";
import { Gamepad2, X } from "lucide-react";
import { getLauncherApi, normalizeApiError } from "../../api/client";
import { useFilterStore } from "../../stores/filterStore";
import { useLibraryStore } from "../../stores/libraryStore";
import { useUiStore } from "../../stores/uiStore";

export async function runPortableExportWithFeedback() {
  const { showToast, pushErrorNotice } = useUiStore.getState();
  try {
    const res = await getLauncherApi().backup.exportPortableLibrary();
    if (!res) return null;
    if (res.missing.length > 0) {
      pushErrorNotice({
        title: "备份已导出，但部分图片缺失",
        guidance: `已导出到 ${res.filePath}（复制 ${res.copied} 个文件，缺失 ${res.missing.length} 个文件）。建议检查原始图片位置后重新导出。`,
        details: res.missing.join("\n")
      });
    } else {
      showToast(`已导出便携备份（包含 ${res.copied} 个图片文件）`);
    }
    return res;
  } catch (error) {
    pushErrorNotice({
      title: "导出便携备份失败",
      guidance: "请检查目标目录写入权限后重试。",
      details: normalizeApiError(error).message,
      actionLabel: "重试导出",
      onRecover: async () => {
        await runPortableExportWithFeedback();
      }
    });
    return null;
  }
}

export async function runPortableImportWithFeedback() {
  const { showToast, pushErrorNotice } = useUiStore.getState();
  try {
    const res = await getLauncherApi().backup.importPortableLibrary();
    if (!res) return null;
    await useLibraryStore.getState().hydrate();
    const snapHint = res.preRestoreBackupPath ? `（恢复前已备份当前库至 ${res.preRestoreBackupPath}）` : "";
    if (res.missing.length > 0) {
      const targetGameId = res.missingGameIds?.[0];
      pushErrorNotice({
        title: "备份已恢复，但部分图片文件缺失",
        guidance: `已恢复 ${res.restored} 个文件，有 ${res.missing.length} 个文件未找到，可使用“更换封面/主视觉”重新补充封面。${snapHint}`,
        details: res.missing.join("\n"),
        actionLabel: targetGameId ? "补充缺失封面" : "重新选择备份",
        onRecover: () => {
          if (targetGameId) {
            useFilterStore.getState().setSelectedId(targetGameId);
            useUiStore.getState().openCoverPicker(targetGameId);
          } else {
            void runPortableImportWithFeedback();
          }
        }
      });
    } else {
      showToast(`已恢复便携备份（恢复 ${res.restored} 个图片文件）${snapHint}`);
    }
    return res;
  } catch (error) {
    const normalized = normalizeApiError(error);
    const isRunning = normalized.code === "GAME_RUNNING";
    pushErrorNotice({
      title: isRunning ? "当前有游戏正在计时，无法恢复备份" : "从备份恢复失败",
      guidance: isRunning
        ? "请先退出正在运行的游戏，等待本次计时结束后再恢复便携书库备份。"
        : "请确认选择了有效的便携书库备份包，且当前没有运行中的游戏。",
      details: normalized.message,
      actionLabel: isRunning ? "重试恢复" : "重新选择备份",
      onRecover: async () => {
        await runPortableImportWithFeedback();
      }
    });
    return null;
  }
}

export async function runLegacyImportWithFeedback(filePath?: string) {
  const { showToast, pushErrorNotice } = useUiStore.getState();
  try {
    const res = await getLauncherApi().backup.importLegacyV3Library(filePath);
    if (!res) return null;
    await useLibraryStore.getState().hydrate();
    showToast(`已从旧版书库导入 ${res.games?.length ?? 0} 款作品`);
    return res;
  } catch (error) {
    const normalized = normalizeApiError(error);
    const isRunning = normalized.code === "GAME_RUNNING";
    pushErrorNotice({
      title: isRunning ? "当前有游戏正在计时，无法导入旧版书库" : "导入旧版书库失败",
      guidance: isRunning
        ? "请先退出正在运行的游戏，等待本次计时结束后再执行旧版书库迁移。"
        : "请确认选择的是旧版 Gal Launcher 数据目录中的 library/games.json 文件。",
      details: normalized.message,
      actionLabel: isRunning ? "重试导入" : "重新选择文件",
      onRecover: async () => {
        await runLegacyImportWithFeedback(filePath);
      }
    });
    return null;
  }
}

export function TrashModal() {
  const isTrashOpen = useUiStore((s) => s.isTrashOpen);
  const setIsTrashOpen = useUiStore((s) => s.setIsTrashOpen);
  const pushErrorNotice = useUiStore((s) => s.pushErrorNotice);
  const showToast = useUiStore((s) => s.showToast);

  const recentlyRemoved = useLibraryStore((s) => s.recentlyRemoved);
  const restoreGames = useLibraryStore((s) => s.restoreGames);

  const [entries, setEntries] = useState(recentlyRemoved);
  const [busyId, setBusyId] = useState<string | null>(null);
  const [loadError, setLoadError] = useState("");

  useEffect(() => {
    setEntries(recentlyRemoved);
  }, [recentlyRemoved]);

  const loadEntries = useCallback(async () => {
    setLoadError("");
    try {
      const list = await getLauncherApi().backup.listRecentlyRemoved();
      setEntries(Array.isArray(list) ? list : []);
    } catch (error) {
      const msg = normalizeApiError(error, "读取最近移除列表失败").message;
      setLoadError(msg);
      pushErrorNotice({
        title: "读取最近移除列表失败",
        guidance: "请稍后重试。",
        details: msg,
        actionLabel: "重试读取",
        onRecover: () => loadEntries()
      });
    }
  }, [pushErrorNotice]);

  useEffect(() => {
    if (!isTrashOpen) return;
    void loadEntries();
  }, [isTrashOpen, loadEntries]);

  if (!isTrashOpen) return null;

  async function handleRestore(ids?: string[]) {
    setBusyId(ids?.[0] || "__all__");
    try {
      const restored = await restoreGames(ids);
      showToast(`已恢复 ${restored.length} 部游戏到书库`);
    } catch (error) {
      pushErrorNotice({
        title: "恢复移除游戏失败",
        guidance: "请稍后重试。",
        details: normalizeApiError(error).message,
        actionLabel: "重试恢复",
        onRecover: () => handleRestore(ids)
      });
    } finally {
      setBusyId(null);
    }
  }

  return (
    <div className="modal-backdrop" onClick={(e) => { if (e.target === e.currentTarget) setIsTrashOpen(false); }}>
      <section className="modal recently-removed-modal" role="dialog" aria-modal="true" aria-labelledby="recently-removed-title">
        <div className="modal-header">
          <div>
            <h2 id="recently-removed-title">最近移除</h2>
            <p>记录保留 30 天，可恢复到游戏库。</p>
          </div>
          <button type="button" className="icon-button" onClick={() => setIsTrashOpen(false)} aria-label="关闭">
            <X size={18} />
          </button>
        </div>
        {loadError && (
          <p className="provider-blocked" role="alert" style={{ margin: "10px 20px" }}>
            读取失败：{loadError}{" "}
            <button type="button" className="text-button" onClick={() => void loadEntries()}>
              重试读取
            </button>
          </p>
        )}
        {!entries.length && !loadError && <p className="recently-removed-empty">最近 30 天没有移除记录。</p>}
        <div className="recently-removed-list">
          {entries.map((entry) => (
            <div key={entry.id} className="recently-removed-item">
              <div>
                {entry.game.launchIconDataUrl ? (
                  <img src={entry.game.launchIconDataUrl} alt="" draggable={false} />
                ) : (
                  <Gamepad2 size={24} />
                )}
                <span>
                  <strong>{entry.game.title}</strong>
                  <small>
                    移除于 {new Date(entry.removedAt).toLocaleString()} · 保留至{" "}
                    {new Date(entry.expiresAt).toLocaleDateString()}
                  </small>
                </span>
              </div>
              <button
                type="button"
                className="soft-button"
                disabled={busyId !== null}
                onClick={() => void handleRestore([entry.id])}
              >
                {busyId === entry.id ? "恢复中…" : "恢复"}
              </button>
            </div>
          ))}
        </div>
      </section>
    </div>
  );
}
