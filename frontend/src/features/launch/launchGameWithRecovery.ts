import { getLauncherApi, normalizeApiError } from "../../api/client";
import { ENHANCEMENT_TOOL_META } from "../../components/faultDiagnostics";
import { isVirtualWishlistGame } from "../../domain/gameUtils";
import type { Game } from "../../domain/types";
import { useFilterStore } from "../../stores/filterStore";
import { useLibraryStore } from "../../stores/libraryStore";
import { useSessionStore } from "../../stores/sessionStore";
import { useUiStore } from "../../stores/uiStore";

export function showSteamUnobservedNotice(gameId: string, root?: string, message?: string): void {
  const { pushErrorNotice, showToast } = useUiStore.getState();
  const { patchGame } = useLibraryStore.getState();
  pushErrorNotice({
    id: `steam-observation-${gameId}`,
    title: "已发出启动请求，本次未计时",
    guidance: message || "请先查看游戏窗口，不要重复启动。",
    steps: [
      root
        ? "下次想记录时长，请绑定这部游戏真正显示窗口的 .exe，不要选 Steam 客户端或设置程序。"
        : "确认游戏已安装，重新扫描本机 Steam，并在导入列表选择实际游戏程序。"
    ],
    actions: root
      ? [
          {
            label: "为下次启动绑定游戏程序",
            variant: "primary",
            run: async () => {
              const picked = await getLauncherApi().import.pickLaunchFile(root);
              if (!picked) return;
              const path = picked.executablePath;
              const normalized = root.replace(/[\\/]+$/, "").toLowerCase() + "\\";
              if (!path.toLowerCase().startsWith(normalized) || !path.toLowerCase().endsWith(".exe")) {
                throw new Error("请选择该游戏安装目录内的 .exe 文件。");
              }
              await patchGame(gameId, { mode: "system", launchTargetPath: path });
              showToast("已保存；下次仍从启动器启动，不会重新打开当前游戏。");
            }
          }
        ]
      : []
  });
}

function pushIntegrationWarningNotice(gameId: string, warning: string): void {
  const { pushErrorNotice, setIsThemeOpen } = useUiStore.getState();
  pushErrorNotice({
    id: `launch-integration-warning-${gameId}`,
    severity: "banner",
    code: "INTEGRATION_WARNING",
    title: "游戏已启动，但增强工具联动出现异常",
    guidance: warning,
    actions: [
      {
        label: "前往工具设置",
        variant: "primary",
        run: () => {
          setIsThemeOpen(true, "tools");
        }
      }
    ]
  });
}

/**
 * Shared launch entrypoint used by ThemeHost, ContextMenu, and Gamepad controls.
 * Handles wishlist/archived guards and actionable one-click launch recovery.
 */
export async function launchGameWithRecovery(game: Game): Promise<void> {
  const { setLaunchingGameId, startSession } = useSessionStore.getState();
  const { pushErrorNotice, showToast, openEditor, setIsThemeOpen, setIsInfoOpen } = useUiStore.getState();
  const { setSelectedId } = useFilterStore.getState();
  const { patchGame } = useLibraryStore.getState();

  if (game.archived) {
    pushErrorNotice({
      id: `launch-archived-${game.id}`,
      code: "GAME_ARCHIVED",
      title: "该作品已封存",
      guidance: "游戏本体已移出或路径已清空，仅保留托管存档和游玩记录。请先重新绑定本地游戏后再启动。",
      actionLabel: "打开详情解除封存",
      onRecover: () => {
        setSelectedId(game.id);
        setIsInfoOpen(true);
      }
    });
    return;
  }

  if (isVirtualWishlistGame(game)) {
    pushErrorNotice({
      id: `launch-wishlist-${game.id}`,
      code: "WISHLIST_UNBOUND",
      title: "「想玩」作品尚未绑定启动文件",
      guidance: "这是一条愿望单记录，还没有关联本地游戏程序。安装游戏后绑定启动文件即可直接启动并计时。",
      actions: [
        {
          label: "去绑定启动文件",
          variant: "primary",
          run: () => {
            openEditor(game.id);
          }
        },
        {
          label: "查看作品详情",
          variant: "secondary",
          run: () => {
            setSelectedId(game.id);
            setIsInfoOpen(true);
          }
        }
      ]
    });
    return;
  }

  setLaunchingGameId(game.id);
  try {
    const result = await getLauncherApi().session.launchGame(game.id);
    if (result.launched) {
      if (result.sessionId) {
        startSession({
          gameId: game.id,
          sessionId: result.sessionId,
          startedAt: result.startedAt || new Date().toISOString(),
          tracked: result.tracked
        });
      } else {
        setLaunchingGameId(null);
        if (result.recovery === "select-launch-file" && game.executablePath?.toLowerCase().startsWith("steam://")) {
          showSteamUnobservedNotice(game.id, result.suggestedWorkingDirectory, result.details || result.integrationWarning);
          if (result.integrationWarning) pushIntegrationWarningNotice(game.id, result.integrationWarning);
          return;
        }
        if (!result.integrationWarning) showToast("已向 Steam 发送启动请求");
      }
      if (result.integrationWarning) pushIntegrationWarningNotice(game.id, result.integrationWarning);
      return;
    }

    setLaunchingGameId(null);
    if (result.reason === "uac-cancelled") {
      showToast(result.details || "已取消管理员权限授权，未启动游戏");
      return;
    }
    if (result.reason === "cancelled" && !result.details?.trim()) {
      showToast("已取消启动");
      return;
    }
    if (result.reason === "missing-working-directory" && result.suggestedWorkingDirectory) {
      const suggestedDir = result.suggestedWorkingDirectory;
      pushErrorNotice({
        id: `launch-workdir-${game.id}`,
        code: result.reason,
        title: "工作目录不可用",
        guidance: `${result.details || "当前工作目录不存在"}。建议使用：${suggestedDir}`,
        actionLabel: "使用建议目录并启动",
        onRecover: async () => {
          const updated = await patchGame(game.id, { mode: "system", workingDirectory: suggestedDir });
          await launchGameWithRecovery(updated);
        },
        secondaryLabel: "手动编辑",
        onSecondary: () => {
          openEditor(game.id);
        }
      });
      return;
    }

    if (result.recovery === "select-locale-tool") {
      const api = getLauncherApi();
      const leMeta = ENHANCEMENT_TOOL_META.localeEmulator;
      const applyResolvedLocaleAndLaunch = async (executablePath: string | null | undefined) => {
        let nextGame = game;
        if (executablePath && useLibraryStore.getState().gamesById[game.id]) {
          nextGame = await patchGame(game.id, {
            mode: "system",
            localeEmulator: { enabled: true, executablePath }
          });
        }
        await launchGameWithRecovery(nextGame);
      };

      const showDownloadConfirmPrompt = () => {
        pushErrorNotice({
          code: "confirm-download-locale-tool",
          title: `确认下载 ${leMeta.name}`,
          guidance: `是否在线下载并部署 ${leMeta.name}（${leMeta.sizeHint}，${leMeta.downloadNote}）？装好后将自动启动游戏。`,
          actionLabel: "确认下载安装并启动",
          onRecover: async () => {
            const installed = await api.integration.installEnhancementTool("localeEmulator");
            if (installed.status !== "available") {
              throw new Error("Locale Emulator 安装未完成");
            }
            await applyResolvedLocaleAndLaunch(installed.executablePath);
          },
          secondaryLabel: "前往设置/导入本地包",
          onSecondary: () => {
            setIsThemeOpen(true, "tools");
          }
        });
      };

      const showSelectLocalePrompt = () => {
        pushErrorNotice({
          code: result.reason || result.recovery,
          title: "未配置转区工具",
          guidance: `${result.details || "当前作品启用了转区启动，但尚未找到可用的 Locale Emulator（LEProc.exe）。"} 若本机已安装，请先选择已有 LEProc.exe 路径。`,
          actionLabel: "选择已有 LEProc.exe",
          onRecover: async () => {
            const picked = await api.import.pickLaunchFile();
            if (!picked?.executablePath) {
              showToast("已取消选择；如本机未安装，可点击“没有，去下载安装”");
              showSelectLocalePrompt();
              return;
            }
            const bound = await api.integration.selectExistingEnhancementTool("localeEmulator", picked.executablePath);
            if (bound.status !== "available") {
              throw new Error("Locale Emulator 路径校验未通过");
            }
            await applyResolvedLocaleAndLaunch(bound.executablePath);
          },
          secondaryLabel: "没有，去下载安装",
          onSecondary: () => {
            showDownloadConfirmPrompt();
          },
          actions: [
            {
              label: "选择已有 LEProc.exe",
              variant: "primary",
              run: async () => {
                const picked = await api.import.pickLaunchFile();
                if (!picked?.executablePath) {
                  showToast("已取消选择；如本机未安装，可点击“没有，去下载安装”");
                  showSelectLocalePrompt();
                  return;
                }
                const bound = await api.integration.selectExistingEnhancementTool("localeEmulator", picked.executablePath);
                if (bound.status !== "available") {
                  throw new Error("Locale Emulator 路径校验未通过");
                }
                await applyResolvedLocaleAndLaunch(bound.executablePath);
              }
            },
            {
              label: "没有，去下载安装",
              variant: "secondary",
              run: () => {
                showDownloadConfirmPrompt();
              }
            },
            {
              label: "关闭转区直接启动",
              variant: "secondary",
              run: async () => {
                const updated = await patchGame(game.id, {
                  mode: "system",
                  localeEmulator: {
                    enabled: false,
                    executablePath: game.localeEmulator?.executablePath || ""
                  }
                });
                await launchGameWithRecovery(updated);
              }
            }
          ]
        });
      };

      showSelectLocalePrompt();
      return;
    }

    if (result.recovery === "launch-without-locale") {
      pushErrorNotice({
        code: result.reason || result.recovery,
        title: "转区工具不兼容当前游戏",
        guidance: result.details || "该游戏可能为 64 位程序或与 Locale Emulator 不兼容，可关闭转区后直接启动。",
        actionLabel: "关闭转区直接启动",
        onRecover: async () => {
          const updated = await patchGame(game.id, {
            mode: "system",
            localeEmulator: {
              enabled: false,
              executablePath: game.localeEmulator?.executablePath || ""
            }
          });
          await launchGameWithRecovery(updated);
        },
        secondaryLabel: "检查配置",
        onSecondary: () => {
          openEditor(game.id);
        }
      });
      return;
    }

    if (result.recovery === "select-launch-file") {
      pushErrorNotice({
        code: result.reason || result.recovery,
        title: "未找到有效启动文件",
        guidance: result.details || "请重新选择启动文件或确认游戏目录。",
        actionLabel: "选择启动文件",
        onRecover: () => {
          openEditor(game.id);
        },
        secondaryLabel: "打开所在目录",
        onSecondary: async () => {
          const target = game.installPath || game.workingDirectory;
          if (target) await getLauncherApi().window.openPath(target);
        }
      });
      return;
    }

    if (result.reason === "cancelled") {
      pushErrorNotice({
        code: result.reason,
        title: "游戏正在运行或启动中",
        guidance: result.details || "当前已有正在进行的启动或游戏进程。",
        actions: [
          {
            label: "打开所在目录",
            variant: "secondary",
            run: async () => {
              const target = game.installPath || game.workingDirectory;
              if (target) await getLauncherApi().window.openPath(target);
            }
          },
          {
            label: "检查启动配置",
            variant: "secondary",
            run: () => {
              openEditor(game.id);
            }
          }
        ]
      });
      return;
    }

    pushErrorNotice({
      code: result.reason,
      title: "未能启动游戏",
      guidance: result.details || "请检查启动文件路径与工作目录设置。",
      actionLabel: result.reason === "missing-working-directory" ? "修复工作目录" : "检查启动配置",
      onRecover: () => {
        openEditor(game.id);
      },
      secondaryLabel: "重试启动",
      onSecondary: () => launchGameWithRecovery(game)
    });
  } catch (error) {
    setLaunchingGameId(null);
    const normalized = normalizeApiError(error, "启动游戏失败");
    pushErrorNotice({
      code: normalized.code,
      title: "启动游戏失败",
      guidance: "可点击“重试启动”，或在编辑资料中核对启动路径与管理员权限设置。",
      details: normalized.message,
      actionLabel: "重试启动",
      onRecover: () => launchGameWithRecovery(game),
      secondaryLabel: "检查启动配置",
      onSecondary: () => {
        openEditor(game.id);
      }
    });
  }
}
