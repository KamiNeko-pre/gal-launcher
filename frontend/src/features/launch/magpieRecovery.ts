import { getLauncherApi, normalizeApiError } from "../../api/client";
import type { MagpieSessionStatus } from "../../domain/types";
import { useUiStore } from "../../stores/uiStore";
import { useLibraryStore } from "../../stores/libraryStore";

export const scalingNoticeId = (sessionId: string) => `magpie-scaling-${sessionId}`;
export const integrationWarningNoticeId = (sessionId: string) => `steam-integration-warning-${sessionId}`;
export const presetWarningNoticeId = (sessionId: string) => `magpie-preset-${sessionId}`;

export function showScalingFailure(status: MagpieSessionStatus) {
  const ui = useUiStore.getState();
  const api = getLauncherApi();
  const { gameId, sessionId, code } = status;
  const title = useLibraryStore.getState().gamesById[gameId]?.title || "当前游戏";
  if (code === "integration_warning") {
    ui.pushErrorNotice({
      id: integrationWarningNoticeId(sessionId),
      severity: "banner",
      title: `「${title}」已启动，但增强工具联动出现异常`,
      guidance: status.message || "请检查增强工具路径与联动配置，不影响继续游玩。",
      details: status.message,
      actions: [
        {
          label: "前往工具设置",
          variant: "primary",
          run: () => ui.setIsThemeOpen(true, "tools")
        }
      ]
    });
    return;
  }
  if (code === "preset_warning") {
    ui.pushErrorNotice({
      id: presetWarningNoticeId(sessionId),
      severity: "banner",
      title: `「${title}」超分画质预设应用异常`,
      guidance: status.message || "预设未能写入，游戏将继续使用默认超分配置。",
      details: status.message,
      actions: [
        {
          label: "前往工具设置",
          variant: "secondary",
          run: () => ui.setIsThemeOpen(true, "tools")
        }
      ]
    });
    return;
  }
  const selectPath = ["missing", "missing_file", "filename"].includes(code);
  const hints: Record<string, string> = {
    window_missing: "等主游戏窗口出现并取消最小化，再点「只重试超分」。",
    window_mode_required: "先在游戏的显示设置里切换为窗口模式，再重试。",
    magpie_not_ready: "先打开 Magpie，等主界面正常显示后再重试。",
    magpie_exited_early: "请单独打开已配置的 Magpie.exe，按它显示的错误处理后再重试。",
    scaling_failed: "请确认 Magpie 可以单独打开，游戏窗口未最小化后再重试。",
    scaling_unverified: "请先确认 Magpie 的捕获方式和缩放预设可用，再重试。"
  };
  const bindAndRetry = async () => {
    try {
      if (selectPath) {
        const picked = await api.import.pickLaunchFile();
        if (!picked?.executablePath) {
          showScalingFailure(status);
          return;
        }
        await api.integration.selectExistingEnhancementTool("magpie", picked.executablePath);
      }
      const next = await api.session.retryMagpieScaling(gameId, sessionId);
      if (next.code === "scaled") ui.showToast(`「${title}」已确认开启超分`);
      else if (next.code === "session_ended") ui.showToast("这次游戏会话已结束，没有重启游戏。");
      else showScalingFailure(next);
    } catch (error) {
      showScalingFailure({ ...status, message: normalizeApiError(error).message });
    }
  };
  ui.pushErrorNotice({
    id: scalingNoticeId(sessionId),
    severity: "banner",
    title: `「${title}」已启动，超分尚未确认开启`,
    guidance: (selectPath ? "选择本机使用的 Magpie.exe，将保存为今后的超分工具路径。" : hints[code] || status.message) + " 可以继续原画游玩，不用重启游戏。",
    details: status.message,
    actionLabel: selectPath ? "选择 Magpie.exe 并重试" : "只重试超分",
    onRecover: bindAndRetry,
  });
}
