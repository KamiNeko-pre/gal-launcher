import { useEffect, useState } from "react";
import { Gamepad2, ImagePlus, Search, X } from "lucide-react";
import type { CoverCandidate } from "../types";

export function CoverPicker({ candidates, imageCache, busy, elapsed, error, sourceColors, onChoose, onRetry, onLocal, onCancel, onSettings }: {
  candidates: CoverCandidate[]; imageCache: Record<string, string>; busy: boolean; elapsed: number; error: string;
  sourceColors: Record<string, string>;
  onChoose: (candidate: CoverCandidate) => void; onRetry: () => void; onLocal: () => Promise<void>; onCancel: () => void; onSettings: () => void;
}) {
  const [loaded, setLoaded] = useState<Set<string>>(new Set());
  const [failed, setFailed] = useState<Set<string>>(new Set());
  const [picking, setPicking] = useState(false);
  useEffect(() => { setLoaded(new Set()); setFailed(new Set()); }, [candidates]);
  const broken = candidates.filter(candidate => !imageCache[candidate.path] || failed.has(candidate.id)).length;
  return <div className="modal-backdrop"><section className="modal cover-picker" aria-label="选择横版封面">
    <div className="modal-header"><h2>选择横版封面</h2><button className="icon-button" aria-label="关闭封面搜索" onClick={onCancel}><X size={18} /></button></div>
    <div className="search-recovery" role="status">
      <p>{busy ? `正在找图片，已等待 ${elapsed} 秒。暂时不想等，可以直接选择本地图片。` : error || (!candidates.length ? "没有找到可用的横版图片。已有图片会保留，你可以重新搜索，或选择电脑里的图片。" : broken ? `${broken} 张图片无法显示，不能应用；其他能正常显示的图片仍可选择。` : "点击图片即可应用；也可以使用电脑里的图片。")}</p>
      <div className="search-recovery-actions">
        <button className="soft-button" disabled={busy || picking} onClick={onRetry}><Search size={16} />重新搜索</button>
        <button className="soft-button" disabled={picking} onClick={async () => { setPicking(true); try { await onLocal(); } finally { setPicking(false); } }}><ImagePlus size={16} />{picking ? "正在选择图片…" : "选择本地图片"}</button>
        <button className="soft-button" onClick={onSettings}>图片来源设置</button>
        {busy && <button className="soft-button" onClick={onCancel}>停止等待</button>}
      </div>
    </div>
    <div className="candidate-grid">
      {busy ? Array.from({ length: 8 }, (_, i) => <div key={i} className="candidate-card skeleton"><div className="candidate-image skeleton-pulse" /><div className="skeleton-line" /></div>) : candidates.map(candidate => {
        const unavailable = !imageCache[candidate.path] || failed.has(candidate.id);
        return <button key={candidate.id} className="candidate-card" disabled={unavailable || !loaded.has(candidate.id)} onClick={() => onChoose(candidate)}>
          <div className="candidate-image">{unavailable ? <Gamepad2 size={30} /> : <img src={imageCache[candidate.path]} alt={candidate.source + "候选图片"} decoding="async" onLoad={() => setLoaded(current => new Set(current).add(candidate.id))} onError={() => setFailed(current => new Set(current).add(candidate.id))} />}</div>
          <span className="source-badge" style={{ "--badge-color": sourceColors[candidate.source] || "#888" } as React.CSSProperties}>{candidate.source}</span><span>{candidate.width} × {candidate.height}</span><small>{unavailable ? "图片无法显示，请重新搜索或选择本地图片" : candidate.reason}</small>
        </button>;
      })}
    </div>
  </section></div>;
}
