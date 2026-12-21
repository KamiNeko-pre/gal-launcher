export type RecoveryIssue = {
  title: string;
  guidance: string;
  details: string;
  sessionId?: string;
  retry?: () => Promise<void>;
  actionLabel?: string;
  secondary?: { label: string; run: () => Promise<void> };
};

export function RecoveryNotice({ issue, busy, onRetry, onDismiss }: {
  issue: RecoveryIssue;
  busy: boolean;
  onRetry: () => void;
  onDismiss?: () => void;
}) {
  return <section className="recovery-notice" role="alert" aria-label={issue.title}>
    <strong>{issue.title}</strong>
    <p>{issue.guidance}</p>
    <div className="recovery-notice-actions">
      {issue.retry && <button className="play-button" disabled={busy} onClick={onRetry}>{busy ? "正在重试…" : issue.actionLabel || "重试"}</button>}
      {issue.secondary && <button className="soft-button" disabled={busy} onClick={() => void issue.secondary!.run()}>{issue.secondary.label}</button>}
      {onDismiss && <button className="soft-button" disabled={busy} onClick={onDismiss}>知道了</button>}
    </div>
    <details><summary>查看错误详情（反馈问题时可复制）</summary><pre>{issue.details}</pre></details>
  </section>;
}
