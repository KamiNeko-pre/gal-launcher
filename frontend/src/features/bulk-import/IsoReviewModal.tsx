import { X } from "lucide-react";
import type { IsoMountResult } from "../../domain/types";

export function IsoReviewModal({
  isoMount,
  isoPurpose,
  isoEntryKey,
  importing,
  onPurposeChange,
  onEntryChange,
  onClose,
  onCommit
}: {
  isoMount: IsoMountResult;
  isoPurpose: IsoMountResult["purpose"];
  isoEntryKey: string;
  importing: boolean;
  onPurposeChange: (purpose: IsoMountResult["purpose"]) => void;
  onEntryChange: (entryKey: string) => void;
  onClose: () => void;
  onCommit: () => void;
}) {
  return (
    <div
      className="modal-backdrop"
      onClick={(e) => {
        if (e.target === e.currentTarget && !importing) onClose();
      }}
    >
      <section className="modal iso-modal" role="dialog" aria-modal="true" aria-labelledby="iso-import-title">
        <div className="modal-header">
          <div>
            <h2 id="iso-import-title">检查 ISO 镜像</h2>
            <p>{isoMount.imagePath}</p>
          </div>
          <button type="button" className="icon-button" disabled={importing} onClick={onClose} aria-label="关闭">
            <X size={18} />
          </button>
        </div>
        {isoMount.warnings && isoMount.warnings.length > 0 && (
          <p className="sheet-hint" role="status">{isoMount.warnings.join("；")}</p>
        )}
        <label className="iso-purpose-field">
          镜像用途
          <select value={isoPurpose} onChange={(e) => onPurposeChange(e.target.value as IsoMountResult["purpose"])}>
            <option value="game">可直接运行的游戏</option>
            <option value="installer">安装光盘</option>
            <option value="data-disc">游戏数据光盘</option>
            <option value="emulator">需要模拟器</option>
            <option value="unknown">暂不确定</option>
          </select>
        </label>
        <div className="iso-volume-list">
          {isoMount.volumes.map((volume) => (
            <div key={volume.index}>
              <strong>{volume.rootPath || "无盘符"}</strong>
              <span>
                {volume.label || "未命名卷"} · {volume.fileSystem || "未知文件系统"}
              </span>
            </div>
          ))}
        </div>
        <label className="iso-purpose-field">
          镜像内启动文件
          <select value={isoEntryKey} onChange={(e) => onEntryChange(e.target.value)}>
            <option value="">仅保存镜像，不指定启动文件</option>
            {isoMount.entries
              .filter((e) => !e.isDirectory && /\.(exe|bat|cmd|lnk)$/i.test(e.name))
              .map((entry) => (
                <option key={`${entry.volumeIndex}:${entry.relativePath}`} value={`${entry.volumeIndex}:${entry.relativePath}`}>
                  {entry.relativePath}
                </option>
              ))}
          </select>
        </label>
        <div className="modal-actions">
          <button type="button" className="soft-button" disabled={importing} onClick={onClose}>取消并卸载</button>
          <button type="button" className="play-button" disabled={importing} onClick={onCommit}>
            {importing ? "保存中…" : "保存镜像记录"}
          </button>
        </div>
      </section>
    </div>
  );
}
