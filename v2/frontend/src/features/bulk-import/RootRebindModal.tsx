import { useEffect, useRef, useState } from "react";
import { getLauncherApi, normalizeApiError } from "../../api/client";
import type { RebindPreviewRow } from "../../api/contract";
import { useLibraryStore } from "../../stores/libraryStore";
import { useUiStore } from "../../stores/uiStore";

type Row = RebindPreviewRow & { selected: boolean; manual: boolean };

export function RootRebindModal({ onClose }: { onClose: () => void }) {
  const [oldRoot, setOldRoot] = useState("");
  const [newRoot, setNewRoot] = useState("");
  const [rows, setRows] = useState<Row[] | null>(null);
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  const modal = useRef<HTMLElement>(null);
  const lock = useRef(false);
  const api = getLauncherApi().import;
  const apply = useLibraryStore((s) => s.applyAuthoritativeGame);
  const toast = useUiStore((s) => s.showToast);

  useEffect(() => {
    const previous = document.activeElement as HTMLElement | null;
    modal.current?.querySelector<HTMLInputElement>("input")?.focus();
    function onKey(e: KeyboardEvent) {
      if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); if (!lock.current) onClose(); }
      if (e.key === "Tab") {
        const nodes = modal.current?.querySelectorAll<HTMLElement>("button:not(:disabled),input:not(:disabled)");
        if (!nodes?.length) return;
        const first = nodes[0], last = nodes[nodes.length - 1];
        if (e.shiftKey && document.activeElement === first) { e.preventDefault(); last.focus(); }
        else if (!e.shiftKey && document.activeElement === last) { e.preventDefault(); first.focus(); }
      }
    }
    window.addEventListener("keydown", onKey, true);
    return () => { window.removeEventListener("keydown", onKey, true); if (previous?.isConnected) previous.focus(); };
  }, [onClose]);

  async function work(action: () => Promise<void>) {
    if (lock.current) return;
    lock.current = true; setBusy(true); setMessage("");
    try { await action(); } catch (e) { setMessage(normalizeApiError(e).message); }
    finally { lock.current = false; setBusy(false); }
  }

  const reset = () => { setRows(null); setMessage(""); };
  const preview = () => work(async () => {
    if (!api.previewRootRebind) throw new Error("目录重绑需要在桌面版中使用。");
    const found = await api.previewRootRebind(oldRoot.trim(), newRoot.trim());
    setRows(found.map((r) => ({ ...r, selected: !r.reason, manual: false })));
  });
  const manual = (row: Row) => work(async () => {
    const path = row.iso ? await api.pickIsoFile() : (await api.pickLaunchFile(newRoot))?.executablePath;
    if (!path) return;
    setRows((cur) => cur?.map((r) => r.id === row.id ? { ...r, newPath: path, reason: "", manual: true, selected: true } : r) ?? null);
  });
  const commit = () => work(async () => {
    if (!api.applyRootRebind) throw new Error("目录重绑需要在桌面版中使用。");
    const chosen = (rows ?? []).filter((r) => r.selected);
    const result = await api.applyRootRebind(oldRoot.trim(), newRoot.trim(), chosen.map(({id, oldPath, updatedAt, newPath}) => ({id, oldPath, updatedAt, newPath})));
    for (const game of result.games) apply(game);
    const done = new Set(result.games.map((g) => g.id));
    const failures = new Map(result.failures.map((f) => [chosen[f.index]?.id, f.reason]));
    setRows((cur) => cur?.filter((r) => !done.has(r.id)).map((r) => failures.has(r.id)
      ? { ...r, selected: false, reason: failures.get(r.id)! } : r) ?? null);
    const summary = `已更新 ${result.games.length} 部，失败 ${result.failures.length} 部。游戏文件未移动。`;
    if (rows?.length === done.size) { toast(summary); onClose(); } else setMessage(summary);
  });
  return <div className="modal-backdrop">
    <section className="modal bulk-import-modal" ref={modal} role="dialog" aria-modal="true" aria-labelledby="root-rebind-title">
      <div className="modal-header"><div><h2 id="root-rebind-title">批量重绑游戏目录</h2>
        <p>填写搬迁前后的根目录。只自动匹配相同相对路径的启动文件或 ISO，不按文件名猜测。不会复制、移动或删除文件。</p>
      </div></div>
      <label>旧根目录（已拔掉的盘也可手填）<input value={oldRoot} disabled={busy} placeholder={"D:\\Games"} onChange={(e) => { setOldRoot(e.target.value); reset(); }} /></label>
      <div className="inline-input-bar"><label>新根目录<input value={newRoot} disabled={busy} placeholder={"E:\\Games"} onChange={(e) => { setNewRoot(e.target.value); reset(); }} /></label>
        <button type="button" className="soft-button" disabled={busy} onClick={() => void work(async () => { const folder = await api.pickFolder(); if (folder) { setNewRoot(folder); reset(); } })}>选择新目录</button>
      </div>
      <button type="button" className="soft-button" disabled={busy || !oldRoot.trim() || !newRoot.trim()} onClick={() => void preview()}>预览匹配结果</button>
      {rows !== null && <div className="bulk-import-list">
        <p>{rows.length ? "请核对旧路径和新路径。确认后也会同步换算条目中位于旧目录下的工作目录、备用启动路径和存档路径；不会改动实际存档。" : "旧目录下没有待重绑的游戏。请核对旧盘符和目录名称。"}</p>
        {rows.map((r) => <div key={r.id} className="bulk-import-group">
          <label><input type="checkbox" disabled={busy || !!r.reason} checked={r.selected} onChange={(e) => setRows((cur) => cur?.map((x) => x.id === r.id ? {...x, selected: e.target.checked} : x) ?? null)} /> {r.title}</label>
          <p>原：{r.oldPath}<br />新：{r.newPath}</p>
          <small>{r.reason || (r.manual ? "已手动指定目标，尚未写入" : "相对路径精确匹配，尚未写入")}</small>
          <button type="button" className="soft-button" disabled={busy} onClick={() => void manual(r)}>手动指定{r.iso ? "镜像" : "启动文件"}</button>
        </div>)}
      </div>}
      {message && <p role="status">{message}</p>}
      <div className="modal-actions"><button type="button" className="soft-button" disabled={busy} onClick={onClose}>关闭</button>
        <button type="button" className="play-button" disabled={busy || !rows?.some((r) => r.selected)} onClick={() => void commit()}>确认重绑 {rows?.filter((r) => r.selected).length ?? 0} 部</button>
      </div>
    </section></div>;
}
