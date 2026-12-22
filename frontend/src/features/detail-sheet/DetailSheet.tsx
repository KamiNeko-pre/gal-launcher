import { useEffect, useState } from "react";
import {
  BookOpen,
  ChevronDown,
  Edit3,
  Eye,
  EyeOff,
  FolderOpen,
  Gamepad2,
  ImagePlus,
  Languages,
  RefreshCw,
  Sparkles,
  Subtitles,
  Trash2,
  X
} from "lucide-react";
import { getLauncherApi, normalizeApiError } from "../../api/client";
import { ENHANCEMENT_TOOL_META } from "../../components/faultDiagnostics";
import { resolveDisplayTitle } from "../../domain/displayTitle";
import {
  formatBgmRating,
  formatDate,
  hasLaunchTarget,
  isVirtualWishlistGame,
  metadataSourceLabel,
  statusMeta
} from "../../domain/gameUtils";
import { displayPlaySeconds, formatPlayTime, getRecentTwoWeeksSeconds } from "../../domain/playTime";
import { isGameNsfw, resolveEffectiveNsfwMode } from "../../domain/nsfw";
import type { EnhancementToolId, GamePatch, GameStatus, MagpiePresetId, MagpiePresetOption, TranslatorToolSettings } from "../../domain/types";
import { useFilterStore } from "../../stores/filterStore";
import { useLibraryStore } from "../../stores/libraryStore";
import { useSessionStore } from "../../stores/sessionStore";
import { useTaskStore } from "../../stores/taskStore";
import { useUiStore } from "../../stores/uiStore";
import { formatEnhancementProgress } from "../settings/EnhancementToolsSection";
import { DetailSheetMetadataSection } from "./DetailSheetMetadataSection";
import {
  FALLBACK_MAGPIE_PRESETS,
  MagpiePresetModal,
  isMagpiePresetId,
  readLastMagpiePreset,
  rememberLastMagpiePreset,
  resolveMagpiePresetLabel
} from "./MagpiePresetModal";
import { PersonalReviewBlock } from "./PersonalReviewBlock";
import { PlayTimeAdjustmentForm } from "./PlayTimeAdjustmentForm";
import "./SideSheet.css";

interface PendingToolSetup {
  toolId: EnhancementToolId;
  step: "ask-existing" | "confirm-download";
}

export function DetailSheet() {
  const isOpen = useUiStore((s) => s.isInfoOpen);
  const setIsInfoOpen = useUiStore((s) => s.setIsInfoOpen);
  const openEditor = useUiStore((s) => s.openEditor);
  const openCoverPicker = useUiStore((s) => s.openCoverPicker);
  const openMetadataPicker = useUiStore((s) => s.openMetadataPicker);
  const setIsThemeOpen = useUiStore((s) => s.setIsThemeOpen);
  const pushErrorNotice = useUiStore((s) => s.pushErrorNotice);
  const showToast = useUiStore((s) => s.showToast);
  const privacy = useUiStore((s) => s.privacy);
  const bossPrivacyActive = useUiStore((s) => s.bossPrivacyActive);

  const selectedId = useFilterStore((s) => s.selectedId);
  const collectionScope = useFilterStore((s) => s.collectionScope);
  const selectCollectionScope = useFilterStore((s) => s.selectCollectionScope);
  const setSelectedId = useFilterStore((s) => s.setSelectedId);
  const displayTitlePreference = useFilterStore((s) => s.displayTitlePreference);

  const rawGame = useLibraryStore((s) => (selectedId ? s.gamesById[selectedId] ?? null : null));
  const installStatus = useLibraryStore((s) => (selectedId ? s.installStatusByGameId[selectedId] ?? null : null));
  const applyAuthoritativeGame = useLibraryStore((s) => s.applyAuthoritativeGame);
  const applyInstallStatusBatch = useLibraryStore((s) => s.applyInstallStatusBatch);
  const patchGame = useLibraryStore((s) => s.patchGame);
  const softDeleteGames = useLibraryStore((s) => s.softDeleteGames);

  const activeSession = useSessionStore((s) => (selectedId ? s.activeSessions[selectedId] ?? null : null));
  const isEnhancementBusy = useTaskStore((s) => s.enhancementTool.active);
  const enhancementProgress = useTaskStore((s) => s.enhancementTool.progress);

  const [deletePending, setDeletePending] = useState(false);
  const [ratingBusy, setRatingBusy] = useState(false);
  const [blurBusy, setBlurBusy] = useState(false);
  const [lunaBusy, setLunaBusy] = useState(false);
  const [bindingLaunchFile, setBindingLaunchFile] = useState(false);
  const [installingTool, setInstallingTool] = useState<EnhancementToolId | null>(null);
  const [pendingToolSetup, setPendingToolSetup] = useState<PendingToolSetup | null>(null);
  const [magpiePresets, setMagpiePresets] = useState<MagpiePresetOption[]>([]);
  const [magpiePresetModal, setMagpiePresetModal] = useState<{
    mode: "enable" | "change";
    verb: "enabled" | "bound" | "installed";
  } | null>(null);
  const [magpiePresetSaving, setMagpiePresetSaving] = useState(false);

  useEffect(() => {
    setDeletePending(false);
    setPendingToolSetup(null);
    setMagpiePresetModal(null);
  }, [rawGame?.id]);

  useEffect(() => {
    if (!isOpen || magpiePresets.length > 0) return;
    let active = true;
    void getLauncherApi()
      .integration.getMagpiePresets()
      .then((list) => {
        if (active && Array.isArray(list) && list.length > 0) {
          setMagpiePresets(list);
        }
      })
      .catch((error) => {
        console.warn("[detail] getMagpiePresets failed", normalizeApiError(error).message);
      });
    return () => {
      active = false;
    };
  }, [isOpen, magpiePresets.length]);

  const game = rawGame
    ? activeSession
      ? {
          ...rawGame,
          currentSessionId: activeSession.sessionId,
          currentSessionStartedAt: activeSession.startedAt,
          currentSessionObservedSeconds: activeSession.observedSeconds,
          currentSessionObservedAt: activeSession.observedAt,
          currentSessionMonitoringState: activeSession.monitoringState
        }
      : rawGame
    : null;

  const shownTitle = game ? resolveDisplayTitle(game, displayTitlePreference) : "";
  const totalSeconds = game ? displayPlaySeconds(game) : 0;
  const recentTwoWeeks = game ? getRecentTwoWeeksSeconds(game) : 0;
  const isRunning = Boolean(activeSession || game?.currentSessionStartedAt);

  async function handleRetryBgm() {
    if (!game) return;
    setRatingBusy(true);
    try {
      const updated = await getLauncherApi().metadata.lookupBangumiRating(game.id);
      applyAuthoritativeGame(updated);
      if (updated.bgmRatingStatus === "success" && updated.bgmScore) {
        showToast(`已更新 Bangumi 评分：${updated.bgmScore.toFixed(1)}`);
      } else if (updated.bgmRatingStatus === "success") {
        showToast("Bangumi 已匹配到条目，但当前暂无评分");
      } else if (updated.bgmRatingStatus === "no_match") {
        showToast("未在 Bangumi 匹配到该作品评分，可尝试核对原名后重查");
      }
    } catch (error) {
      pushErrorNotice({
        title: "Bangumi 评分查询失败",
        guidance: "请稍后点击“重新查询”。",
        details: normalizeApiError(error).message,
        actionLabel: "重新查询",
        onRecover: () => handleRetryBgm()
      });
    } finally {
      setRatingBusy(false);
    }
  }

  async function handleOpenBgm() {
    if (!game) return;
    try {
      const res = await getLauncherApi().metadata.openBangumi(game.id);
      if (res.game) applyAuthoritativeGame(res.game);
      if (res.matched === false) {
        showToast(res.error || "未找到对应的 Bangumi 条目");
      } else if (!res.url && res.error) {
        showToast(res.error);
      }
    } catch (error) {
      pushErrorNotice({
        title: "Bangumi 页面未能打开",
        guidance: "点击“重新打开 Bangumi”再试一次。",
        details: normalizeApiError(error).message,
        actionLabel: "重新打开 Bangumi",
        onRecover: () => handleOpenBgm()
      });
    }
  }

  async function applyReadyToolAction(
    toolId: EnhancementToolId,
    executablePath: string | null | undefined,
    verb: "enabled" | "bound" | "installed"
  ) {
    if (!game) return;
    const api = getLauncherApi();
    if (toolId === "magpie") {
      if (!isMagpiePresetId(game.magpiePresetId)) {
        setMagpiePresetModal({ mode: "enable", verb });
        return;
      }
      const presetId = game.magpiePresetId;
      const presetLabel = resolveMagpiePresetLabel(presetId, magpiePresets);
      await patchGame(game.id, {
        mode: "system",
        magpieEnabled: true,
        magpiePresetId: presetId
      });
      rememberLastMagpiePreset(presetId);
      showToast(
        verb === "installed"
          ? `已下载安装并启用超分（${presetLabel}）`
          : verb === "bound"
            ? `已绑定已有 Magpie 并启用超分（${presetLabel}）`
            : `已启用超分（${presetLabel}）`
      );
      return;
    }
    if (toolId === "localeEmulator") {
      await patchGame(game.id, {
        mode: "system",
        localeEmulator: {
          enabled: true,
          executablePath: executablePath || game.localeEmulator?.executablePath || ""
        }
      });
      showToast(
        verb === "installed"
          ? "已下载安装并启用转区启动"
          : verb === "bound"
            ? "已绑定已有 LEProc 并启用转区启动"
            : "已启用转区启动"
      );
      return;
    }
    const res = await api.integration.launchLunaForGame(game.id);
    if (verb === "installed") {
      showToast("已下载安装并启动 LunaTranslator（独立作品配置）");
    } else if (verb === "bound") {
      showToast("已绑定已有 LunaTranslator 并启动（独立作品配置）");
    } else {
      showToast(res.message || (res.launched ? "已启动 LunaTranslator（独立作品配置）" : "LunaTranslator 未启动"));
    }
  }

  async function handleBindLaunchFile() {
    if (!game) return;
    setBindingLaunchFile(true);
    try {
      const picked = await getLauncherApi().import.pickLaunchFile(game.executablePath || game.installPath || undefined);
      if (!picked?.executablePath) return;
      const wasWishlist = isVirtualWishlistGame(game);
      const needsWorkingDir =
        !game.workingDirectory?.trim() ||
        !game.executablePath?.trim() ||
        installStatus?.status === "missing-executable";
      const nextPatch: GamePatch = {
        mode: "manual",
        executablePath: picked.executablePath,
        ...(needsWorkingDir && picked.workingDirectory ? { workingDirectory: picked.workingDirectory } : {}),
        ...(!game.installPath?.trim() && picked.workingDirectory ? { installPath: picked.workingDirectory } : {}),
        ...(picked.launchFileType ? { launchFileType: picked.launchFileType } : {}),
        ...(picked.launchIconDataUrl ? { launchIconDataUrl: picked.launchIconDataUrl } : {}),
        ...(wasWishlist ? { status: "未开始" as GameStatus } : {})
      };
      const updated = await patchGame(game.id, nextPatch);
      applyInstallStatusBatch([
        {
          gameId: game.id,
          executableExists: true,
          status: "available",
          checkedAt: new Date().toISOString()
        }
      ]);
      if (wasWishlist && collectionScope === "wishlist") {
        selectCollectionScope("all");
        setSelectedId(updated.id);
      }
      showToast(wasWishlist ? "已绑定启动文件并转入游戏库（未开始）" : "已更新启动文件");
    } catch (error) {
      pushErrorNotice({
        severity: "modal",
        title: "选择启动文件失败",
        guidance: "请确认选择了有效的可执行文件或快捷方式。",
        details: normalizeApiError(error).message,
        actionLabel: "重新选择",
        onRecover: () => handleBindLaunchFile()
      });
    } finally {
      setBindingLaunchFile(false);
    }
  }

  function guardNonLaunchableToolAction(toolLabel: string): boolean {
    if (!game) return true;
    if (game.archived) {
      pushErrorNotice({
        title: "作品已封存",
        guidance: `「${shownTitle}」已封存释放本地空间，请先在下方「存档备份与封存」中重新绑定本地游戏后再配置${toolLabel}。`,
        actions: [
          {
            label: "知道了",
            variant: "primary",
            run: () => {}
          }
        ]
      });
      return true;
    }
    if (isVirtualWishlistGame(game)) {
      pushErrorNotice({
        title: "想玩作品尚未绑定本地程序",
        guidance: `「${shownTitle}」目前在想玩清单中，还没有本地游戏程序，绑定启动文件后即可配置${toolLabel}。`,
        steps: ["下载安装游戏后，点击下方「选择启动文件」选中游戏主程序（.exe）", "绑定后将自动转入本地游戏库并可一键转区、超分和翻译"],
        actionLabel: "选择启动文件",
        onRecover: () => handleBindLaunchFile()
      });
      return true;
    }
    return false;
  }

  async function handleBindExistingTool(toolId: EnhancementToolId) {
    if (!game) return;
    const meta = ENHANCEMENT_TOOL_META[toolId];
    const api = getLauncherApi();
    if (toolId === "lunaTranslator") setLunaBusy(true);
    try {
      const picked = await api.import.pickLaunchFile();
      if (!picked?.executablePath) return;
      const bound = await api.integration.selectExistingEnhancementTool(toolId, picked.executablePath);
      if (bound.status !== "available") {
        throw new Error(`${meta.name} 路径校验未通过`);
      }
      setPendingToolSetup(null);
      await applyReadyToolAction(toolId, bound.executablePath, "bound");
    } catch (error) {
      const normalized = normalizeApiError(error);
      pushErrorNotice({
        code: normalized.code,
        kind: normalized.kind,
        targetPath: normalized.path,
        diagnosticContext: `detail.bind.${toolId}`,
        title: `绑定已有 ${meta.name} 失败`,
        guidance: `请确认选择了有效的 ${meta.executable}；如本机未安装，可选择在线下载或导入本地包。`,
        details: normalized.message,
        actionLabel: `重新选择 ${meta.executable}`,
        onRecover: () => handleBindExistingTool(toolId),
        secondaryLabel: "改为在线下载",
        onSecondary: () => {
          setPendingToolSetup({ toolId, step: "confirm-download" });
        },
        actions: [
          {
            label: `重新选择 ${meta.executable}`,
            variant: "primary",
            run: () => handleBindExistingTool(toolId)
          },
          {
            label: "改为在线下载",
            variant: "secondary",
            run: () => {
              setPendingToolSetup({ toolId, step: "confirm-download" });
            }
          },
          {
            label: "导入本地安装包",
            variant: "secondary",
            run: () => handleConfirmedInstallTool(toolId, true)
          }
        ]
      });
    } finally {
      if (toolId === "lunaTranslator") setLunaBusy(false);
    }
  }

  async function handleConfirmedInstallTool(toolId: EnhancementToolId, fromLocalArchive = false) {
    if (!game) return;
    const meta = ENHANCEMENT_TOOL_META[toolId];
    const api = getLauncherApi();
    if (toolId === "lunaTranslator") setLunaBusy(true);
    try {
      let archivePath: string | undefined;
      if (fromLocalArchive) {
        const pickedArchive = await api.integration.pickEnhancementToolArchive(toolId);
        if (!pickedArchive) return;
        archivePath = pickedArchive;
      }
      useTaskStore.getState().clearEnhancementProgress();
      setPendingToolSetup(null);
      setInstallingTool(toolId);
      if (toolId === "lunaTranslator" && !fromLocalArchive) {
        showToast("正在下载安装 LunaTranslator，如遇杀软拦截请将工具目录加入白名单…");
      }
      const installed = await api.integration.installEnhancementTool(toolId, archivePath);
      if (installed.status !== "available") {
        throw new Error(`${meta.name} 尚未就绪`);
      }
      setInstallingTool(null);
      await applyReadyToolAction(toolId, installed.executablePath, "installed");
    } catch (error) {
      const normalized = normalizeApiError(error);
      pushErrorNotice({
        code: normalized.code,
        kind: normalized.kind,
        targetPath: normalized.path,
        diagnosticContext: `detail.install.${toolId}`,
        title: `安装或启用 ${meta.name} 失败`,
        guidance: "可重试下载安装，或改为选择本机已有程序 / 前往设置导入本地包。",
        details: normalized.message,
        actionLabel: "重试下载安装",
        onRecover: () => handleConfirmedInstallTool(toolId, fromLocalArchive),
        secondaryLabel: "前往设置/导入本地包",
        onSecondary: () => {
          setIsThemeOpen(true, "tools");
        },
        actions: [
          {
            label: "重试下载安装",
            variant: "primary",
            run: () => handleConfirmedInstallTool(toolId, fromLocalArchive)
          },
          {
            label: `选择已有 ${meta.executable}`,
            variant: "secondary",
            run: () => handleBindExistingTool(toolId)
          },
          {
            label: "前往设置/导入本地包",
            variant: "secondary",
            run: () => {
              setIsThemeOpen(true, "tools");
            }
          }
        ]
      });
    } finally {
      setInstallingTool(null);
      if (toolId === "lunaTranslator") setLunaBusy(false);
    }
  }

  async function handleToggleEnhancement(toolId: "localeEmulator" | "magpie") {
    if (!game) return;
    const isCurrentlyEnabled = toolId === "magpie" ? Boolean(game.magpieEnabled) : Boolean(game.localeEmulator?.enabled);
    if (isCurrentlyEnabled) {
      try {
        if (toolId === "magpie") {
          await patchGame(game.id, {
            mode: "system",
            magpieEnabled: false,
            ...(isMagpiePresetId(game.magpiePresetId) ? { magpiePresetId: game.magpiePresetId } : {})
          });
          showToast("已关闭超分");
        } else {
          await patchGame(game.id, {
            mode: "system",
            localeEmulator: { enabled: false, executablePath: game.localeEmulator?.executablePath || "" }
          });
          showToast("已关闭转区启动");
        }
      } catch (error) {
        pushErrorNotice({
          title: toolId === "magpie" ? "关闭超分设置失败" : "关闭转区设置失败",
          guidance: "请稍后重试。",
          details: normalizeApiError(error).message,
          actionLabel: "重试",
          onRecover: () => handleToggleEnhancement(toolId)
        });
      }
      return;
    }

    if (guardNonLaunchableToolAction(toolId === "magpie" ? "超分" : "转区")) {
      return;
    }

    const api = getLauncherApi();
    try {
      const tools = await api.integration.getEnhancementTools();
      const toolStatus = tools.find((item) => item.id === toolId);
      if (toolStatus?.status !== "available") {
        setPendingToolSetup({ toolId, step: "ask-existing" });
        return;
      }
      setPendingToolSetup(null);
      await applyReadyToolAction(toolId, toolStatus.executablePath, "enabled");
    } catch (error) {
      pushErrorNotice({
        title: toolId === "magpie" ? "检查超分工具失败" : "检查转区工具失败",
        guidance: "请重试或前往设置「增强工具」检查配置。",
        details: normalizeApiError(error).message,
        actionLabel: "重试",
        onRecover: () => handleToggleEnhancement(toolId),
        secondaryLabel: "前往设置",
        onSecondary: () => setIsThemeOpen(true, "tools")
      });
    }
  }

  async function handleLaunchLuna() {
    if (!game) return;
    if (guardNonLaunchableToolAction("实时翻译")) {
      return;
    }
    const api = getLauncherApi();
    setLunaBusy(true);
    try {
      const [tools, trSettings] = await Promise.all([
        api.integration.getEnhancementTools(),
        api.integration.getTranslatorToolSettings().catch((error) => {
          console.warn("[detail] getTranslatorToolSettings failed", normalizeApiError(error).message);
          return {} as TranslatorToolSettings;
        })
      ]);
      const lunaStatus = tools.find((item) => item.id === "lunaTranslator");
      const isLunaReady = lunaStatus
        ? lunaStatus.status === "available"
        : Boolean(trSettings.lunaPath?.trim());

      if (!isLunaReady) {
        setPendingToolSetup({ toolId: "lunaTranslator", step: "ask-existing" });
        return;
      }

      setPendingToolSetup(null);
      await applyReadyToolAction("lunaTranslator", lunaStatus?.executablePath, "enabled");
    } catch (error) {
      pushErrorNotice({
        code: "luna-launch-failed",
        title: "启动 LunaTranslator 失败",
        guidance: "可重试启动、重新选择已有 LunaTranslator.exe，或前往设置检查；如遇杀软拦截请将工具目录加入白名单。",
        details: normalizeApiError(error).message,
        actionLabel: "重试",
        onRecover: () => handleLaunchLuna(),
        secondaryLabel: "前往设置",
        onSecondary: () => {
          setIsThemeOpen(true, "tools");
        },
        actions: [
          {
            label: "重试",
            variant: "primary",
            run: () => handleLaunchLuna()
          },
          {
            label: "选择已有 LunaTranslator.exe",
            variant: "secondary",
            run: () => handleBindExistingTool("lunaTranslator")
          },
          {
            label: "前往设置",
            variant: "secondary",
            run: () => {
              setIsThemeOpen(true, "tools");
            }
          }
        ]
      });
    } finally {
      setLunaBusy(false);
    }
  }

  async function handleExportLunaDict() {
    if (!game) return;
    setLunaBusy(true);
    try {
      const res = await getLauncherApi().integration.exportLunaDictionary(game.id);
      showToast(`已导出角色词典（${res.entryCount} 条）：${res.filePath}`);
    } catch (error) {
      pushErrorNotice({
        title: "导出 LunaTranslator 角色词典失败",
        guidance: "请确认应用数据目录可写。",
        details: normalizeApiError(error).message,
        actionLabel: "重试导出",
        onRecover: () => handleExportLunaDict()
      });
    } finally {
      setLunaBusy(false);
    }
  }

  async function handleConfirmMagpiePreset(presetId: MagpiePresetId) {
    if (!game || !magpiePresetModal || magpiePresetSaving) return;
    const { mode, verb } = magpiePresetModal;
    setMagpiePresetSaving(true);
    try {
      await patchGame(game.id, {
        mode: "system",
        magpieEnabled: true,
        magpiePresetId: presetId
      });
      rememberLastMagpiePreset(presetId);
      setMagpiePresetModal(null);
      const presetLabel = resolveMagpiePresetLabel(presetId, magpiePresets);
      if (mode === "change") {
        showToast(`已切换超分方案：${presetLabel}`);
      } else if (verb === "installed") {
        showToast(`已下载安装并启用超分（${presetLabel}）`);
      } else if (verb === "bound") {
        showToast(`已绑定已有 Magpie 并启用超分（${presetLabel}）`);
      } else {
        showToast(`已启用超分（${presetLabel}）`);
      }
    } catch (error) {
      pushErrorNotice({
        title: mode === "change" ? "切换超分方案失败" : "启用超分失败",
        guidance: "请稍后重试。",
        details: normalizeApiError(error).message,
        actionLabel: "重试",
        onRecover: () => handleConfirmMagpiePreset(presetId)
      });
    } finally {
      setMagpiePresetSaving(false);
    }
  }

  async function handleDeleteConfirm() {
    if (!game) return;
    if (!deletePending) {
      setDeletePending(true);
      return;
    }
    try {
      const result = await softDeleteGames([game.id], "user-delete");
      setDeletePending(false);
      if (result.removed.length === 0 || result.skipped.length > 0 || result.missing.length > 0) {
        const reasons = [
          ...result.skipped.map((item) => `已跳过（${item.id === game.id ? shownTitle : item.id}）：${item.reason}`),
          ...result.missing.map((item) => `未找到（${item.id === game.id ? shownTitle : item.id}）：${item.reason}`)
        ];
        pushErrorNotice({
          severity: "modal",
          title: result.removed.length === 0 ? `未能将「${shownTitle}」移入最近移除` : "移入最近移除部分未完成",
          guidance:
            result.removed.length === 0
              ? "游戏记录未被移除。如游戏正在运行，请先退出游戏后再试。"
              : `已移除 ${result.removed.length} 部，另有 ${result.skipped.length + result.missing.length} 项未能移除。`,
          details: reasons.join("\n") || "后端未移除目标作品。"
        });
        return;
      }
      setIsInfoOpen(false);
      showToast(`已将「${shownTitle}」移入最近移除（保留 30 天）`);
    } catch (error) {
      pushErrorNotice({
        title: "移除游戏失败",
        guidance: "游戏记录未被删除，请稍后重试。",
        details: normalizeApiError(error).message,
        actionLabel: "重试移除",
        onRecover: () => handleDeleteConfirm()
      });
    }
  }

  const effectiveNsfwMode = resolveEffectiveNsfwMode(privacy, bossPrivacyActive);
  const isManualBlurred = game?.nsfw === true;
  const isAutoBlurred =
    Boolean(game) &&
    game?.nsfw === undefined &&
    (effectiveNsfwMode === "blur-r18" || effectiveNsfwMode === "hide-r18") &&
    isGameNsfw(game);
  const isItemBlurred = isManualBlurred || isAutoBlurred;

  async function handleToggleManualBlur() {
    if (!game || blurBusy) return;
    setBlurBusy(true);
    try {
      if (isItemBlurred) {
        const wouldAutoBlur =
          (effectiveNsfwMode === "blur-r18" || effectiveNsfwMode === "hide-r18") &&
          isGameNsfw({ tags: game.tags, metadataSource: game.metadataSource });
        const patch: GamePatch = wouldAutoBlur
          ? { mode: "manual", nsfw: false }
          : { mode: "manual", clearNsfw: true };
        await patchGame(game.id, patch);
        showToast("已取消该作品的封面模糊");
      } else {
        await patchGame(game.id, { mode: "manual", nsfw: true });
        showToast("已手动模糊该作品的封面与主视觉");
      }
    } catch (error) {
      pushErrorNotice({
        title: "切换封面模糊失败",
        guidance: "请稍后重试。",
        details: normalizeApiError(error).message,
        actionLabel: "重试",
        onRecover: () => handleToggleManualBlur()
      });
    } finally {
      setBlurBusy(false);
    }
  }

  const activeMagpiePresetId: MagpiePresetId | undefined = isMagpiePresetId(game?.magpiePresetId)
    ? game.magpiePresetId
    : undefined;
  const activeMagpieLabel = resolveMagpiePresetLabel(activeMagpiePresetId, magpiePresets);
  const lastUsedMagpiePresetId = readLastMagpiePreset();
  const modalInitialMagpiePresetId: MagpiePresetId =
    magpiePresetModal?.mode === "change"
      ? activeMagpiePresetId || "balanced"
      : activeMagpiePresetId || lastUsedMagpiePresetId || "balanced";

  const activeToolId = installingTool || (isEnhancementBusy ? enhancementProgress?.toolId ?? null : null);
  const toolBusy = installingTool !== null || isEnhancementBusy;
  const progressText =
    isEnhancementBusy && activeToolId && enhancementProgress?.toolId === activeToolId
      ? formatEnhancementProgress(enhancementProgress)
      : installingTool
        ? "正在一键准备并部署工具，请稍候…"
        : "";

  return (
    <aside className={`side-sheet ${isOpen ? "open" : ""}`} inert={!isOpen} aria-hidden={!isOpen}>
      {game ? (
        <>
          <button type="button" className="sheet-close" onClick={() => setIsInfoOpen(false)} aria-label="关闭详情"><X size={18} /></button>
          <p className="sheet-kicker">{game.developer || "Visual Novel"}</p>
          <h1>{shownTitle}</h1>
          <p className="sheet-original">{game.originalTitle || game.releaseDate || "本地游戏"}</p>
          <hr className="sheet-divider" />

          <div className="feature-tags">
            <span className={`status-pill ${statusMeta[(game.status as GameStatus) || "未开始"]?.tone || "idle"}`}>{game.status || "未开始"}</span>
            {game.archived && <span className="status-pill archived">已封存 · 档案与存档已托管</span>}
            {isVirtualWishlistGame(game) && <span className="status-pill wish">想玩 · 未安装本地文件</span>}
            {!game.archived && !isVirtualWishlistGame(game) && installStatus?.status === "missing-executable" && (
              <span className="status-pill warn">缺失启动文件</span>
            )}
            {isRunning && <span className="playing-pill">{(activeSession?.monitoringState || game.currentSessionMonitoringState) === "frozen" ? "计时暂停" : "正在游玩"}</span>}
            {game.releaseDate && <span className="status-pill">{game.releaseDate}</span>}
            {game.metadataSource && <span className="status-pill">资料来源：{metadataSourceLabel(game.metadataSource)}</span>}
            {game.localeEmulator?.enabled && <span className="status-pill">转区启动</span>}
          </div>

          {!game.archived &&
            (installStatus?.status === "missing-executable" || !hasLaunchTarget(game)) && (
              <button
                type="button"
                className="sheet-bind-launch-btn"
                disabled={bindingLaunchFile}
                onClick={() => void handleBindLaunchFile()}
              >
                <FolderOpen size={15} />
                <span>
                  {bindingLaunchFile
                    ? "正在选择启动文件…"
                    : installStatus?.status === "missing-executable"
                      ? "重新选择启动文件"
                      : "选择启动文件（.exe / 快捷方式）"}
                </span>
              </button>
            )}

          <div className="sheet-toolbar">
            <button type="button" className="toolbar-btn" onClick={() => openMetadataPicker(game.id, false)} aria-label="重搜资料">
              <RefreshCw size={15} />
              <span>重搜资料</span>
            </button>
            <button type="button" className="toolbar-btn" onClick={() => openCoverPicker(game.id)} aria-label="更换封面/主视觉">
              <ImagePlus size={15} />
              <span>更换封面/主视觉</span>
            </button>
            <button type="button" className="toolbar-btn" onClick={() => openEditor(game.id)} aria-label="编辑">
              <Edit3 size={15} />
              <span>编辑</span>
            </button>
            <button type="button" className="toolbar-btn danger" onClick={() => void handleDeleteConfirm()} aria-label="移除">
              <Trash2 size={15} />
              <span>移除</span>
            </button>
          </div>

          <div className="sheet-enhancement">
            <div className="sheet-enhancement-head"><span>游戏设置</span><small>按作品独立设置</small></div>
            <div className="sheet-enhancement-actions">
              <button type="button" className={`enhancement-quick ${game.localeEmulator?.enabled ? "enabled" : ""}`} disabled={toolBusy} aria-pressed={game.localeEmulator?.enabled === true} onClick={() => void handleToggleEnhancement("localeEmulator")}>
                <Languages size={16} />
                <span>
                  {activeToolId === "localeEmulator"
                    ? "安装转区工具中…"
                    : game.localeEmulator?.enabled
                      ? "已启用转区"
                      : "一键转区"}
                </span>
              </button>
              {game.magpieEnabled && activeToolId !== "magpie" ? (
                <div className="enhancement-split enabled">
                  <button
                    type="button"
                    className="enhancement-quick enhancement-split-main enabled"
                    disabled={toolBusy}
                    aria-pressed={true}
                    title={`当前超分方案：${activeMagpieLabel}（点击关闭超分）`}
                    onClick={() => void handleToggleEnhancement("magpie")}
                  >
                    <Sparkles size={15} aria-hidden="true" />
                    <span>超分 · {activeMagpieLabel}</span>
                  </button>
                  <button
                    type="button"
                    className="enhancement-quick enhancement-split-caret enabled"
                    disabled={toolBusy}
                    aria-label="切换超分方案"
                    title="切换超分方案"
                    onClick={() => setMagpiePresetModal({ mode: "change", verb: "enabled" })}
                  >
                    <ChevronDown size={14} aria-hidden="true" />
                  </button>
                </div>
              ) : (
                <button
                  type="button"
                  className={`enhancement-quick ${game.magpieEnabled ? "enabled" : ""}`}
                  disabled={toolBusy}
                  aria-pressed={game.magpieEnabled === true}
                  onClick={() => void handleToggleEnhancement("magpie")}
                >
                  <Sparkles size={16} aria-hidden="true" />
                  <span>{activeToolId === "magpie" ? "安装超分工具中…" : "一键超分"}</span>
                </button>
              )}
              <button type="button" className="enhancement-quick" disabled={lunaBusy || toolBusy} onClick={() => void handleLaunchLuna()}>
                <Subtitles size={16} />
                <span>
                  {activeToolId === "lunaTranslator"
                    ? "安装 Luna 中…"
                    : lunaBusy
                      ? "启动 Luna 中…"
                      : "启动 LunaTranslator"}
                </span>
              </button>
              <button type="button" className="enhancement-quick" disabled={lunaBusy} onClick={() => void handleExportLunaDict()}>
                <BookOpen size={16} /><span>导出角色词典</span>
              </button>
              <button
                type="button"
                className={`enhancement-quick ${isItemBlurred ? "enabled" : ""}`}
                disabled={blurBusy}
                aria-pressed={isItemBlurred}
                onClick={() => void handleToggleManualBlur()}
              >
                {isItemBlurred ? <Eye size={16} /> : <EyeOff size={16} />}
                <span>
                  {blurBusy
                    ? "保存中…"
                    : isManualBlurred
                      ? "已模糊封面（点此恢复）"
                      : isAutoBlurred
                        ? "已自动模糊（点此恢复）"
                        : "手动模糊封面"}
                </span>
              </button>
            </div>
            {pendingToolSetup && (() => {
              const meta = ENHANCEMENT_TOOL_META[pendingToolSetup.toolId];
              return (
                <div className="sheet-tool-setup" role="region" aria-label={`配置 ${meta.name}`}>
                  {pendingToolSetup.step === "ask-existing" ? (
                    <>
                      <span>
                        尚未配置 <strong>{meta.name}</strong>。若电脑已有程序，请先选择已有 {meta.executable} 路径。
                      </span>
                      <div className="sheet-tool-setup-actions">
                        <button
                          type="button"
                          className="primary"
                          disabled={toolBusy || lunaBusy}
                          onClick={() => void handleBindExistingTool(pendingToolSetup.toolId)}
                        >
                          选择已有 {meta.executable}
                        </button>
                        <button
                          type="button"
                          disabled={toolBusy || lunaBusy}
                          onClick={() =>
                            setPendingToolSetup({
                              toolId: pendingToolSetup.toolId,
                              step: "confirm-download"
                            })
                          }
                        >
                          没有，去下载
                        </button>
                        <button
                          type="button"
                          disabled={toolBusy || lunaBusy}
                          onClick={() => setPendingToolSetup(null)}
                        >
                          取消
                        </button>
                      </div>
                    </>
                  ) : (
                    <>
                      <span>
                        是否在线下载并部署 <strong>{meta.name}</strong>（{meta.sizeHint}）？{meta.downloadNote}
                      </span>
                      <div className="sheet-tool-setup-actions">
                        <button
                          type="button"
                          className="primary"
                          disabled={toolBusy || lunaBusy}
                          onClick={() => void handleConfirmedInstallTool(pendingToolSetup.toolId, false)}
                        >
                          确认在线下载安装
                        </button>
                        <button
                          type="button"
                          disabled={toolBusy || lunaBusy}
                          onClick={() => void handleConfirmedInstallTool(pendingToolSetup.toolId, true)}
                        >
                          导入本地包
                        </button>
                        <button
                          type="button"
                          disabled={toolBusy || lunaBusy}
                          onClick={() =>
                            setPendingToolSetup({
                              toolId: pendingToolSetup.toolId,
                              step: "ask-existing"
                            })
                          }
                        >
                          返回选已有
                        </button>
                        <button
                          type="button"
                          disabled={toolBusy || lunaBusy}
                          onClick={() => setPendingToolSetup(null)}
                        >
                          取消
                        </button>
                      </div>
                    </>
                  )}
                </div>
              );
            })()}
            {progressText && (
              <small className="sheet-enhancement-hint" role="status">
                {progressText}
                {activeToolId === "lunaTranslator" ? "（若被杀软/Defender 拦截，请将工具目录加入白名单）" : ""}
              </small>
            )}
          </div>

          {deletePending && (
            <div className="sheet-delete-confirm">
              <span>从游戏库移除「{shownTitle}」？不会删除磁盘文件或存档，可在 30 天内恢复。</span>
              <div className="confirm-actions">
                <button type="button" onClick={() => setDeletePending(false)}>取消</button>
                <button type="button" className="confirm-yes" onClick={() => void handleDeleteConfirm()}>确认</button>
              </div>
            </div>
          )}

          <article className="sheet-section playtime-card">
            <PlayTimeAdjustmentForm
              game={game}
              totalSeconds={totalSeconds}
              isRunning={isRunning}
              sessionId={activeSession?.sessionId || game.currentSessionId || undefined}
              monitoringState={activeSession?.monitoringState || game.currentSessionMonitoringState}
              frozenReason={activeSession?.reason}
            />
            <dl className={`playtime-details ${(game.steamPlaySeconds ?? 0) > 0 ? "has-steam" : ""}`}>
              <div className="playtime-stat">
                <dt>最近 2 周</dt>
                <dd>{formatPlayTime(recentTwoWeeks)}</dd>
              </div>
              <div className="playtime-stat">
                <dt>启动次数</dt>
                <dd>{game.playCount ?? 0} 次</dd>
              </div>
              <div className="playtime-stat">
                <dt>上次游玩</dt>
                <dd>{formatDate(game.lastPlayedAt)}</dd>
              </div>
              {(game.steamPlaySeconds ?? 0) > 0 && (
                <div className="playtime-stat">
                  <dt>Steam 累计</dt>
                  <dd>{formatPlayTime(game.steamPlaySeconds)}</dd>
                </div>
              )}
            </dl>
            <PersonalReviewBlock game={game} />
            <footer className="bgm-rating-row">
              <div className="bgm-rating-meta">
                <span>Bangumi</span>
                <strong>{formatBgmRating(game, { busy: ratingBusy })}</strong>
              </div>
              <div className="bgm-rating-actions">
                {(game.bgmRatingStatus !== "success" || !game.bgmScore) && (
                  <button type="button" className="text-button" disabled={ratingBusy} onClick={() => void handleRetryBgm()}>
                    <RefreshCw size={12} aria-hidden="true" />
                    <span>{ratingBusy ? "查询中…" : game.bgmRatingCheckedAt || game.bgmRatingStatus ? "重新查询" : "立即查询"}</span>
                  </button>
                )}
                <button type="button" className="text-button" onClick={() => void handleOpenBgm()}>在 Bangumi 查看</button>
              </div>
            </footer>
          </article>

          <DetailSheetMetadataSection
            key={game.id}
            game={game}
            onChangeLaunchFile={!game.archived ? () => void handleBindLaunchFile() : undefined}
            changingLaunchFile={bindingLaunchFile}
          />

          <MagpiePresetModal
            open={Boolean(magpiePresetModal)}
            mode={magpiePresetModal?.mode ?? "enable"}
            gameTitle={shownTitle}
            presets={magpiePresets.length > 0 ? magpiePresets : FALLBACK_MAGPIE_PRESETS}
            initialPresetId={modalInitialMagpiePresetId}
            currentPresetId={activeMagpiePresetId}
            lastUsedPresetId={lastUsedMagpiePresetId}
            saving={magpiePresetSaving}
            onConfirm={handleConfirmMagpiePreset}
            onClose={() => setMagpiePresetModal(null)}
          />
        </>
      ) : (
        <div className="sheet-empty"><Gamepad2 size={36} /><p>选择一款游戏查看详情</p></div>
      )}
    </aside>
  );
}
