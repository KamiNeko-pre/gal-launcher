import { useState } from "react";
import { getLauncherApi, normalizeApiError } from "../../api/client";

export function SupportExport() {
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState("");
  async function saveSummary() {
    setBusy(true);
    setNotice("");
    try {
      const exportSummary = getLauncherApi().window.exportSupportSummary;
      if (!exportSummary) throw new Error("当前预览不支持导出，请使用桌面启动器。");
      if (await exportSummary()) setNotice("已保存到你选择的位置，没有上传。分享前可以用记事本查看。");
    } catch (error) {
      setNotice(normalizeApiError(error, "诊断摘要导出失败").message);
    } finally {
      setBusy(false);
    }
  }
  return (
    <section className="settings-shortcuts settings-backup-row" aria-label="问题反馈">
      <div>
        <strong>问题反馈：导出诊断摘要</strong>
        <small>只含启动器版本、系统类型及架构、书库状态与格式编号。不包含游戏、路径、密钥或日志。</small>
        <small>不要公开 library.db、整库备份或旧配置：历史副本可能仍含明文密钥。Windows 加密的密钥也不适合跨账户迁移。</small>
        {notice && <p role="status">{notice}</p>}
      </div>
      <button type="button" className="soft-button" disabled={busy} onClick={() => void saveSummary()}>
        {busy ? "正在导出…" : "保存诊断摘要"}
      </button>
    </section>
  );
}
