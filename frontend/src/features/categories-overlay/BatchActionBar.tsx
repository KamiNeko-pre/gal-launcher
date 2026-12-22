import { useEffect, useState } from "react";
import { ChevronDown, ChevronUp, RefreshCw, Trash2 } from "lucide-react";
import { getLauncherApi, normalizeApiError } from "../../api/client";
import { ENHANCEMENT_TOOL_META } from "../../components/faultDiagnostics";
import { GAME_STATUSES, type Bookshelf, type Game, type GamePatch, type GameStatus, type SoftDeleteResult } from "../../domain/types";
import { useUiStore } from "../../stores/uiStore";

export interface BatchActionBarProps {
  selectedIds: string[];
  games: Game[];
  bookshelves: Bookshelf[];
  currentShelf?: Bookshelf;
  addingTo: string;
  destination: string;
  onDestinationChange: (value: string) => void;
  onSelectAll: () => void;
  onClearSelection: () => void;
  onAssignShelf: () => Promise<void>;
  onRemoveFromShelf: () => Promise<void>;
  onPatchGame: (id: string, patch: GamePatch) => Promise<Game>;
  onSoftDelete: (ids: string[], reason?: string) => Promise<SoftDeleteResult>;
  onExit: () => void;
  onToast: (message: string) => void;
  onError: (title: string, guidance: string, details: string, onRetry?: () => Promise<void> | void) => void;
}

type ToolBatchAction = "" | "le-on" | "le-off" | "magpie-on" | "magpie-off";

async function settleBatchUpdates<T>(
  ids: readonly string[],
  worker: (id: string) => Promise<T>
): Promise<{ succeeded: number; failedIds: string[]; firstError: unknown }> {
  const results = await Promise.allSettled(ids.map((id) => worker(id)));
  const failedIds: string[] = [];
  let succeeded = 0;
  let firstError: unknown = null;
  results.forEach((res, idx) => {
    if (res.status === "fulfilled") {
      succeeded += 1;
    } else {
      failedIds.push(ids[idx]);
      if (firstError === null) firstError = res.reason;
    }
  });
  return { succeeded, failedIds, firstError };
}

export function BatchActionBar({
  selectedIds,
  games,
  bookshelves,
  currentShelf,
  addingTo,
  destination,
  onDestinationChange,
  onSelectAll,
  onClearSelection,
  onAssignShelf,
  onRemoveFromShelf,
  onPatchGame,
  onSoftDelete,
  onExit,
  onToast,
  onError
}: BatchActionBarProps) {
  const [topicInput, setTopicInput] = useState("");
  const [batchStatus, setBatchStatus] = useState<GameStatus | "">("");
  const [toolAction, setToolAction] = useState<ToolBatchAction>("");
  const [moreOpen, setMoreOpen] = useState(false);
  const [confirmTrash, setConfirmTrash] = useState(false);
  const [busy, setBusy] = useState(false);

  const count = selectedIds.length;
  const disabled = busy || count === 0;

  useEffect(() => {
    if (count === 0) setConfirmTrash(false);
  }, [count]);

  async function runBatch(
    label: string,
    fn: () => Promise<boolean | void>,
    successMessage: string,
    clearAfter = true
  ) {
    setBusy(true);
    try {
      const done = await fn();
      if (done === false) return;
      onToast(successMessage);
      if (clearAfter) onClearSelection();
    } catch (reason) {
      onError(
        `${label}失败`,
        "部分或全部修改未完成，请稍后重试。",
        normalizeApiError(reason).message,
        () => runBatch(label, fn, successMessage, clearAfter)
      );
    } finally {
      setBusy(false);
    }
  }

  async function handleAssignTopic(mode: "add" | "remove") {
    const topic = topicInput.trim();
    if (!topic || count === 0) return;
    await runBatch(
      mode === "add" ? "批量添加题材" : "批量移除题材",
      async () => {
        const res = await settleBatchUpdates(selectedIds, (id) => {
          const game = games.find((item) => item.id === id);
          const existing = game?.tags ?? [];
          const nextTags =
            mode === "add"
              ? Array.from(new Set([...existing, topic]))
              : existing.filter((item) => item !== topic);
          return onPatchGame(id, { mode: "manual", tags: nextTags });
        });
        if (res.failedIds.length > 0) {
          throw new Error(
            `成功 ${res.succeeded} 部，失败 ${res.failedIds.length} 部：${normalizeApiError(res.firstError).message}`
          );
        }
        setTopicInput("");
      },
      mode === "add"
        ? `已为 ${count} 部游戏添加题材「${topic}」`
        : `已从 ${count} 部游戏移除题材「${topic}」`
    );
  }

  async function handleApplyStatus(status: GameStatus) {
    if (!status || count === 0) return;
    setBatchStatus(status);
    await runBatch(
      "批量修改状态",
      async () => {
        const res = await settleBatchUpdates(selectedIds, (id) =>
          onPatchGame(id, { mode: "manual", status })
        );
        setBatchStatus("");
        if (res.failedIds.length > 0) {
          throw new Error(
            `成功 ${res.succeeded} 部，失败 ${res.failedIds.length} 部：${normalizeApiError(res.firstError).message}`
          );
        }
      },
      `已将 ${count} 部游戏状态改为「${status}」`
    );
  }

  async function handleApplyTool() {
    if (!toolAction || count === 0) return;
    const action = toolAction;
    const labelMap: Record<Exclude<ToolBatchAction, "">, string> = {
      "le-on": "开启 Locale Emulator 转区",
      "le-off": "关闭 Locale Emulator 转区",
      "magpie-on": "开启 Magpie 缩放",
      "magpie-off": "关闭 Magpie 缩放"
    };
    await runBatch(
      "批量更新启动增强",
      async () => {
        let resolvedToolPath = "";
        if (action === "le-on" || action === "magpie-on") {
          const toolId = action === "le-on" ? "localeEmulator" : "magpie";
          const meta = ENHANCEMENT_TOOL_META[toolId];
          const tools = await getLauncherApi().integration.getEnhancementTools();
          const toolStatus = tools.find((item) => item.id === toolId);
          if (toolStatus?.status !== "available") {
            useUiStore.getState().pushErrorNotice({
              severity: "modal",
              code: `batch-missing-${toolId}`,
              title: `尚未配置 ${meta.name}，无法批量开启`,
              guidance: `当前电脑尚未就绪 ${meta.name}（${meta.executable}）。请先在设置中绑定已有程序或安装后再批量开启，避免后续启动全部报错。`,
              actions: [
                {
                  label: "前往设置配置工具",
                  variant: "primary",
                  run: () => {
                    useUiStore.getState().setIsCategoriesOpen(false);
                    useUiStore.getState().setIsThemeOpen(true, "tools");
                  }
                }
              ]
            });
            return false;
          }
          resolvedToolPath = toolStatus.executablePath || "";
        }

        const res = await settleBatchUpdates(selectedIds, (id) => {
          const game = games.find((item) => item.id === id);
          if (action === "le-on" || action === "le-off") {
            return onPatchGame(id, {
              mode: "manual",
              localeEmulator: {
                enabled: action === "le-on",
                executablePath:
                  game?.localeEmulator?.executablePath ||
                  (action === "le-on" ? resolvedToolPath : "")
              }
            });
          }
          return onPatchGame(id, { mode: "manual", magpieEnabled: action === "magpie-on" });
        });
        if (res.failedIds.length > 0) {
          throw new Error(
            `成功 ${res.succeeded} 部，失败 ${res.failedIds.length} 部：${normalizeApiError(res.firstError).message}`
          );
        }
        setToolAction("");
        return true;
      },
      `已为 ${count} 部游戏${labelMap[action]}`
    );
  }

  async function handleBatchEnqueueMetadata() {
    if (count === 0) return;
    await runBatch(
      "批量加入资料刮削队列",
      async () => {
        await getLauncherApi().metadata.enqueueMetadata(selectedIds);
        setMoreOpen(false);
      },
      `已将 ${count} 部游戏加入后台资料匹配队列`
    );
  }

  async function handleConfirmBatchTrash() {
    if (count === 0) return;
    await runBatch(
      "批量移入最近移除",
      async () => {
        const result = await onSoftDelete(selectedIds, "batch-organize");
        setConfirmTrash(false);
        if (result.removed.length === 0 || result.skipped.length > 0 || result.missing.length > 0) {
          const titleById = new Map(games.map((g) => [g.id, g.title]));
          const reasons = [
            ...result.skipped.map((item) => `已跳过（${titleById.get(item.id) || item.id}）：${item.reason}`),
            ...result.missing.map((item) => `未找到（${titleById.get(item.id) || item.id}）：${item.reason}`)
          ];
          useUiStore.getState().pushErrorNotice({
            severity: "modal",
            title: result.removed.length === 0 ? "未能将所选游戏移入最近移除" : "批量移入最近移除部分未完成",
            guidance:
              result.removed.length === 0
                ? "所选游戏未被移除。如有游戏正在运行，请先退出后再试。"
                : `已移入 ${result.removed.length} 部，另有 ${result.skipped.length + result.missing.length} 项未能移入。`,
            details: reasons.join("\n") || "后端未移除任何所选作品。"
          });
          if (result.removed.length > 0) {
            onClearSelection();
          }
          return false;
        }
      },
      `已将 ${count} 部游戏移入最近移除`
    );
  }

  return (
    <div className="category-selection-wrap">
      {!addingTo && moreOpen && (
        <div className="batch-more-panel" role="region" aria-label="更多批量操作">
          <div className="category-topic-assignment">
            <input
              aria-label="新题材"
              value={topicInput}
              disabled={busy}
              onChange={(e) => setTopicInput(e.target.value)}
              placeholder="题材名，如：悬疑"
              maxLength={24}
            />
            <button type="button" disabled={disabled || !topicInput.trim()} onClick={() => void handleAssignTopic("add")}>
              添加题材
            </button>
            <button type="button" disabled={disabled || !topicInput.trim()} onClick={() => void handleAssignTopic("remove")}>
              移除题材
            </button>
          </div>

          <div className="category-topic-assignment">
            <select
              aria-label="批量启动增强"
              value={toolAction}
              disabled={busy}
              onChange={(e) => setToolAction(e.target.value as ToolBatchAction)}
            >
              <option value="">LE / Magpie…</option>
              <option value="le-on">开启 LE 转区</option>
              <option value="le-off">关闭 LE 转区</option>
              <option value="magpie-on">开启 Magpie</option>
              <option value="magpie-off">关闭 Magpie</option>
            </select>
            <button type="button" disabled={disabled || !toolAction} onClick={() => void handleApplyTool()}>
              应用
            </button>
          </div>

          <button type="button" disabled={disabled} onClick={() => void handleBatchEnqueueMetadata()}>
            <RefreshCw size={14} /> 批量刮削资料
          </button>
        </div>
      )}

      <div className="category-selection-bar" role="region" aria-label="批量操作工具栏">
        <strong>已选 {count} 部</strong>
        <button type="button" disabled={busy} onClick={onSelectAll}>
          全选当前结果
        </button>
        {count > 0 && (
          <button type="button" disabled={busy} onClick={onClearSelection}>
            清空选择
          </button>
        )}

        {!addingTo && (
          <select
            aria-label="目标分类"
            value={destination}
            disabled={busy}
            onChange={(e) => onDestinationChange(e.target.value)}
          >
            <option value="">归入书架…</option>
            {bookshelves.map((item) => (
              <option key={item.id} value={item.id}>
                {item.name}
              </option>
            ))}
          </select>
        )}
        <button
          type="button"
          className="primary"
          disabled={disabled || !(addingTo || destination)}
          onClick={() => void onAssignShelf()}
        >
          加入分类
        </button>
        {currentShelf && !addingTo && (
          <button type="button" disabled={disabled} onClick={() => void onRemoveFromShelf()}>
            移出当前分类
          </button>
        )}

        {!addingTo && (
          <>
            <select
              aria-label="批量状态"
              value={batchStatus}
              disabled={disabled}
              onChange={(e) => {
                const next = e.target.value as GameStatus | "";
                if (next) void handleApplyStatus(next);
              }}
            >
              <option value="">改状态…</option>
              {GAME_STATUSES.map((status) => (
                <option key={status} value={status}>
                  {status}
                </option>
              ))}
            </select>

            <button
              type="button"
              aria-expanded={moreOpen}
              onClick={() => setMoreOpen((v) => !v)}
            >
              批量更多 {moreOpen ? <ChevronUp size={14} /> : <ChevronDown size={14} />}
            </button>

            {confirmTrash ? (
              <span className="batch-inline-confirm" role="group" aria-label="确认移入最近移除">
                <span>移入 {count} 部（30天内可恢复）？</span>
                <button type="button" disabled={busy} onClick={() => setConfirmTrash(false)}>
                  放弃
                </button>
                <button
                  type="button"
                  className="category-batch-danger"
                  disabled={disabled}
                  onClick={() => void handleConfirmBatchTrash()}
                >
                  确认移入
                </button>
              </span>
            ) : (
              <button
                type="button"
                className="category-batch-danger"
                disabled={disabled}
                onClick={() => setConfirmTrash(true)}
              >
                <Trash2 size={14} /> 移入最近移除
              </button>
            )}
          </>
        )}

        <button type="button" disabled={busy} onClick={onExit}>
          取消
        </button>
      </div>
    </div>
  );
}
