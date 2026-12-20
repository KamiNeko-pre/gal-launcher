import { useEffect, useMemo, useState } from "react";
import { AlertTriangle, Check, ChevronLeft, ChevronRight, Copy, X } from "lucide-react";
import { sanitizeErrorMessage } from "../api/errors";
import { useUiStore, type UiErrorNotice, type UiRecoveryAction } from "../stores/uiStore";
import { classifyFault, formatDiagnosticReport } from "./faultDiagnostics";

interface ResolvedModalAction {
  key: string;
  label: string;
  variant?: "primary" | "secondary" | "danger";
  dispatch:
    | { kind: "explicit"; index: number }
    | { kind: "primary" }
    | { kind: "secondary" }
    | { kind: "suggested"; run: () => Promise<void> | void };
}

/**
 * Merges caller-supplied actions with high-specificity diagnosis actions (e.g. "打开目录",
 * "下载 VC++ 运行库"). Keeps the caller's primary action first, prioritizes diagnosis
 * remediation actions right after so they are never silently sliced off by generic fallbacks,
 * then fills remaining slots (max 3 total).
 */
function resolveActions(notice: UiErrorNotice, suggested: UiRecoveryAction[]): ResolvedModalAction[] {
  const explicit: ResolvedModalAction[] = [];
  if (notice.actions && notice.actions.length > 0) {
    notice.actions.forEach((act, index) => {
      explicit.push({
        key: `explicit-${index}-${act.label}`,
        label: act.label,
        variant: act.variant,
        dispatch: { kind: "explicit", index }
      });
    });
  } else {
    if (notice.onRecover) {
      explicit.push({
        key: `primary-${notice.actionLabel || "重试"}`,
        label: notice.actionLabel || "重试",
        variant: "primary",
        dispatch: { kind: "primary" }
      });
    }
    if (notice.onSecondary) {
      explicit.push({
        key: `secondary-${notice.secondaryLabel || "其他操作"}`,
        label: notice.secondaryLabel || "其他操作",
        variant: "secondary",
        dispatch: { kind: "secondary" }
      });
    }
  }

  const out: ResolvedModalAction[] = [];
  const pushUnique = (item: ResolvedModalAction) => {
    if (out.length >= 3) return;
    if (out.some((existing) => existing.label === item.label)) return;
    out.push(item);
  };

  if (explicit.length > 0) {
    pushUnique(explicit[0]);
  }
  suggested.forEach((extra, idx) => {
    pushUnique({
      key: `suggested-${idx}-${extra.label}`,
      label: extra.label,
      variant: extra.variant,
      dispatch: { kind: "suggested", run: extra.run }
    });
  });
  for (let i = 1; i < explicit.length; i++) {
    pushUnique(explicit[i]);
  }
  return out;
}

async function copyTextSafe(text: string): Promise<boolean> {
  try {
    if (typeof navigator !== "undefined" && navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(text);
      return true;
    }
  } catch {
    // Fallback below for restricted webview contexts
  }
  if (typeof document === "undefined") return false;
  try {
    const area = document.createElement("textarea");
    area.value = text;
    area.setAttribute("readonly", "");
    area.style.position = "fixed";
    area.style.opacity = "0";
    document.body.appendChild(area);
    area.select();
    const ok = document.execCommand("copy");
    document.body.removeChild(area);
    return ok;
  } catch {
    return false;
  }
}

export function FaultRecoveryModal() {
  const errorNotices = useUiStore((s) => s.errorNotices);
  const recoveryBusy = useUiStore((s) => s.recoveryBusy);
  const dismissErrorNotice = useUiStore((s) => s.dismissErrorNotice);
  const dismissAllErrorNotices = useUiStore((s) => s.dismissAllErrorNotices);
  const runRecoveryAction = useUiStore((s) => s.runRecoveryAction);
  const runNoticeCallback = useUiStore((s) => s.runNoticeCallback);
  const showToast = useUiStore((s) => s.showToast);

  const modalNotices = useMemo(
    () => errorNotices.filter((item) => (item.severity ?? "modal") === "modal"),
    [errorNotices]
  );

  const [cursorIndex, setCursorIndex] = useState(0);
  const [copiedId, setCopiedId] = useState<string | null>(null);
  const [busyActionKey, setBusyActionKey] = useState<string | null>(null);

  useEffect(() => {
    if (modalNotices.length === 0) {
      setCursorIndex(0);
      return;
    }
    setCursorIndex(modalNotices.length - 1);
  }, [modalNotices.length]);

  const safeIndex = modalNotices.length > 0 ? Math.min(cursorIndex, modalNotices.length - 1) : 0;
  const activeNotice = modalNotices[safeIndex] ?? null;

  useEffect(() => {
    if (!activeNotice) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key !== "Escape" || event.defaultPrevented) return;
      event.preventDefault();
      event.stopPropagation();
      dismissErrorNotice(activeNotice.id);
    };
    window.addEventListener("keydown", onKeyDown, true);
    return () => window.removeEventListener("keydown", onKeyDown, true);
  }, [activeNotice, dismissErrorNotice]);

  if (!activeNotice) return null;

  const diagnosis = classifyFault({
    code: activeNotice.code,
    kind: activeNotice.kind,
    message: activeNotice.guidance,
    details: activeNotice.details,
    targetPath: activeNotice.targetPath
  });

  const explicitSteps = activeNotice.steps && activeNotice.steps.length > 0 ? activeNotice.steps : null;
  const shouldAutoShowSteps =
    !explicitSteps &&
    diagnosis.steps.length > 0 &&
    (diagnosis.category === "defender" ||
      diagnosis.category === "vcredist" ||
      diagnosis.category === "permission" ||
      diagnosis.category === "file_locked" ||
      diagnosis.category === "auth" ||
      diagnosis.category === "missing_path" ||
      !activeNotice.guidance.trim());
  const steps = (explicitSteps ?? (shouldAutoShowSteps ? diagnosis.steps : [])).slice(0, 3);

  const actions = resolveActions(activeNotice, diagnosis.suggestedActions);
  const sanitizedDetails = activeNotice.details ? sanitizeErrorMessage(activeNotice.details) : "";
  const sanitizedContext = activeNotice.diagnosticContext
    ? sanitizeErrorMessage(activeNotice.diagnosticContext)
    : "";

  async function handleCopyDiagnostic() {
    if (!activeNotice) return;
    const text = formatDiagnosticReport(activeNotice);
    const ok = await copyTextSafe(text);
    if (ok) {
      setCopiedId(activeNotice.id);
      showToast("已复制脱敏诊断信息");
      setTimeout(() => {
        setCopiedId((cur) => (cur === activeNotice.id ? null : cur));
      }, 2000);
    } else {
      showToast("当前环境无法访问剪贴板，请展开技术详情手动复制");
    }
  }

  async function handleTriggerAction(actItem: ResolvedModalAction) {
    if (!activeNotice || recoveryBusy) return;
    setBusyActionKey(actItem.key);
    try {
      if (actItem.dispatch.kind === "explicit") {
        await runRecoveryAction(activeNotice.id, actItem.dispatch.index);
      } else if (actItem.dispatch.kind === "primary") {
        await runRecoveryAction(activeNotice.id, "primary");
      } else if (actItem.dispatch.kind === "secondary") {
        await runRecoveryAction(activeNotice.id, "secondary");
      } else {
        await runNoticeCallback(activeNotice.id, actItem.dispatch.run);
      }
    } finally {
      setBusyActionKey((cur) => (cur === actItem.key ? null : cur));
    }
  }

  return (
    <div
      className="modal-backdrop fault-recovery-backdrop"
      onClick={(event) => {
        if (event.target === event.currentTarget) {
          dismissErrorNotice(activeNotice.id);
        }
      }}
    >
      <section
        className="modal fault-recovery-modal"
        role="alertdialog"
        aria-modal="true"
        aria-labelledby="fault-recovery-title"
      >
        <div className="modal-header fault-recovery-header">
          <div className="fault-recovery-title-wrap">
            <AlertTriangle size={18} className="fault-recovery-icon" aria-hidden="true" />
            <div>
              <h2 id="fault-recovery-title">{activeNotice.title}</h2>
              {activeNotice.code && <span className="fault-recovery-code">{activeNotice.code}</span>}
            </div>
          </div>

          <div className="fault-recovery-header-right">
            {modalNotices.length > 1 && (
              <div className="fault-queue-pager" aria-label="错误提示切换">
                <button
                  type="button"
                  className="icon-button"
                  aria-label="上一条提示"
                  onClick={() => setCursorIndex((safeIndex - 1 + modalNotices.length) % modalNotices.length)}
                >
                  <ChevronLeft size={15} />
                </button>
                <span>
                  {safeIndex + 1} / {modalNotices.length}
                </span>
                <button
                  type="button"
                  className="icon-button"
                  aria-label="下一条提示"
                  onClick={() => setCursorIndex((safeIndex + 1) % modalNotices.length)}
                >
                  <ChevronRight size={15} />
                </button>
              </div>
            )}
            <button
              type="button"
              className="icon-button"
              aria-label="关闭故障弹窗"
              onClick={() => dismissErrorNotice(activeNotice.id)}
            >
              <X size={18} />
            </button>
          </div>
        </div>

        <div className="fault-recovery-body">
          <p className="fault-recovery-guidance">{activeNotice.guidance}</p>

          {steps.length > 0 && (
            <ol className="fault-recovery-steps">
              {steps.map((step, index) => (
                <li key={index}>{step}</li>
              ))}
            </ol>
          )}

          {(sanitizedDetails || sanitizedContext) && (
            <details className="fault-recovery-details">
              <summary>技术详情</summary>
              <div className="fault-recovery-details-body">
                {sanitizedContext && <p className="fault-recovery-context">{sanitizedContext}</p>}
                {sanitizedDetails && <pre>{sanitizedDetails}</pre>}
              </div>
            </details>
          )}
        </div>

        <div className="modal-actions fault-recovery-actions">
          <button
            type="button"
            className="text-button fault-copy-plain"
            onClick={() => void handleCopyDiagnostic()}
          >
            {copiedId === activeNotice.id ? <Check size={13} /> : <Copy size={13} />}
            {copiedId === activeNotice.id ? "已复制诊断信息" : "复制诊断信息"}
          </button>
          <div className="fault-recovery-buttons">
            {modalNotices.length > 1 && (
              <button
                type="button"
                className="soft-button"
                onClick={() => dismissAllErrorNotices("modal")}
              >
                全部关闭
              </button>
            )}
            <button
              type="button"
              className="soft-button"
              onClick={() => dismissErrorNotice(activeNotice.id)}
            >
              {actions.length === 0 ? "知道了" : "关闭"}
            </button>
            {actions.map((actItem, index) => {
              const btnClass =
                actItem.variant === "danger"
                  ? "soft-button danger"
                  : actItem.variant === "secondary"
                    ? "soft-button"
                    : index === 0
                      ? "play-button"
                      : "soft-button";
              const isThisBusy = recoveryBusy && busyActionKey === actItem.key;
              return (
                <button
                  key={actItem.key}
                  type="button"
                  className={btnClass}
                  disabled={recoveryBusy}
                  onClick={() => void handleTriggerAction(actItem)}
                >
                  {isThisBusy ? "处理中…" : actItem.label}
                </button>
              );
            })}
          </div>
        </div>
      </section>
    </div>
  );
}
