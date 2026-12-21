import React, { Suspense, useCallback, useEffect, useRef, useState } from "react";
import { createRoot } from "react-dom/client";
import {
  Edit3,
  FolderTree,
  Gamepad2,
  ImagePlus,
  Library,
  Maximize2,
  Menu,
  Minimize2,
  Palette,
  Play,
  Search,
  Trash2,
  X
} from "lucide-react";
import type { CoverCandidate, Game, GameStatus, MetadataCandidate, EnhancementToolId, LaunchCandidate, LaunchIconMetadata, MagpiePresetId, MagpiePresetOption, IsoMountResult, CacheStats } from "./types";
import { themePresets, defaultTheme } from "./theme";
import { metadataSourceLabel, statuses } from "./utils";
import { bindEnhancementPath, gameHasLaunchPath, groupLaunchCandidates, increasedLaunchScanOptions, useLibrary } from "./useLibrary";
import { SideSheet } from "./components/SideSheet";
import { RecoveryNotice } from "./components/RecoveryNotice";
import { UiErrorBoundary } from "./components/UiErrorBoundary";
import { isExternalFileDrag } from './library/drag-payload';
import { BookshelfCollectionOverlay } from "./components/BookshelfCollectionOverlay";
import { layouts, loadThemeAssets } from "./layouts/layoutRegistry";
import { CAPABILITY_LABELS } from "./library/provider-settings";
import { LayoutFallback } from "./components/LayoutFallback";
import { useGamepadNavigation } from "./hooks/useGamepadNavigation";
import "./styles.css";
import { CoverPicker } from "./components/CoverPicker";

const sourceColors: Record<string, string> = {
  "Steam": "#1a9fff",
  "官网": "#4caf50",
  "DLsite": "#00bcd4",
  "VNDB截图": "#5c9ce0",
  "VNDB封面": "#5c9ce0",
  "2DFan": "#3f51b5",
  "量子ACG": "#e91e63",
  "本地文件夹": "#ff9800",
  "当前横版图": "#9c27b0",
  "Bangumi": "#f44336"
};

function enhancementPhaseLabel(phase: string) {
  return ({
    checking: "检查已有安装",
    downloading: "正在下载",
    "using-local-archive": "正在读取本地官方包",
    verifying: "正在校验",
    deploying: "正在部署",
    cancelled: "已取消",
    failed: "失败",
    available: "已就绪"
  } as Record<string, string>)[phase] || "正在处理";
}

function formatBytes(value: number) {
  if (!Number.isFinite(value) || value <= 0) return "0 B";
  const units = ["B", "KB", "MB", "GB", "TB"];
  const index = Math.min(units.length - 1, Math.floor(Math.log(value) / Math.log(1024)));
  return `${(value / 1024 ** index).toFixed(index ? 1 : 0)} ${units[index]}`;
}

function bulkCandidateFolderKey(installPath: string) {
  return installPath.replaceAll("/", "\\").replace(/[\\]+$/, "").toLocaleLowerCase();
}

function bulkPathKey(filePath: string) {
  return filePath.replaceAll("/", "\\").replace(/[\\]+$/, "").toLocaleLowerCase();
}

function defaultBulkSelection(candidates: LaunchCandidate[], mergedGroups: string[][] = []) {
  return groupLaunchCandidates(candidates, mergedGroups).flatMap(group => [group.candidates.find(candidate => candidate.recommended && !candidate.needsReview)])
    .filter((candidate): candidate is LaunchCandidate => Boolean(candidate))
    .map(candidate => candidate.executablePath);
}

function formatModifiedAt(value: number | null | undefined) {
  return value && Number.isFinite(value) ? new Date(value).toLocaleString() : "修改时间未知";
}

function BulkLaunchCandidateRow({
  candidate,
  selected,
  mergeSelected,
  radioName,
  onSelect,
  onMergeSelect
}: {
  candidate: LaunchCandidate;
  selected: boolean;
  mergeSelected: boolean;
  radioName?: string;
  onSelect: (checked: boolean) => void;
  onMergeSelect: (checked: boolean) => void;
}) {
  const rowRef = useRef<HTMLDivElement>(null);
  const [metadata, setMetadata] = useState<LaunchIconMetadata | null>(null);
  const [metadataState, setMetadataState] = useState<"loading" | "ready" | "failed">("loading");
  useEffect(() => {
    let active = true;
    let observer: IntersectionObserver | undefined;
    const loadMetadata = () => {
      void window.galLauncher.getLaunchIconMetadata(candidate.executablePath)
        .then(result => { if (active) { setMetadata(result); setMetadataState("ready"); } })
        .catch(() => { if (active) { setMetadata(null); setMetadataState("failed"); } });
    };
    const root = document.querySelector(".bulk-import-list");
    if (!rowRef.current || typeof IntersectionObserver === "undefined") loadMetadata();
    else {
      observer = new IntersectionObserver(entries => {
        if (!entries.some(entry => entry.isIntersecting)) return;
        observer?.disconnect();
        loadMetadata();
      }, { root, rootMargin: "160px" });
      observer.observe(rowRef.current);
    }
    return () => { active = false; observer?.disconnect(); };
  }, [candidate.executablePath]);

  const fileType = metadata?.fileType && metadata.fileType !== "UNKNOWN"
    ? metadata.fileType
    : candidate.executablePath.split(".").pop()?.toUpperCase() || "文件";
  const detailParts = [
    metadataState === "loading" ? "正在读取程序信息" : metadataState === "failed" ? "程序信息暂不可用，仍可导入" : metadata?.fileSize === null ? "大小未知" : metadata ? formatBytes(metadata.fileSize) : "",
    metadata ? formatModifiedAt(metadata.modifiedAt) : "",
    metadata?.targetPath ? `快捷方式目标：${metadata.targetPath}` : "",
    metadata?.shortcutError ? `快捷方式解析失败：${metadata.shortcutError}` : ""
  ].filter(Boolean);

  return <div ref={rowRef} className="bulk-import-row">
    <label className={`bulk-import-item ${candidate.needsReview ? "review" : ""}`}>
      <input type={radioName ? "radio" : "checkbox"} name={radioName} checked={selected} onChange={event => onSelect(event.target.checked)} />
      {metadata?.iconDataUrl
        ? <img className="launch-file-icon" src={metadata.iconDataUrl} alt="" />
        : <span className="launch-file-icon fallback">{fileType === "LNK" ? "↗" : fileType === "BAT" || fileType === "CMD" ? ">_" : "◆"}</span>}
      <span><strong>{metadata?.fileName || candidate.executablePath.split(/[\\/]/).pop()}</strong>
        <small>{candidate.relativePath} · {fileType} · {candidate.selectionReason || (candidate.recommended ? "推荐为默认启动项" : "需要确认")}</small>
        <small>{detailParts.join(" · ")}</small>
      </span>
    </label>
    <label className="bulk-merge-select"><input type="checkbox" checked={mergeSelected} onChange={event => onMergeSelect(event.target.checked)} /><span>合并</span></label>
  </div>;
}

function App() {
  const lib = useLibrary();
  const [isImportMenuOpen, setIsImportMenuOpen] = useState(false);
  const [taskPanelExpanded, setTaskPanelExpanded] = useState(true);
  const [taskPanelDismissed, setTaskPanelDismissed] = useState(false);
  const layoutLibrary = { ...lib, addGame: async () => { setIsImportMenuOpen(true); return null; } };
  const {
    statusFilter,
    viewMode,
    setViewMode,
    isEditing,
    isInfoOpen, setIsInfoOpen,
    isThemeOpen, setIsThemeOpen,
    theme, setTheme,
    draft, setDraft,
    notice, setNotice,
    missingLaunchGame,
    missingLaunchReason,
    imageCache,
    coverCandidates,
    isCoverPickerOpen, setIsCoverPickerOpen,
    isFindingCovers,
    coverSearchElapsedSeconds,
    coverSearchError,
    metadataCandidates,
    candidateGameId,
    isCandidatePickerOpen, setIsCandidatePickerOpen,
    isSearchingMetadata,
    metadataSearchElapsedSeconds,
    metadataSearchError,
    isApplyingMetadata,
    metadataKeyword, setMetadataKeyword,
    clockTick,
    ctxMenu,
    selected,
    selectedId, setSelectedId,
    filteredGames,
    usesCoverFallback,
    games,
    openMetadataCandidates,
    applyMetadataCandidate,
    closeMetadataCandidates,
    launch,
    retryBangumiRating,
    openBangumi,
    retryTranslation,
    integrationSettings, setIntegrationSettings,
    enhancementTools, enhancementToolProgress, isInstallingEnhancementTool,
    installEnhancementTool, installEnhancementToolFromArchive, selectExistingEnhancementTool,
    toggleGameEnhancement,
    bulkEnrichment, cancelBulkEnrichment, metadataReviewCount, isBulkMetadataReviewOpen, openBulkMetadataReview, skipBulkMetadataReview,
    bookshelves,
    createBookshelf,
    bulkCandidates, setBulkCandidates, importBulkCandidates,
    rescanMetadata,
    findCovers,
    chooseCover,
    deleteGame,
    removeGames,
    restoreRemovedGames,
    recentlyRemoved,
    startEdit,
    closeEdit,
    closeContextMenu,
    saveDraft,
    chooseImage,
    chooseLocaleEmulatorPath,
    relinkMissingGame,
    dismissMissingLaunch,
    persistGame,
    collectionScope,
    collectionBookshelfId
  } = lib;
  const [isFullscreen, setIsFullscreen] = useState(false);
  // Plan T12: read the stored preference so the switch reflects reality even
  // though the window itself is already fullscreen by this point.
  const [startFullscreen, setStartFullscreen] = useState(false);
  const [magpiePresets, setMagpiePresets] = useState<MagpiePresetOption[]>([]);
  const [enhancementSetup, setEnhancementSetup] = useState<{
    game: Game;
    toolId: EnhancementToolId;
    executablePath?: string;
    magpiePresetId: MagpiePresetId;
  } | null>(null);
  const [enhancementBusy, setEnhancementBusy] = useState(false);
  const [enhancementError, setEnhancementError] = useState("");
  const [isoSetup, setIsoSetup] = useState<{ mount: IsoMountResult; purpose: IsoMountResult["purpose"]; targetGameId?: string } | null>(null);
  const [isoEntryKey, setIsoEntryKey] = useState("");
  const isoQueueRef = useRef<string[]>([]);
  const isoOpeningRef = useRef(false);
  const [showRecentlyRemoved, setShowRecentlyRemoved] = useState(false);
  const [cacheStats, setCacheStats] = useState<CacheStats | null>(null);
  const [cacheLimitBytes, setCacheLimitBytes] = useState(1024 * 1024 * 1024);
  const [cacheBusy, setCacheBusy] = useState(false);
  useEffect(() => {
    void window.galLauncher.getMagpiePresets().then(setMagpiePresets).catch(error => {
      setMagpiePresets([]);
      lib.reportFailure("超分方案未能读取", "点击“重新读取超分方案”。普通启动不受影响。", error, async () => { setMagpiePresets(await window.galLauncher.getMagpiePresets()); }, "重新读取超分方案");
    });
    void refreshCacheStats();
  }, []);
  const refreshCacheStats = async () => {
    try { const stats = await window.galLauncher.getCacheStats(); setCacheStats(stats); setCacheLimitBytes(stats.limitBytes || 1024 * 1024 * 1024); }
    catch (error) { lib.reportFailure("缓存信息未能读取", "点击“重新读取缓存信息”再试一次。", error, refreshCacheStats, "重新读取缓存信息"); }
  };
  useEffect(() => window.galLauncher.onIsoReleasePending(({ error }) => {
    lib.reportFailure("ISO 暂时无法卸载", "镜像仍被其他程序使用，启动器已安排自动重试。请关闭使用该虚拟光驱的窗口或程序；不要强制卸载正在使用的镜像。", error);
  }), []);
  const migrateCache = async () => {
    setCacheBusy(true);
    try {
      const target = await window.galLauncher.pickCacheFolder();
      if (!target) return;
      const stats = await window.galLauncher.migrateCache(target);
      setCacheStats(stats);
      setNotice("缓存位置迁移完成并已校验");
    } catch (error) { lib.reportFailure("缓存位置未能更换", "原缓存位置继续使用。点击“选择其他文件夹”，选择电脑里可以保存文件的文件夹。", error, migrateCache, "选择其他文件夹"); }
    finally { setCacheBusy(false); }
  };
  const cleanCache = async () => {
    setCacheBusy(true);
    try {
      await window.galLauncher.setCacheInUsePaths([
        ...lib.games.flatMap(game => [game.coverPath, game.backgroundPath]),
        ...coverCandidates.map(candidate => candidate.path)
      ].filter(Boolean));
      const result = await window.galLauncher.cleanCache(cacheLimitBytes);
      setCacheStats(await window.galLauncher.getCacheStats());
      setNotice(`临时缓存清理完成：删除 ${result.deleted.length} 项，跳过 ${result.skipped.length} 项`);
      if (result.afterBytes > result.limitBytes) lib.reportFailure("已清理部分缓存，仍超过容量上限", "启动器正在使用的图片会保留，不会为了达到上限删除当前封面。点击“关闭候选并重试”可释放搜索候选；仍无法删除的文件可能被其他程序占用，请关闭占用程序后再试。", JSON.stringify(result.skipReasons || result.skipped, null, 2), async () => { lib.cancelCoverSearch(); await window.galLauncher.setCacheInUsePaths(lib.games.flatMap(game => [game.coverPath, game.backgroundPath]).filter(Boolean)); const retry = await window.galLauncher.cleanCache(cacheLimitBytes); setCacheStats(await window.galLauncher.getCacheStats()); if (retry.afterBytes > retry.limitBytes) throw new Error("仍有受保护或无法删除的缓存文件；当前游戏使用的图片将继续保留。"); }, "关闭候选并重试");
    } catch (error) { lib.reportFailure("缓存未能清理", "点击“重新清理”再试一次。游戏、封面和游玩记录不会被删除。", error, cleanCache, "重新清理"); }
    finally { setCacheBusy(false); }
  };
  const changeCacheLimit = async (limitBytes: number) => {
    const previous = cacheLimitBytes;
    setCacheLimitBytes(limitBytes);
    try {
      setCacheStats(await window.galLauncher.setCacheLimit(limitBytes));
    } catch (error) {
      setCacheLimitBytes(previous);
      lib.reportFailure("缓存容量设置未能保存", "已恢复原来的容量。点击“重新保存”再试一次。", error, () => changeCacheLimit(limitBytes), "重新保存");
    }
  };
  const requestEnhancement = async (game: Game, toolId: EnhancementToolId) => {
    const enabled = toolId === "magpie" ? game.magpieEnabled === true : game.localeEmulator?.enabled === true;
    if (enabled && toolId !== "magpie") return toggleGameEnhancement(game, toolId);
    const path = enhancementTools.find(tool => tool.id === toolId && tool.status === "available")?.executablePath
      || (toolId === "magpie" ? integrationSettings.magpiePath : game.localeEmulator?.executablePath || integrationSettings.localeEmulatorPath);
    let executablePath = "";
    if (path) {
      const validated = await window.galLauncher.validateEnhancementTool(toolId, path).catch(() => null);
      executablePath = validated?.executablePath || "";
      if (executablePath) {
        setIntegrationSettings(current => bindEnhancementPath(current, toolId, executablePath));
        if (toolId !== "magpie") return toggleGameEnhancement(game, toolId, executablePath);
      }
    }
    setEnhancementError("");
    setEnhancementSetup({
      game,
      toolId,
      executablePath: executablePath || undefined,
      magpiePresetId: game.magpiePresetId || "balanced",
    });
  };
  const completeEnhancementSetup = async (source: "configured" | "existing" | "install") => {
    if (!enhancementSetup || enhancementBusy) return;
    setEnhancementBusy(true);
    setEnhancementError("");
    try {
      const result = source === "configured"
        ? { executablePath: enhancementSetup.executablePath }
        : source === "existing"
          ? await selectExistingEnhancementTool(enhancementSetup.toolId)
          : await installEnhancementTool(enhancementSetup.toolId);
      if (result?.executablePath) {
        await toggleGameEnhancement(
          enhancementSetup.game,
          enhancementSetup.toolId,
          result.executablePath,
          enhancementSetup.toolId === "magpie" ? enhancementSetup.magpiePresetId : undefined,
        );
        setEnhancementSetup(null);
      } else if (source === "existing") {
        setEnhancementError(`未完成绑定，请选择正确的 ${enhancementSetup.toolId === "magpie" ? "Magpie.exe" : "LEProc.exe"} 后重试。`);
      } else {
        setEnhancementError("安装未完成，请检查网络后重试，或选择已有程序。");
      }
    } finally { setEnhancementBusy(false); }
  };
  const openNextIso = async () => {
    if (isoOpeningRef.current) return;
    isoOpeningRef.current = true;
    try {
      while (isoQueueRef.current.length) {
        const imagePath = isoQueueRef.current.shift()!;
        try {
          const mount = await window.galLauncher.mountIso(imagePath, "unknown");
          setIsoEntryKey("");
          setIsoSetup({ mount, purpose: "unknown" });
          return;
        } catch (error) {
          const retained = lib.addUnavailableIsoRecord(imagePath, "unknown");
          lib.reportFailure("镜像未能打开", `《${retained.title}》的收藏记录已保留。点击“重新打开镜像”再试一次。`, error, async () => { queueIsoPaths([imagePath]); }, "重新打开镜像");
        }
      }
    } finally { isoOpeningRef.current = false; }
  };
  const queueIsoPaths = (imagePaths: string[]) => {
    isoQueueRef.current.push(...imagePaths.filter(Boolean));
    if (!isoSetup && !isoOpeningRef.current) void openNextIso();
  };
  const closeIsoSetup = async (save: boolean) => {
    const current = isoSetup;
    if (!current) return;
    if (save) {
      if (current.targetGameId) {
        const game = games.find(item => item.id === current.targetGameId);
        if (game) {
          const entry = current.mount.entries.find(item => `${item.volumeIndex}:${item.relativePath}` === isoEntryKey && !item.isDirectory && /\.(exe|bat|cmd|lnk)$/i.test(item.name));
          const volume = entry ? current.mount.volumes.find(item => item.index === entry.volumeIndex) : undefined;
          const updated = { ...game, isoPath: current.mount.imagePath, isoInternalPath: entry?.relativePath || "", isoVolumeIndex: entry?.volumeIndex, isoVolumeLabel: volume?.label || undefined, isoVolumeFileSystem: volume?.fileSystem || undefined, isoPurpose: current.purpose, executablePath: "", installPath: current.mount.imagePath, workingDirectory: "" };
          if (draft?.id === game.id) {
            setDraft(updated);
            setNotice("ISO 路径和镜像内启动文件已更新，点击保存资料生效");
          } else {
            lib.persistGame(updated);
            setNotice(entry ? "ISO 镜像已重新关联" : "ISO 镜像已关联；之后可在编辑资料中指定启动文件");
          }
        }
      } else lib.addIsoRecord(current.mount, current.purpose, isoEntryKey);
    }
    setIsoSetup(null);
    try {
      const release = await window.galLauncher.releaseIso(current.mount.leaseId);
      if (release.blocked) lib.reportFailure("镜像已保留挂载", "游戏仍在运行或尚未确认是否关闭，启动器不会自动卸载镜像。先关闭游戏，再在“此电脑”中右键对应虚拟光驱，点击“弹出”。", release.error);
      else if (release.retryScheduled) lib.reportFailure("镜像暂时无法卸载", "启动器会自动重试。先关闭使用虚拟光驱的程序，不要强制弹出正在使用的镜像。", release.error);
    }
    catch (error) { lib.reportFailure("镜像暂时无法卸载", "先关闭使用虚拟光驱的游戏或窗口，然后点击“重试卸载”。不要强制弹出正在使用的光驱。", error, async () => { await window.galLauncher.releaseIso(current.mount.leaseId); }, "重试卸载"); }
    if (isoQueueRef.current.length) void openNextIso();
  };
  const importIso = async () => {
    try {
    const imagePath = await window.galLauncher.pickIsoFile();
    if (!imagePath) return;
    queueIsoPaths([imagePath]);
    } catch (error) { lib.reportFailure("镜像选择窗口未能打开", "点击“重新选择镜像”再试一次。", error, importIso, "重新选择镜像"); }
  };
  const associateIsoWithGame = async (game: Game, chooseNewImage = false) => {
    try {
    let imagePath = chooseNewImage ? "" : game.isoPath || "";
    if (!imagePath) imagePath = await window.galLauncher.pickIsoFile() || "";
    if (!imagePath) return;
      let mount: IsoMountResult;
      try { mount = await window.galLauncher.mountIso(imagePath, game.isoPurpose || "unknown"); }
      catch (error) {
        if (chooseNewImage || imagePath !== game.isoPath) throw error;
        const replacement = await window.galLauncher.pickIsoFile();
        if (!replacement) return;
        imagePath = replacement;
        mount = await window.galLauncher.mountIso(imagePath, game.isoPurpose || "unknown");
      }
      const previousKey = game.isoInternalPath
        ? `${game.isoVolumeIndex ?? mount.volumes[0]?.index ?? 0}:${game.isoInternalPath}`
        : "";
      setIsoEntryKey(mount.entries.some(item => `${item.volumeIndex}:${item.relativePath}` === previousKey && !item.isDirectory) ? previousKey : "");
      setIsoSetup({ mount, purpose: game.isoPurpose || "unknown", targetGameId: game.id });
      lib.dismissMissingLaunch();
    } catch (error) { lib.reportFailure("镜像未能重新关联", "原记录会保留。点击“重新选择镜像”，选择游戏的 ISO 文件。", error, () => associateIsoWithGame(game, true), "重新选择镜像"); }
  };
  const commitIso = () => { void closeIsoSetup(true); };
  const [isImmersiveMenuOpen, setIsImmersiveMenuOpen] = useState(false);
  const [showFullscreenControls, setShowFullscreenControls] = useState(false);
  const fullscreenHideTimer = useRef<number | null>(null);
  const fullscreenRevealTimer = useRef<number | null>(null);
  const [bulkSelectedPaths, setBulkSelectedPaths] = useState<string[]>([]);
  const [bulkMergeSelectedPaths, setBulkMergeSelectedPaths] = useState<string[]>([]);
  const [bulkMergedGroups, setBulkMergedGroups] = useState<string[][]>([]);
  const [bulkBookshelfIds, setBulkBookshelfIds] = useState<string[]>([]);
  const [bulkSplitPaths, setBulkSplitPaths] = useState<string[]>([]);
  const [isDragActive, setIsDragActive] = useState(false);
  const dragDepth = useRef(0);
  const previousBulkCandidateCount = useRef(0);
  const hasRunningImportTask = lib.isScanningBulk
    || Boolean(bulkEnrichment?.active && !bulkEnrichment.cancelled);
  const failedMetadataCount = bulkEnrichment?.failed ?? 0;
  useEffect(() => {
    if (!hasRunningImportTask) setTaskPanelDismissed(false);
  }, [hasRunningImportTask]);
  const scanLaunchPaths = new Set(lib.bulkScanItems.flatMap(item => [...item.candidatePaths, ...(item.selectedLaunchPaths || [])]));
  const scanInputCount = lib.bulkScanItems.filter(item => item.isInput).length;
  const scanGameFolders = new Set(lib.bulkScanItems.filter(item => item.candidatePaths.length > 0 && !/\.(exe|bat|cmd|lnk)$/i.test(item.path)).map(item => bulkPathKey(item.path))).size;
  const scanIsoCount = lib.bulkScanItems.reduce((sum, item) => sum + item.isoPaths.length, 0);
  const scanImportedGameCount = new Set(lib.games.filter(game => lib.bulkScanItems.some(item => {
    if (item.candidatePaths.some(filePath => gameHasLaunchPath(game, filePath))) return true;
    return !game.executablePath && bulkPathKey(game.installPath) === bulkPathKey(item.path);
  })).map(game => game.id)).size;
  useEffect(() => {
    const activeImagePaths = [
      ...lib.games.flatMap(game => [game.coverPath, game.backgroundPath]),
      ...coverCandidates.map(candidate => candidate.path)
    ].filter((filePath): filePath is string => Boolean(filePath));
    void window.galLauncher.setCacheInUsePaths(activeImagePaths).catch(error => {
      lib.reportFailure("缓存保护信息未能更新", "当前显示的图片暂时不能确认是否可清理。点击“更新缓存保护”后再清理缓存。", error,
        async () => { await window.galLauncher.setCacheInUsePaths(activeImagePaths); }, "更新缓存保护");
    });
    return () => { void window.galLauncher.setCacheInUsePaths([]).catch(() => {}); };
  }, [lib.games, coverCandidates]);
  const handleDragEnter = (event: React.DragEvent<HTMLDivElement>) => {
    if (!isExternalFileDrag(event.dataTransfer)) return;
    event.preventDefault();
    dragDepth.current += 1;
    setIsDragActive(true);
  };
  const handleDragLeave = (event: React.DragEvent<HTMLDivElement>) => {
    if (!isExternalFileDrag(event.dataTransfer)) return;
    event.preventDefault();
    dragDepth.current = Math.max(0, dragDepth.current - 1);
    if (!dragDepth.current) setIsDragActive(false);
  };
  const handleDrop = async (event: React.DragEvent<HTMLDivElement>) => {
    if (!isExternalFileDrag(event.dataTransfer) || !event.dataTransfer.files.length) return;
    event.preventDefault();
    dragDepth.current = 0;
    setIsDragActive(false);
    const target = event.target as HTMLElement;
    const paths = Array.from(event.dataTransfer.files).map(file => (file as File & { path?: string }).path || "").filter(Boolean);
    if (!paths.length) return;
    if (isEditing && draft && paths.length === 1 && /\.(png|jpe?g|webp|bmp)$/i.test(paths[0]) && target.closest(".asset-drop-zone")) {
      await lib.applyDraftImage(paths[0], "coverPath", draft.id);
      return;
    }
    const launchPaths = paths.filter(filePath => /\.(exe|bat|cmd|lnk)$/i.test(filePath));
    const isoPaths = paths.filter(filePath => /\.iso$/i.test(filePath));
    const folderPaths = paths.filter(filePath => !/\.(png|jpe?g|webp|bmp|iso|exe|bat|cmd|lnk)$/i.test(filePath));
    if (folderPaths.length) await lib.scanBulkImport(folderPaths);
    if (launchPaths.length) await lib.addSelectedLaunchPaths(launchPaths);
    const directItems = [
      ...launchPaths.map(filePath => ({ path: filePath, relativePath: filePath, isInput: true, status: "ready" as const, candidatePaths: [filePath], isoPaths: [], issues: [] })),
      ...isoPaths.map(filePath => ({ path: filePath, relativePath: filePath, isInput: true, status: "iso" as const, candidatePaths: [], isoPaths: [filePath], issues: [] }))
    ];
    if (directItems.length) {
      lib.setBulkScanItems(current => [...current.filter(item => !directItems.some(next => next.path.toLocaleLowerCase() === item.path.toLocaleLowerCase())), ...directItems]);
      setNotice(`拖放汇总：文件夹 ${folderPaths.length} 个，启动文件 ${launchPaths.length} 个，ISO 镜像 ${isoPaths.length} 个；ISO 请在扫描结果中逐项检查`);
    }
  };

  const bulkGroups = groupLaunchCandidates(bulkCandidates, bulkMergedGroups);
  useEffect(() => {
    const validPathKeys = new Set(bulkCandidates.map(candidate => bulkPathKey(candidate.executablePath)));
    setBulkSelectedPaths(current => {
      const next = current.filter(filePath => validPathKeys.has(bulkPathKey(filePath)));
      for (const group of groupLaunchCandidates(bulkCandidates, bulkMergedGroups)) {
        const groupPaths = new Set(group.candidates.map(candidate => bulkPathKey(candidate.executablePath)));
        if (next.some(filePath => groupPaths.has(bulkPathKey(filePath)))) continue;
        const recommended = group.candidates.find(candidate => candidate.recommended && !candidate.needsReview);
        if (recommended) next.push(recommended.executablePath);
      }
      return next;
    });
    const validGroupIds = new Set(bulkGroups.map(group => group.id));
    setBulkSplitPaths(current => current.every(id => validGroupIds.has(id)) ? current : current.filter(id => validGroupIds.has(id)));
    setBulkMergeSelectedPaths(current => current.every(filePath => validPathKeys.has(bulkPathKey(filePath)))
      ? current
      : current.filter(filePath => validPathKeys.has(bulkPathKey(filePath))));
    if (bulkCandidates.length && previousBulkCandidateCount.current === 0) {
      const currentShelfIsValid = collectionScope === "shelf" && bookshelves.some(shelf => shelf.id === collectionBookshelfId);
      setBulkBookshelfIds(currentShelfIsValid ? [collectionBookshelfId] : []);
    }
    if (!bulkCandidates.length) setBulkBookshelfIds([]);
    if (!bulkCandidates.length && bulkMergedGroups.length) setBulkMergedGroups([]);
    previousBulkCandidateCount.current = bulkCandidates.length;
  }, [bulkCandidates, bulkMergedGroups, bookshelves, collectionBookshelfId, collectionScope]);

  const selectedGameCount = bulkGroups.reduce((count, group) => {
    const selectedCount = group.candidates.filter(candidate => bulkSelectedPaths.some(filePath => bulkPathKey(filePath) === bulkPathKey(candidate.executablePath))).length;
    return count + (selectedCount ? bulkSplitPaths.includes(group.id) ? selectedCount : 1 : 0);
  }, 0);
  const selectBulkCandidate = (candidate: (typeof bulkCandidates)[number], checked: boolean) => {
    const group = bulkGroups.find(item => item.candidates.some(current => bulkPathKey(current.executablePath) === bulkPathKey(candidate.executablePath)));
    const groupId = group?.id || `folder:${bulkCandidateFolderKey(candidate.installPath)}`;
    const groupPaths = new Set((group?.candidates || [candidate]).map(item => bulkPathKey(item.executablePath)));
    setBulkSelectedPaths(current => {
      const withoutSameGroup = bulkSplitPaths.includes(groupId) ? current : current.filter(selectedPath => !groupPaths.has(bulkPathKey(selectedPath)));
      return checked ? [...withoutSameGroup, candidate.executablePath] : withoutSameGroup;
    });
  };
  const mergeSelectedLaunchItems = () => {
    const selected = bulkCandidates.filter(candidate => bulkMergeSelectedPaths.some(filePath => bulkPathKey(filePath) === bulkPathKey(candidate.executablePath)));
    if (selected.length < 2) { setNotice("至少勾选两个启动项，才能合并为一部游戏"); return; }
    const paths = selected.map(candidate => bulkPathKey(candidate.executablePath));
    const pathSet = new Set(paths);
    const affectedIds = new Set(bulkGroups.filter(group => group.candidates.some(candidate => pathSet.has(bulkPathKey(candidate.executablePath)))).map(group => group.id));
    setBulkMergedGroups(current => [...current.filter(group => !group.some(filePath => pathSet.has(bulkPathKey(filePath)))), paths]);
    const existingDefault = bulkSelectedPaths.find(filePath => pathSet.has(bulkPathKey(filePath)));
    const defaultCandidate = selected.find(candidate => bulkPathKey(candidate.executablePath) === bulkPathKey(existingDefault || ""))
      || selected.find(candidate => candidate.recommended && !candidate.needsReview)
      || selected[0];
    setBulkSelectedPaths(current => [...current.filter(filePath => !pathSet.has(bulkPathKey(filePath))), defaultCandidate.executablePath]);
    setBulkSplitPaths(current => current.filter(groupId => !affectedIds.has(groupId)));
    setBulkMergeSelectedPaths([]);
    setNotice(`已将 ${selected.length} 个启动项合为一组；可在组内选择默认启动项`);
  };
  const removeBulkCandidateGroup = (group: (typeof bulkGroups)[number], status?: "skipped") => {
    const paths = new Set(group.candidates.map(candidate => bulkPathKey(candidate.executablePath)));
    lib.setBulkCandidates(current => current.filter(candidate => !paths.has(bulkPathKey(candidate.executablePath))));
    setBulkSelectedPaths(current => current.filter(filePath => !paths.has(bulkPathKey(filePath))));
    setBulkMergeSelectedPaths(current => current.filter(filePath => !paths.has(bulkPathKey(filePath))));
    setBulkMergedGroups(current => current.filter(merged => !merged.some(filePath => paths.has(bulkPathKey(filePath)))));
    setBulkSplitPaths(current => current.filter(value => value !== group.id));
    if (status) {
      lib.setBulkScanItems(current => current.map(item => item.candidatePaths.some(filePath => paths.has(filePath.toLocaleLowerCase()))
        ? { ...item, status }
        : item));
    }
  };

  const revealFullscreenControls = useCallback(() => {
    if (fullscreenRevealTimer.current !== null) window.clearTimeout(fullscreenRevealTimer.current);
    setShowFullscreenControls(true);
    if (fullscreenHideTimer.current !== null) window.clearTimeout(fullscreenHideTimer.current);
    const hideWhenIdle = () => {
      const bar = document.querySelector(".immersive-topbar");
      if (bar?.matches(":hover, :focus-within")) {
        fullscreenHideTimer.current = window.setTimeout(hideWhenIdle, 1800);
      } else setShowFullscreenControls(false);
    };
    fullscreenHideTimer.current = window.setTimeout(hideWhenIdle, 1800);
  }, []);

  const scheduleFullscreenControls = useCallback(() => {
    if (fullscreenRevealTimer.current !== null) return;
    fullscreenRevealTimer.current = window.setTimeout(() => {
      fullscreenRevealTimer.current = null;
      revealFullscreenControls();
    }, 350);
  }, [revealFullscreenControls]);

  const toggleFullscreen = useCallback(async () => {
    try {
      const next = await window.galLauncher.toggleFullscreen();
      setIsFullscreen(next);
      setIsImmersiveMenuOpen(false);
      if (next) {
        revealFullscreenControls();
        setNotice("F11 退出沉浸式全屏 · Esc 打开菜单");
      }
    } catch {
      setNotice("无法切换全屏模式");
    }
  }, [revealFullscreenControls, setNotice]);

  const closeOverlay = useCallback(() => {
    if (enhancementSetup) { if (!enhancementBusy) setEnhancementSetup(null); return; }
    if (isoSetup) { void closeIsoSetup(false); return; }
    if (showRecentlyRemoved) { setShowRecentlyRemoved(false); return; }
    if (lib.isCategoriesOpen && !isInfoOpen && !ctxMenu) { lib.setIsCategoriesOpen(false); return; }
    if (missingLaunchGame) { dismissMissingLaunch(); return; }
    if (isImportMenuOpen) { setIsImportMenuOpen(false); return; }
    if (isImmersiveMenuOpen) { setIsImmersiveMenuOpen(false); return; }
    if (ctxMenu) { closeContextMenu(); return; }
    if (isThemeOpen) { setIsThemeOpen(false); return; }
    if (isCoverPickerOpen) { lib.cancelCoverSearch(); return; }
    if (isCandidatePickerOpen) { setIsCandidatePickerOpen(false); return; }
    if (isInfoOpen) { setIsInfoOpen(false); return; }
    if (isEditing) { closeEdit(); return; }
    if (viewMode === "collection") { setViewMode("library"); return; }
    if (isFullscreen) setIsImmersiveMenuOpen(true);
  }, [isImportMenuOpen, enhancementSetup, enhancementBusy, isoSetup, closeIsoSetup, showRecentlyRemoved, lib.isCategoriesOpen, missingLaunchGame, dismissMissingLaunch, isImmersiveMenuOpen, ctxMenu, closeContextMenu, isThemeOpen, isCoverPickerOpen, isCandidatePickerOpen, isInfoOpen, isEditing, viewMode, isFullscreen, setViewMode, setIsThemeOpen, setIsCoverPickerOpen, setIsCandidatePickerOpen, setIsInfoOpen, closeEdit]);

  const { isGamepadActive } = useGamepadNavigation({
    selectedId,
    selectGame: setSelectedId,
    launchSelected: () => { if (selected) void launch(selected); },
    openInfo: () => { if (selected) setIsInfoOpen(true); },
    closeOverlay,
    openMenu: () => setIsImmersiveMenuOpen(true)
  });

  useEffect(() => {
    document.documentElement.setAttribute("data-theme", theme.id);
    const linkId = "theme-font";
    let link = document.getElementById(linkId) as HTMLLinkElement | null;
    if (!link) {
      link = document.createElement("link");
      link.id = linkId;
      link.rel = "stylesheet";
      document.head.appendChild(link);
    }
    link.href = theme.fontHref;
  }, [theme]);

  const Layout = layouts[theme.id] ?? layouts.cinema;

  // Every theme except cinema ships a stylesheet. A plain dynamic import is
  // fire-and-forget, so switching to a theme whose CSS is still in flight --
  // or a theme whose chunk failed to load -- left the previous theme's styles
  // applied under the new data-theme attribute. Wait for the sheet before
  // rendering, and report a failure instead of silently keeping stale CSS.
  const [themeAssetsReady, setThemeAssetsReady] = useState(true);
  const [themeAssetError, setThemeAssetError] = useState<string | null>(null);

  useEffect(() => {
    let cancelled = false;
    setThemeAssetError(null);
    if (theme.id === "cinema") {
      setThemeAssetsReady(true);
      return;
    }
    setThemeAssetsReady(false);
    void loadThemeAssets(theme.id)
      .then(() => { if (!cancelled) setThemeAssetsReady(true); })
      .catch((error) => {
        if (cancelled) return;
        setThemeAssetError(error instanceof Error ? error.message : String(error));
        lib.reportFailure("主题外观未能完整加载", "点击“重新加载主题”。你的游戏和游玩记录不会受影响。", error,
          async () => { await loadThemeAssets(theme.id); setThemeAssetError(null); setThemeAssetsReady(true); }, "重新加载主题");
        // Render anyway rather than leaving the window blank; the layout still
        // works, only the theme's own stylesheet is missing.
        setThemeAssetsReady(true);
      });
    return () => { cancelled = true; };
  }, [theme.id]);

  useEffect(() => {
    window.galLauncher.reportFirstPaint?.();
  }, []);

  useEffect(() => {
    void window.galLauncher.isFullscreen().then(setIsFullscreen).catch(error => lib.reportFailure("窗口状态未能读取", "点击“重新读取窗口状态”再试一次。", error, async () => { setIsFullscreen(await window.galLauncher.isFullscreen()); }, "重新读取窗口状态"));
    // FS-03: an ordinary second launch must not reset the window, so the
    // preference is only read for the switch, never applied again here.
    void window.galLauncher.startupFullscreen?.().then((preference) => {
      if (preference) setStartFullscreen(Boolean(preference.fullscreen));
    }).catch(error => lib.reportFailure("启动全屏设置未能读取", "点击“重新读取全屏设置”。本次可以继续使用窗口模式。", error, async () => { const preference = await window.galLauncher.startupFullscreen(); setStartFullscreen(Boolean(preference.fullscreen)); }, "重新读取全屏设置"));
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "F11") { event.preventDefault(); void toggleFullscreen(); }
      else if (event.key === "Escape") { event.preventDefault(); closeOverlay(); }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [toggleFullscreen, closeOverlay]);

  useEffect(() => {
    const removeListener = window.galLauncher.onFullscreenChanged?.((next) => {
      setIsFullscreen(next);
      if (!next) {
        setIsImmersiveMenuOpen(false);
        setShowFullscreenControls(false);
        if (fullscreenRevealTimer.current !== null) window.clearTimeout(fullscreenRevealTimer.current);
      }
    });
    return () => removeListener?.();
  }, []);

  useEffect(() => {
    if (!isFullscreen) {
      setShowFullscreenControls(false);
      if (fullscreenHideTimer.current !== null) window.clearTimeout(fullscreenHideTimer.current);
      if (fullscreenRevealTimer.current !== null) window.clearTimeout(fullscreenRevealTimer.current);
      return;
    }
    const onMouseMove = (event: MouseEvent) => {
      const target = event.target as Element | null;
      if (target?.closest(".immersive-topbar")) revealFullscreenControls();
      else if (event.clientY <= 64) scheduleFullscreenControls();
      else if (fullscreenRevealTimer.current !== null) { window.clearTimeout(fullscreenRevealTimer.current); fullscreenRevealTimer.current = null; }
    };
    window.addEventListener("mousemove", onMouseMove);
    return () => window.removeEventListener("mousemove", onMouseMove);
  }, [isFullscreen, revealFullscreenControls, scheduleFullscreenControls]);

  return (
    <div className={`app-shell ${usesCoverFallback ? "cover-fallback-mode" : "keyvisual-mode"} ${isInfoOpen ? "info-open" : ""} ${isFullscreen ? "immersive-fullscreen" : ""}`} onDragEnter={handleDragEnter} onDragOver={event => { if (isExternalFileDrag(event.dataTransfer)) event.preventDefault(); }} onDragLeave={handleDragLeave} onDrop={handleDrop}>
      {isDragActive && <div className="global-drop-hint" aria-live="polite">松开以导入启动文件、文件夹或 ISO 镜像</div>}
      {themeAssetError && <div className="theme-asset-error" role="status">主题样式加载失败，当前显示的是默认外观</div>}
      <Suspense fallback={<LayoutFallback />}>
        {themeAssetsReady
          ? <Layout lib={layoutLibrary} />
          : <LayoutFallback />}
      </Suspense>
      {lib.isCategoriesOpen && <BookshelfCollectionOverlay lib={lib} />}
      {isImportMenuOpen && <div className="modal-backdrop" onClick={event => { if (event.target === event.currentTarget) setIsImportMenuOpen(false); }}>
        <section className="modal import-method-modal" role="dialog" aria-modal="true" aria-labelledby="import-method-title">
          <div className="modal-header"><h2 id="import-method-title">添加游戏</h2><button className="icon-button" aria-label="关闭添加游戏" onClick={() => setIsImportMenuOpen(false)}><X size={20} /></button></div>
          <div className="import-method-options">
            <button className="soft-button import-method-option" autoFocus onClick={() => { setIsImportMenuOpen(false); void lib.addGame(); }}><Play size={22} /><span><strong>导入单个启动文件</strong><small>支持 EXE、BAT、CMD 和 LNK</small></span></button>
            <button className="soft-button import-method-option" disabled={lib.isScanningBulk} onClick={() => { setIsImportMenuOpen(false); void lib.scanBulkImport(); }}><FolderTree size={22} /><span><strong>{lib.isScanningBulk ? "正在扫描文件夹…" : "批量导入文件夹"}</strong><small>选择总目录，自动识别其下的游戏文件夹</small></span></button>
            <button className="soft-button import-method-option" onClick={() => { setIsImportMenuOpen(false); void importIso(); }}><FolderTree size={22} /><span><strong>导入 ISO 镜像</strong><small>挂载后查看内容，再决定作为游戏、安装盘或数据盘</small></span></button>
            {hasRunningImportTask && taskPanelDismissed && <button type="button" className="soft-button" onClick={() => {
              setIsImportMenuOpen(false);
              setTaskPanelExpanded(true);
              setTaskPanelDismissed(false);
            }}>查看导入与资料进度</button>}
            {metadataReviewCount > 0 && <button type="button" className="soft-button" onClick={() => {
              setIsImportMenuOpen(false);
              openBulkMetadataReview();
            }}>确认待匹配资料 ({metadataReviewCount})</button>}
            {failedMetadataCount > 0 && <button type="button" className="soft-button" onClick={() => {
              setIsImportMenuOpen(false);
              lib.retryBulkEnrichmentFailures();
            }}>重试失败的资料补全 ({failedMetadataCount})</button>}
          </div>
        </section>
      </div>}

      {isoSetup && <div className="modal-backdrop" onClick={event => { if (event.target === event.currentTarget) closeOverlay(); }}>
        <section className="modal iso-modal" role="dialog" aria-modal="true" aria-labelledby="iso-import-title">
          <div className="modal-header"><div><h2 id="iso-import-title">检查 ISO 镜像</h2><p>{isoSetup.mount.imagePath}</p></div><button className="icon-button" onClick={closeOverlay} aria-label="关闭"><X size={18} /></button></div>
          <label className="iso-purpose-field">镜像用途
            <select value={isoSetup.purpose} onChange={event => setIsoSetup(current => current ? { ...current, purpose: event.target.value as IsoMountResult["purpose"] } : current)}>
              <option value="game">可直接运行的游戏</option><option value="installer">安装光盘</option><option value="data-disc">游戏数据光盘</option><option value="emulator">需要模拟器</option><option value="unknown">暂不确定</option>
            </select>
          </label>
          <div className="iso-volume-list">{isoSetup.mount.volumes.map(volume => <div key={volume.index}><strong>{volume.rootPath || "无盘符"}</strong><span>{volume.label || "未命名卷"} · {volume.fileSystem || "未知文件系统"}</span></div>)}</div>
          <label className="iso-purpose-field">镜像内启动文件
            <select value={isoEntryKey} onChange={event => setIsoEntryKey(event.target.value)}>
              <option value="">仅保存镜像，不指定启动文件</option>
              {isoSetup.mount.entries.filter(entry => !entry.isDirectory && /\.(exe|bat|cmd|lnk)$/i.test(entry.name)).map(entry => <option key={`${entry.volumeIndex}:${entry.relativePath}`} value={`${entry.volumeIndex}:${entry.relativePath}`}>{isoSetup.mount.volumes.find(volume => volume.index === entry.volumeIndex)?.label || `卷 ${entry.volumeIndex + 1}`} · {entry.relativePath}</option>)}
            </select>
            <small>这里只读取文件名和相对路径，不会运行镜像中的程序；记录不会保存当前盘符。</small>
          </label>
          <div className="iso-entry-list">{isoSetup.mount.entries.map(entry => <div key={`${entry.volumeIndex}:${entry.relativePath}`}><span>{entry.isDirectory ? "📁" : "📄"}</span>{entry.relativePath}</div>)}{isoSetup.mount.listingTruncated && <small>镜像文件较多，只列出前 500 项。如果找不到启动文件，可先在资源管理器中查看镜像。</small>}{isoSetup.mount.warnings.length > 0 && <details><summary>部分镜像内容未能读取，查看详细信息</summary>{isoSetup.mount.warnings.map(warning => <pre key={warning}>{warning}</pre>)}</details>}</div>
          {(isoSetup.mount.listingTruncated || isoSetup.mount.warnings.length > 0) && isoSetup.mount.volumes[0]?.rootPath && <button className="soft-button" onClick={() => {
            const root = isoSetup.mount.volumes[0].rootPath!;
            void window.galLauncher.openPath(root).catch(error => lib.reportFailure("虚拟光驱未能打开", "点击“重新打开虚拟光驱”再试一次。如果镜像来自移动硬盘，请先插回硬盘。", error,
              async () => { await window.galLauncher.openPath(root); }, "重新打开虚拟光驱"));
          }}>在资源管理器中查看镜像</button>}
          <p className="iso-safety-hint">导入过程只挂载并读取目录，不会执行 autorun 或安装程序。安装过程不计入游玩时长。</p>
          <div className="modal-actions"><button className="soft-button" onClick={closeOverlay}>取消并卸载</button><button className="play-button" onClick={commitIso}>保存镜像记录</button></div>
        </section>
      </div>}

      {isFullscreen && <div className={`immersive-topbar ${showFullscreenControls ? "visible" : ""}`} inert={!showFullscreenControls} aria-hidden={!showFullscreenControls} onMouseEnter={revealFullscreenControls}>
        <button onClick={() => void toggleFullscreen()} aria-label="退出沉浸式全屏"><Minimize2 size={16} /> 返回窗口</button>
        <button onClick={() => setIsImmersiveMenuOpen(true)} aria-label="打开沉浸式菜单"><Menu size={16} /> 菜单</button>
      </div>}
      {isGamepadActive && (
        <div className="gamepad-hints" aria-live="polite">
          <span><b>A</b> 启动/确认</span><span><b>B</b> 返回</span><span><b>X</b> 资料</span><span><b>☰</b> 菜单</span>
        </div>
      )}
      {isImmersiveMenuOpen && (
        <div className="immersive-menu-backdrop" onClick={(event) => { if (event.target === event.currentTarget) setIsImmersiveMenuOpen(false); }}>
          <section className="immersive-menu" role="dialog" aria-modal="true" aria-labelledby="immersive-menu-title">
            <span className="immersive-menu-kicker">沉浸模式</span>
             <h2 id="immersive-menu-title">{isFullscreen ? "继续浏览你的书架" : "准备进入沉浸式全屏"}</h2>
             <button onClick={() => setIsImmersiveMenuOpen(false)}>继续浏览</button>
             <button onClick={() => { setIsImmersiveMenuOpen(false); lib.setIsCategoriesOpen(false); lib.clearCollectionFilters(); setViewMode("collection"); }}><Library size={17} /> 打开书架</button>
             <button onClick={() => { setIsImmersiveMenuOpen(false); lib.setIsCategoriesOpen(true); }}><FolderTree size={17} /> 管理分类</button>
             <button onClick={() => { setIsImmersiveMenuOpen(false); setIsThemeOpen(true); }}><Palette size={17} /> 切换主题</button>
             <button onClick={() => void toggleFullscreen()}>{isFullscreen ? <><Minimize2 size={17} /> 返回窗口模式</> : <><Maximize2 size={17} /> 进入沉浸式全屏</>}</button>
            <p>F11 切换全屏 · Esc 打开此菜单</p>
          </section>
        </div>
      )}
      {hasRunningImportTask && !taskPanelDismissed && <div className={`bulk-enrichment-toast ${taskPanelExpanded ? "bulk-task-panel" : "bulk-task-panel-collapsed"}`} role="status" aria-live="polite">
        <div className="bulk-task-panel-heading">
          <strong>导入与资料任务{!taskPanelExpanded && (lib.isScanningBulk ? " · 扫描中" : " · 补全中")}</strong>
          <div className="bulk-task-panel-actions">
            <button type="button" onClick={() => setTaskPanelExpanded(current => !current)}>{taskPanelExpanded ? "收起" : "展开"}</button>
            <button type="button" aria-label="关闭任务浮窗" title="隐藏浮窗，任务继续运行" onClick={() => setTaskPanelDismissed(true)}><X size={16} /></button>
          </div>
        </div>
        {taskPanelExpanded && <>
          {lib.isScanningBulk && <span>正在扫描：已检查 {lib.bulkScanProgress?.gameFolderCount ?? 0} 个游戏目录，发现 {lib.bulkScanProgress?.scannedFiles ?? 0} 个启动文件。扫描总量尚未确定。</span>}
          {lib.bulkScanItems.length > 0 && <span>最近扫描：输入项 {scanInputCount} · 启动文件 {scanLaunchPaths.size} · 游戏目录 {scanGameFolders} · 已入库 {scanImportedGameCount} 部 · ISO {scanIsoCount} · 未完成 {lib.bulkScanItems.filter(item => item.status === "incomplete").length}</span>}
          {bulkEnrichment && <div className="bulk-task-counts"><span>资料补全已处理 {bulkEnrichment.completed}/{bulkEnrichment.total}</span><span>自动完成 {bulkEnrichment.autoCompleted}</span><span>待确认 {bulkEnrichment.review}</span><span>未命中 {bulkEnrichment.unmatched}</span><span>失败 {bulkEnrichment.failed}</span><span>剩余 {bulkEnrichment.pending}</span></div>}
          {lib.isScanningBulk && <button type="button" onClick={lib.cancelBulkScan}>取消扫描</button>}
          {bulkEnrichment?.active && !bulkEnrichment.cancelled && <button type="button" onClick={cancelBulkEnrichment}>停止剩余任务</button>}
        </>}
      </div>}
      <SideSheet
        game={selected}
        isOpen={isInfoOpen}
        onClose={() => setIsInfoOpen(false)}
        clockTick={clockTick}
        onRescanMetadata={openMetadataCandidates}
        onFindCovers={findCovers}
        onEdit={startEdit}
        onDelete={deleteGame}
        onRetryBangumiRating={retryBangumiRating}
        onOpenBangumi={openBangumi}
        onRetryTranslation={retryTranslation}
        isSearchingMetadata={isSearchingMetadata}
        isFindingCovers={isFindingCovers}
        metadataKeyword={metadataKeyword}
        onToggleEnhancement={requestEnhancement}
        isEnhancementBusy={isInstallingEnhancementTool}
        onSetPlayTimeTarget={lib.setPlayTimeTarget}
        onClearPlayTimeAdjustment={lib.clearPlayTimeAdjustment}
        displayTitleOf={lib.displayTitleOf}
      />

      {(bulkCandidates.length > 0 || lib.bulkScanItems.length > 0) && (
        <div className="modal-backdrop">
          <section className="modal bulk-import-modal" role="dialog" aria-modal="true" aria-labelledby="bulk-import-title">
            <div className="modal-header"><div><h2 id="bulk-import-title">批量导入扫描结果</h2><p>输入项 {scanInputCount} · 启动文件 {scanLaunchPaths.size} · 游戏目录 {scanGameFolders} · 已入库 {scanImportedGameCount} 部 · 待确认 {bulkGroups.length} 组 · ISO {scanIsoCount} 个。扫描器只读取文件，不会运行候选程序。</p></div><button className="icon-button" aria-label="关闭扫描结果" onClick={() => { setBulkCandidates([]); lib.setBulkScanItems([]); }}><X size={18} /></button></div>
            {lib.bulkScanItems.length > 0 && <div className="bulk-scan-results" aria-label="每个输入项的扫描状态">
              {lib.bulkScanItems.map(item => {
                const normalizePath = (value: string) => value.replaceAll("/", "\\").replace(/[\\]+$/, "").toLocaleLowerCase();
                const existingCandidateCount = item.candidatePaths.filter(filePath => lib.games.some(game => gameHasLaunchPath(game, filePath))).length;
                const existing = (item.candidatePaths.length > 0 && existingCandidateCount === item.candidatePaths.length)
                  || lib.games.some(game => !game.executablePath && normalizePath(game.installPath) === normalizePath(item.path));
                const partialExisting = existingCandidateCount > 0 && existingCandidateCount < item.candidatePaths.length;
                const label = existing ? "已在游戏库中" : partialExisting ? `部分已存在 ${existingCandidateCount}/${item.candidatePaths.length} 项` : ({
                  ready: "可导入",
                  "needs-review": "需要确认启动文件",
                  "no-launch-file": "未发现支持的启动文件",
                  incomplete: "扫描未完成",
                  skipped: "已跳过",
                  iso: "ISO 镜像待处理"
                } as const)[item.status];
                return <div className={`bulk-scan-result ${item.status}`} key={item.path}>
                  <span><strong>{item.relativePath === "." ? item.path : item.relativePath}</strong><small>{label}{item.candidatePaths.length ? ` · ${item.candidatePaths.length} 个启动项` : ""}{item.isoPaths.length ? ` · ${item.isoPaths.length} 个 ISO 镜像` : ""}</small></span>
                  {item.issues.map(issue => <details key={`${issue.code}:${issue.path}`}><summary>查看此项未完成的原因</summary><small>{issue.path}: {issue.reason}</small></details>)}
                  {item.isoPaths.map(imagePath => <button type="button" className="soft-button" key={imagePath} onClick={() => queueIsoPaths([imagePath])}>检查 ISO · {imagePath.split(/[\\/]/).pop()}</button>)}
                  {!existing && item.status === "incomplete" && <div className="bulk-scan-actions">
                    <button type="button" className="soft-button" onClick={() => void lib.scanBulkImport(item.path, true, item.scanOptions || {})}>重试此目录</button>
                    {item.issues.some(issue => issue.code === "depth-limit" || issue.code === "file-limit" || issue.code === "folder-limit" || issue.code === "time-limit") && <button type="button" className="soft-button" onClick={() => void lib.scanBulkImport(item.scanRootPath || item.path, true, increasedLaunchScanOptions(item.scanOptions))}>提高上限继续扫描</button>}
                  </div>}
                  {!existing && item.status === "no-launch-file" && <div className="bulk-scan-actions"><button type="button" className="soft-button" onClick={() => void lib.addGameFromPath(item.path, item.path)}>手动选择启动文件</button><button type="button" className="soft-button" onClick={() => lib.addUnlinkedFolder(item.path)}>仅保留记录</button></div>}
                </div>;
              })}
            </div>}
            {bulkCandidates.length > 0 && <><div className="bulk-merge-toolbar"><span>跨目录合并时，勾选要归为同一作品的启动项</span><button type="button" className="soft-button" onClick={mergeSelectedLaunchItems}>合并所选启动项 ({bulkMergeSelectedPaths.length})</button></div><div className="bulk-import-list">
              {bulkGroups.map((groupInfo) => {
                const group = groupInfo.candidates;
                const folderKey = groupInfo.id;
                return <div key={folderKey} className="bulk-import-group">
                  <div className="bulk-import-group-title"><strong>{group[0].title}</strong><small>{group.length > 1 ? `${groupInfo.merged ? "跨目录合并项" : "同一目录下的启动项"} · ${bulkSplitPaths.includes(folderKey) ? "已拆分为多个作品" : "一部游戏"} · ${group.length} 个候选` : "无法自动确认启动项，请确认"}</small>{group.length > 1 && <div className="bulk-import-group-mode"><button type="button" className={bulkSplitPaths.includes(folderKey) ? "active" : ""} onClick={() => { setBulkSplitPaths(current => current.includes(folderKey) ? current : [...current, folderKey]); setBulkSelectedPaths(current => Array.from(new Set([...current, ...group.map(item => item.executablePath)]))); }}>拆分为多个作品</button><button type="button" className={!bulkSplitPaths.includes(folderKey) ? "active" : ""} onClick={() => { setBulkSplitPaths(current => current.filter(value => value !== folderKey)); setBulkSelectedPaths(current => [...current.filter(value => !group.some(item => bulkPathKey(item.executablePath) === bulkPathKey(value))), group.find(item => item.recommended)?.executablePath || group[0].executablePath]); }}>合并为一部</button></div>}</div>
                  <div className="bulk-import-group-actions">
                    <button type="button" className="soft-button" onClick={async () => {
                      const game = await lib.addGameFromPath(group[0].installPath, group[0].installPath);
                      if (!game) return;
                      lib.setBulkScanItems(current => current.map(item => item.candidatePaths.some(filePath => group.some(candidate => bulkPathKey(candidate.executablePath) === bulkPathKey(filePath)))
                        ? { ...item, status: "ready", selectedLaunchPaths: [game.executablePath] }
                        : item));
                      removeBulkCandidateGroup(groupInfo);
                    }}>手动选择启动文件</button>
                    <button type="button" className="soft-button" onClick={() => {
                      lib.addUnlinkedFolder(group[0].installPath);
                      removeBulkCandidateGroup(groupInfo);
                    }}>仅保留记录</button>
                    <button type="button" className="soft-button" onClick={() => removeBulkCandidateGroup(groupInfo, "skipped")}>跳过此目录</button>
                  </div>
                  {group.map(candidate => <BulkLaunchCandidateRow
                    key={candidate.executablePath}
                    candidate={candidate}
                    selected={bulkSelectedPaths.some(filePath => bulkPathKey(filePath) === bulkPathKey(candidate.executablePath))}
                    mergeSelected={bulkMergeSelectedPaths.some(filePath => bulkPathKey(filePath) === bulkPathKey(candidate.executablePath))}
                    radioName={group.length > 1 && !bulkSplitPaths.includes(folderKey) ? `bulk-launch-${folderKey}` : undefined}
                    onSelect={checked => selectBulkCandidate(candidate, checked)}
                    onMergeSelect={checked => setBulkMergeSelectedPaths(current => checked
                      ? [...current.filter(filePath => bulkPathKey(filePath) !== bulkPathKey(candidate.executablePath)), candidate.executablePath]
                      : current.filter(filePath => bulkPathKey(filePath) !== bulkPathKey(candidate.executablePath)))}
                  />)}
                </div>;
              })}
            </div>
            <div className="bulk-import-shelf-row">
              <label className="bulk-import-shelves">同时放入书架（可多选）<select multiple value={bulkBookshelfIds} onChange={event => setBulkBookshelfIds(Array.from(event.target.selectedOptions, option => option.value))}>{bookshelves.map(shelf => <option key={shelf.id} value={shelf.id}>{shelf.name}</option>)}</select></label>
              <button type="button" className="soft-button" onClick={() => {
                const name = window.prompt("新建书架名称");
                if (name === null) return;
                try {
                  const shelf = createBookshelf(name);
                  setBulkBookshelfIds(current => [...current, shelf.id]);
                } catch (error) {
                  lib.reportFailure("分类未能创建", "请填写分类名称；已有同名分类时，请换一个名称，然后再次点击创建。", error);
                }
              }}>新建书架</button>
            </div>
            {collectionScope === "shelf" && bulkBookshelfIds.includes(collectionBookshelfId) && <small className="bulk-import-shelf-hint">当前书架已默认选中；同一目录下的多个启动程序默认只选择推荐项，其他候选请手动确认。</small>}
            </>}
            <div className="modal-actions"><button className="soft-button" onClick={() => { setBulkCandidates([]); setBulkMergedGroups([]); setBulkMergeSelectedPaths([]); lib.setBulkScanItems([]); }}>关闭</button>{bulkCandidates.length > 0 && <button className="play-button" disabled={!bulkSelectedPaths.length} onClick={() => importBulkCandidates(bulkCandidates, bulkBookshelfIds, bulkSplitPaths, bulkSelectedPaths, bulkMergedGroups)}>导入已选择的 {selectedGameCount} 部游戏</button>}</div>
          </section>
        </div>
      )}

      {missingLaunchGame && (
        <div className="modal-backdrop missing-launch-backdrop">
          <section className="modal missing-launch-modal" role="dialog" aria-modal="true" aria-labelledby="missing-launch-title">
            <div className="missing-launch-copy">
              <Gamepad2 size={28} />
              <div>
                <h2 id="missing-launch-title">{missingLaunchReason === "location-unavailable" ? "游戏位置暂不可用" : missingLaunchReason === "missing-iso" ? "ISO 镜像暂不可用" : missingLaunchReason === "missing-iso-entry" ? "镜像内启动文件不可用" : "找不到启动文件"}</h2>
                <p>{missingLaunchReason === "location-unavailable"
                  ? `“${missingLaunchGame.title}”所在的盘符或网络位置当前不可用。请重新连接设备或网络；如果游戏已移动，也可以重新关联启动文件。`
                  : missingLaunchReason === "missing-iso"
                    ? `“${missingLaunchGame.title}”关联的 ISO 镜像当前无法访问。游戏资料和游玩记录会保留，你可以选择镜像的新位置。`
                    : missingLaunchReason === "missing-iso-entry"
                      ? `“${missingLaunchGame.title}”关联的镜像内路径无法启动。可以重新挂载镜像并选择一个启动文件，或只保留游戏记录。`
                      : `“${missingLaunchGame.title}”的启动文件已不存在。资料、封面和游玩记录会继续保留，你可以重新选择启动文件，也可以只把它留在收藏中。`}</p>
              </div>
            </div>
            <div className="modal-actions missing-launch-actions">
              <button className="soft-button" onClick={dismissMissingLaunch}>暂不关联，仅保留收藏</button>
              {missingLaunchReason === "missing-iso" && <button className="play-button" onClick={() => void associateIsoWithGame(missingLaunchGame, true)}>选择新的 ISO</button>}
              {missingLaunchReason === "missing-iso-entry" && <button className="play-button" onClick={() => void associateIsoWithGame(missingLaunchGame)}>选择镜像内启动文件</button>}
              {(!missingLaunchReason || missingLaunchReason === "missing-executable" || missingLaunchReason === "location-unavailable") && <button className="play-button" onClick={() => void relinkMissingGame(missingLaunchGame)}>重新关联启动文件</button>}
            </div>
          </section>
        </div>
      )}

      {isEditing && draft && (
        <div className="modal-backdrop">
          <section className="modal">
            <div className="modal-header">
              <h2>编辑资料</h2>
              <button className="icon-button" onClick={closeEdit}>
                <X size={18} />
              </button>
            </div>

            <div className="form-grid">
              <label>
                标题
                <input value={draft.title} onChange={(event) => setDraft({ ...draft, title: event.target.value })} />
              </label>
              <label>
                原名
                <input value={draft.originalTitle} onChange={(event) => setDraft({ ...draft, originalTitle: event.target.value })} />
              </label>
              <label>
                会社
                <input value={draft.developer} onChange={(event) => setDraft({ ...draft, developer: event.target.value })} />
              </label>
              <label>
                发售日期
                <input value={draft.releaseDate} onChange={(event) => setDraft({ ...draft, releaseDate: event.target.value })} placeholder="YYYY-MM-DD" />
              </label>
              <label>
                状态
                <select value={draft.status} onChange={(event) => setDraft({ ...draft, status: event.target.value as GameStatus })}>
                  {statuses.map((status) => (
                    <option key={status}>{status}</option>
                  ))}
                </select>
              </label>
              <label className="full">
                标签
                <input value={draft.tags.join(", ")} onChange={(event) => setDraft({ ...draft, tags: event.target.value.split(/[，,]/).map((item) => item.trim()).filter(Boolean) })} placeholder="纯爱, 悬疑, 汉化" />
              </label>
              {bookshelves.length > 0 && (
                <fieldset className="full bookshelf-assignment">
                  <legend>收纳到书架</legend>
                  <div className="bookshelf-assignment-list">
                    {bookshelves.map((shelf) => {
                      const checked = (draft.bookshelfIds || []).includes(shelf.id);
                      return (
                        <label key={shelf.id}>
                          <input
                            type="checkbox"
                            checked={checked}
                            onChange={(event) => {
                              const current = new Set(draft.bookshelfIds || []);
                              if (event.target.checked) current.add(shelf.id);
                              else current.delete(shelf.id);
                              setDraft({ ...draft, bookshelfIds: [...current] });
                            }}
                          />
                          {shelf.name}
                        </label>
                      );
                    })}
                  </div>
                  <small>同一部游戏可以同时放入多个书架；这里只改变书架归属，不会复制游戏或记录。</small>
                </fieldset>
              )}
              <label className="full">
                简介
                <textarea value={draft.description} onChange={(event) => setDraft({ ...draft, description: event.target.value })} />
              </label>
              <label className="full">
                启动文件
                <input value={draft.executablePath} onChange={(event) => setDraft({ ...draft, executablePath: event.target.value })} />
              </label>
              <label className="full">
                启动参数
                <input value={draft.launchArguments ?? ""} onChange={(event) => setDraft({ ...draft, launchArguments: event.target.value })} placeholder="例如：--windowed --language=ja" />
                <small>快捷方式自带参数会保留，并与这里填写的参数一起传给目标程序。</small>
              </label>
              <label className="full">
                工作目录
                <input value={draft.workingDirectory} onChange={(event) => setDraft({ ...draft, workingDirectory: event.target.value })} />
              </label>
              <label className="full">
                <input
                  type="checkbox"
                  checked={draft.runAsAdministrator ?? false}
                  onChange={(event) => setDraft({ ...draft, runAsAdministrator: event.target.checked })}
                />
                以管理员身份启动
                <small>默认关闭；启用后，Windows 会在每次启动时请求授权。</small>
              </label>
              {draft.isoPath && <label className="full">ISO 镜像和内部路径
                <input value={draft.isoPath} readOnly />
                <small>镜像内启动文件：{draft.isoInternalPath || "尚未指定"} · 运行时自动重新挂载并选择卷，不保存固定盘符</small>
                <button type="button" className="soft-button" onClick={() => void associateIsoWithGame(draft)}>检查镜像并选择启动文件</button>
                <button type="button" className="soft-button" onClick={() => void associateIsoWithGame(draft, true)}>选择其他 ISO 重新关联</button>
              </label>}
              <label className="full">
                <input
                  type="checkbox"
                  checked={draft.localeEmulator?.enabled ?? false}
                  onChange={(event) => setDraft({
                    ...draft,
                    localeEmulator: {
                      enabled: event.target.checked,
                      executablePath: draft.localeEmulator?.executablePath || integrationSettings.localeEmulatorPath || ""
                    }
                  })}
                />
                使用 Locale Emulator 转区启动
              </label>
              {draft.localeEmulator?.enabled && (
                <label className="full">
                  LEProc 路径
                  <input value={draft.localeEmulator.executablePath} readOnly placeholder="请在资料页首次点击“一键转区”安装或绑定 LEProc.exe" />
                  <button type="button" className="soft-button" onClick={chooseLocaleEmulatorPath}>选择 LEProc</button>
                </label>
              )}
            </div>

            <div className="asset-row asset-drop-zone" aria-label="拖入图片替换封面">
              <button onClick={() => chooseImage("coverPath")}>
                <ImagePlus size={18} />
                选择封面
              </button>
              <button onClick={() => chooseImage("backgroundPath")}>
                <ImagePlus size={18} />
                选择背景图
              </button>
            </div>

            <div className="modal-actions">
              <button className="soft-button" onClick={closeEdit}>取消</button>
              <button className="play-button" onClick={saveDraft}>保存</button>
            </div>
          </section>
        </div>
      )}

      {isCoverPickerOpen && <CoverPicker candidates={coverCandidates} imageCache={imageCache} busy={isFindingCovers} elapsed={coverSearchElapsedSeconds} error={coverSearchError} sourceColors={sourceColors} onChoose={chooseCover} onRetry={lib.retryCoverSearch} onLocal={lib.chooseLocalCover} onCancel={lib.cancelCoverSearch} onSettings={() => { lib.cancelCoverSearch(); setIsThemeOpen(true); requestAnimationFrame(() => document.querySelector(".provider-settings")?.scrollIntoView({ block: "center" })); }} />}

      {isCandidatePickerOpen && (
        <div className="modal-backdrop">
          <section className="modal metadata-picker">
            <div className="modal-header">
              <h2>{isBulkMetadataReviewOpen ? `批量导入待确认（剩余 ${metadataReviewCount} 部）` : "确认作品资料"}</h2>
              <button className="icon-button" onClick={closeMetadataCandidates}>
                <X size={18} />
              </button>
            </div>
            <div className="metadata-search-row">
              <input value={metadataKeyword} onChange={(event) => setMetadataKeyword(event.target.value)} placeholder="输入标题重新搜索，例如 サクラノ刻 / WHITE ALBUM2" />
              <button className="soft-button" disabled={isSearchingMetadata} onClick={() => {
                const game = games.find((item) => item.id === candidateGameId);
                if (game) openMetadataCandidates(game, metadataKeyword);
              }}>
                <Search size={18} />
                搜索
              </button>
            </div>
            {isBulkMetadataReviewOpen && <p className="metadata-review-explanation">候选分数接近，系统没有自动覆盖《{games.find(item => item.id === candidateGameId)?.title || "当前游戏"}》的本地资料。请选择正确作品，或保留本地资料。</p>}
            <div className="metadata-candidate-list">
              {metadataCandidates.map((candidate: MetadataCandidate) => (
                <button key={`${candidate.source}-${candidate.sourceId}`} className="metadata-candidate" disabled={isApplyingMetadata} onClick={() => applyMetadataCandidate(candidate)}>
                  <div className="metadata-cover">
                    {candidate.coverUrl ? <img src={candidate.coverUrl} alt="" decoding="async" /> : <Gamepad2 size={30} />}
                  </div>
                  <div>
                    <strong>{candidate.title}</strong>
                    <span>原名：{candidate.originalTitle || "未知"}</span>
                    <small>发售日期：{candidate.releaseDate || "未知"} · 会社：{candidate.developer || "未知"} · 来源：{metadataSourceLabel(candidate.source)} · 匹配度 {Math.round(candidate.confidence * 100)}%</small>
                    <p>{candidate.descriptionPreview || "暂无简介预览"}</p>
                  </div>
                </button>
              ))}
              {isSearchingMetadata && <p className="candidate-empty">正在搜索资料候选，已等待 {metadataSearchElapsedSeconds} 秒…</p>}
              {!isSearchingMetadata && metadataSearchError && <p className="candidate-empty">搜索失败：{metadataSearchError}</p>}
              {!isSearchingMetadata && metadataCandidates.length === 0 && <div className="search-recovery">
                <p>{metadataSearchError ? "暂时无法取得作品资料。" : "没有找到匹配的作品资料。"}游戏和已有资料会保留。可以在上方换日文原名或英文名搜索，也可以直接手动填写。</p>
                <div className="search-recovery-actions">
                  {games.find(game => game.id === candidateGameId)?.originalTitle && <button className="soft-button" onClick={() => {
                    const game = games.find(item => item.id === candidateGameId);
                    if (game) { setMetadataKeyword(game.originalTitle); void openMetadataCandidates(game, game.originalTitle); }
                  }}>用日文原名搜索</button>}
                  <button className="soft-button" onClick={() => { const game = games.find(item => item.id === candidateGameId); if (game) { closeMetadataCandidates(); lib.startEdit(game); } }}>手动填写资料</button>
                </div>
              </div>}
            </div>
            {isBulkMetadataReviewOpen && <div className="metadata-review-actions"><button className="soft-button" type="button" onClick={skipBulkMetadataReview}>都不是，保留本地资料</button></div>}
          </section>
        </div>
      )}

      {ctxMenu && (
        <>
          <div className="ctx-backdrop" onClick={closeContextMenu} onContextMenu={(e) => { e.preventDefault(); closeContextMenu(); }} />
          <div className="ctx-menu" style={{ left: ctxMenu.x, top: ctxMenu.y }}>
            <button onClick={() => { launch(ctxMenu.game); closeContextMenu(); }}><Play size={16} /> 启动</button>
            <div className="ctx-divider" />
            <div className="ctx-subheader">修改状态</div>
            {statuses.map((s) => (
              <button key={s} className={ctxMenu.game.status === s ? "ctx-active" : ""} onClick={() => { persistGame({ ...ctxMenu.game, status: s }); closeContextMenu(); }}>
                {ctxMenu.game.status === s ? "✓ " : ""}{s}
              </button>
            ))}
            <div className="ctx-divider" />
            <button onClick={() => { startEdit(ctxMenu.game); closeContextMenu(); }}><Edit3 size={16} /> 编辑</button>
            <button className="ctx-danger" onClick={() => { deleteGame(ctxMenu.game); closeContextMenu(); }}><Trash2 size={16} /> 删除</button>
          </div>
        </>
      )}

      {isThemeOpen && (
        <div className="modal-backdrop">
          <section className="modal theme-modal">
            <div className="modal-header">
              <h2>主题设置</h2>
              <button className="icon-button" onClick={() => setIsThemeOpen(false)}>
                <X size={18} />
              </button>
            </div>
            <div className="theme-presets">
              {themePresets.map((preset) => (
                <button
                  key={preset.id}
                  className={`theme-card ${theme.id === preset.id ? "active" : ""}`}
                  onClick={() => setTheme(preset)}
                >
                  <span className={`theme-preview theme-preview-${preset.id}`} />
                  <strong>{preset.name}</strong>
                  <small>{preset.description}</small>
                </button>
              ))}
            </div>
            {/* Plan T12 / FS-01: a launcher-machine preference, so it lives in
                settings rather than on any game, and takes effect on restart. */}
            <section className="display-settings" aria-labelledby="display-settings-title">
              <div className="cache-settings-head"><strong id="display-settings-title">显示与沉浸</strong><small>启动器自身的显示方式，不会改变游戏的分辨率或全屏。</small></div>
              {/* Plan T14 / LANG-01: which name to show. This only changes what
                  is displayed; the stored titles are never overwritten. */}
              <div className="display-setting-row">
                <span>标题显示语言<small>只影响显示与排序，不会改写已保存的标题。</small></span>
                <select
                  aria-label="标题显示语言"
                  value={lib.displayTitlePreference}
                  onChange={event => lib.setDisplayTitlePreference(event.target.value as typeof lib.displayTitlePreference)}
                >
                  <option value="chinese">中文优先</option>
                  <option value="original">原名优先</option>
                  <option value="english">英文优先</option>
                </select>
              </div>
              <label className="display-setting-row">
                <input
                  type="checkbox"
                  checked={startFullscreen}
                  onChange={event => {
                    const next = event.target.checked;
                    setStartFullscreen(next);
                    void window.galLauncher.setStartupFullscreen?.(next).then((result) => {
                      if (result?.ok === false) {
                        setStartFullscreen(!next);
                        lib.setNotice("无法保存启动全屏设置");
                      } else {
                        lib.setNotice(next ? "已开启，下次启动启动器时生效" : "已关闭，下次启动时恢复正常窗口");
                      }
                    }).catch(error => {
                      setStartFullscreen(!next);
                      lib.reportFailure("启动全屏设置未能保存", "已恢复原设置。点击“重新保存全屏设置”再试一次。", error,
                        async () => { const result = await window.galLauncher.setStartupFullscreen(next); if (!result.ok) throw new Error("全屏设置未被保存"); setStartFullscreen(next); }, "重新保存全屏设置");
                    });
                  }}
                />
                <span>启动启动器即全屏<small>修改后需要重启启动器生效。</small></span>
              </label>
              {/* Provider preferences are persisted by main-process machine settings. */}
              <div className="provider-settings">
                <div className="cache-settings-head">
                  <strong>资料源</strong>
                  <small>分别控制资料、评分和图片；可自动翻译来源简介。优先级数字越小越先尝试。</small>
                </div>
                <div className="provider-rows">
                  {lib.metadataProviders.map(provider => {
                    const enabled = !lib.providerSettings.disabled.includes(provider.id);
                    const plan = lib.providerSearchPlan();
                    return (
                      <div key={provider.id} className="provider-row">
                        <label className="provider-row-main">
                          <input type="checkbox" checked={enabled} disabled={!lib.providerSettingsReady} onChange={() => lib.toggleProvider(provider.id)} />
                          <span>{provider.label}</span>
                        </label>
                        <div className="provider-capabilities">
                          {provider.capabilities.map(capability => {
                            const on = lib.canProviderServe(provider.id, capability);
                            // A capability the source does not have is shown
                            // as unavailable rather than as a dead checkbox.
                            const capable = provider.capabilities.includes(capability);
                            return (
                              <button
                                key={capability}
                                type="button"
                                className={`provider-capability ${on ? "on" : "off"} ${capable ? "" : "unavailable"}`}
                                disabled={!lib.providerSettingsReady || !enabled || !capable}
                                onClick={() => lib.toggleProviderCapability(provider.id, capability)}
                              >
                                {CAPABILITY_LABELS[capability]}
                              </button>
                            );
                          })}
                        </div>
                        <label className="provider-priority">优先级<select disabled={!lib.providerSettingsReady || !enabled} value={lib.providerSettings.priority[provider.id] ?? lib.metadataProviders.indexOf(provider)} onChange={event => lib.setProviderPriority(provider.id, Number(event.target.value))}>
                          {lib.metadataProviders.map((item, rank) => <option key={item.id} value={rank}>{rank + 1}</option>)}
                        </select></label>
                      </div>
                    );
                  })}
                </div>
                {lib.providerSearchPlan().blocked && (
                  <p className="provider-blocked" role="status">
                    所有基础资料源都已关闭，搜索资料会无法进行。请至少开启一个提供基础资料的来源。
                  </p>
                )}
                {lib.providerSettingsError && <p className="provider-blocked" role="alert">资料源偏好未能读取或保存：{lib.providerSettingsError}</p>}
              </div>
            </section>
            <section className="cache-settings" aria-labelledby="cache-settings-title">
              <div className="cache-settings-head"><strong id="cache-settings-title">存储与缓存</strong><small>清理仅释放临时封面缓存，游戏资料和已保存图片会保留。</small></div>
              <div className="cache-settings-stats"><span>临时缓存 <b>{cacheStats ? formatBytes(cacheStats.totalBytes) : "—"}</b><small>{cacheStats ? `${cacheStats.totalFiles} 个文件` : "正在读取…"}</small></span><span>游戏资料与图片 <b>{cacheStats ? formatBytes(cacheStats.protectedStorage?.bytes || 0) : "—"}</b><small>保留，不参与清理</small></span></div>
              <div className="cache-settings-location"><div><span>存储位置</span><small className="cache-settings-path" title={cacheStats?.root}>{cacheStats?.root || "读取中…"}</small></div><button className="soft-button" disabled={cacheBusy} onClick={() => void migrateCache()}>更改位置</button></div>
              <div className="cache-settings-limit">
              <label>缓存容量上限<select value={cacheLimitBytes} disabled={cacheBusy} onChange={event => void changeCacheLimit(Number(event.target.value))}><option value={256 * 1024 * 1024}>256 MB</option><option value={512 * 1024 * 1024}>512 MB</option><option value={1024 * 1024 * 1024}>1 GB</option><option value={2 * 1024 * 1024 * 1024}>2 GB</option></select></label>
              <button className="soft-button" disabled={cacheBusy} onClick={() => void cleanCache()}>清理到上限</button></div>
            </section>
            <div className="settings-shortcuts"><span>游戏库管理</span><div><button className="soft-button" onClick={() => setShowRecentlyRemoved(true)}>最近移除 {recentlyRemoved.length ? `(${recentlyRemoved.length})` : ""}</button><button className="soft-button" onClick={() => { setIsThemeOpen(false); lib.setIsCategoriesOpen(true); lib.clearCollectionFilters(); setViewMode("collection"); }}>批量归类与移除</button></div></div>
            <div className="settings-shortcuts"><span>显示模式</span><button className="soft-button" onClick={() => void toggleFullscreen()}><Maximize2 size={16} /> {isFullscreen ? "退出全屏" : "沉浸式全屏"}<kbd>F11</kbd></button></div>
            <div className="modal-actions">
              <button className="soft-button" onClick={() => setTheme(defaultTheme)}>恢复默认</button>
              <button className="play-button" onClick={() => setIsThemeOpen(false)}>完成</button>
            </div>
          </section>
        </div>
      )}

      {showRecentlyRemoved && <div className="modal-backdrop" onClick={event => { if (event.target === event.currentTarget) setShowRecentlyRemoved(false); }}>
        <section className="modal recently-removed-modal" role="dialog" aria-modal="true" aria-labelledby="recently-removed-title">
          <div className="modal-header"><div><h2 id="recently-removed-title">最近移除</h2><p>记录保留 30 天，可恢复到游戏库。</p></div><button className="icon-button" onClick={() => setShowRecentlyRemoved(false)} aria-label="关闭"><X size={18} /></button></div>
          {!recentlyRemoved.length && <p className="recently-removed-empty">最近 30 天没有移除记录。</p>}
          <div className="recently-removed-list">{recentlyRemoved.map(entry => <div key={entry.id} className="recently-removed-item">
            <div>{entry.game.launchIconDataUrl ? <img src={entry.game.launchIconDataUrl} alt="" /> : <Gamepad2 size={24} />}<span><strong>{entry.game.title}</strong><small>移除于 {new Date(entry.removedAt).toLocaleString()} · 保留至 {new Date(entry.expiresAt).toLocaleDateString()}</small></span></div>
            <button className="soft-button" onClick={() => { void restoreRemovedGames([entry.id]); }}>恢复</button>
          </div>)}</div>
        </section>
      </div>}

      {enhancementSetup && <div className="modal-backdrop enhancement-setup-backdrop">
        <section className="modal enhancement-setup" role="dialog" aria-modal="true" aria-labelledby="enhancement-heading">
          <div className="modal-header"><h2 id="enhancement-heading">{enhancementSetup.toolId === "magpie" ? "启用游戏超分" : "启用转区启动"}</h2><button className="icon-button" disabled={enhancementBusy} onClick={() => setEnhancementSetup(null)} aria-label="关闭"><X size={18} /></button></div>
          <p>《{enhancementSetup.game.title}》 · {enhancementSetup.toolId === "magpie" ? "选择画质方案，下次启动自动应用。" : "配置 Locale Emulator，已有安装可直接选择，否则自动下载部署。"}</p>
          {enhancementSetup.toolId === "magpie" && <div className="magpie-preset-grid" role="radiogroup" aria-label="超分方案">
            {magpiePresets.map(preset => <button
              key={preset.id}
              type="button"
              role="radio"
              aria-checked={enhancementSetup.magpiePresetId === preset.id}
              aria-describedby="magpie-selected-details"
              disabled={enhancementBusy}
              className={`magpie-preset-card ${enhancementSetup.magpiePresetId === preset.id ? "selected" : ""}`}
              onClick={() => setEnhancementSetup(current => current ? { ...current, magpiePresetId: preset.id } : current)}
            >
              <span className="magpie-preset-name">{{ light: "轻量", balanced: "均衡", quality: "精细", fourK: "极致" }[preset.id]}</span>
              <strong>{{ light: "低负载", balanced: "日常推荐", quality: "细节优先", fourK: "高负载" }[preset.id]}</strong>
            </button>)}
          </div>}
          {enhancementSetup.toolId === "magpie" && <>
            <div className="magpie-selected-details" id="magpie-selected-details" aria-live="polite">
              {magpiePresets.filter(preset => preset.id === enhancementSetup.magpiePresetId).map(preset => <div key={preset.id}>
                <p>{preset.description}</p>
                <small>{preset.recommendation}。仅供选档参考，流畅度以实际游戏为准。</small>
              </div>)}
            </div>
            <div className="magpie-output-info">
              <strong>输出分辨率 · 自动适配游戏所在显示器</strong>
              <p>1080p 屏 → 1920 × 1080<br />1440p 屏 → 2560 × 1440<br />4K 屏 → 3840 × 2160</p>
              <small>四档都适用以上分辨率，只改变处理算法和显卡负载。保持原画比例，比例不同时会留黑边。</small>
            </div>
          </>}
          {enhancementBusy ? <div className="enhancement-install-status" role="status" aria-live="polite"><strong>{enhancementToolProgress ? enhancementPhaseLabel(enhancementToolProgress.phase) : "正在应用方案"}</strong><progress max="100" value={enhancementToolProgress?.percent ?? undefined} /><span>{enhancementToolProgress?.percent != null ? `${enhancementToolProgress.percent}%` : "请稍候…"}</span></div> : <div className="enhancement-setup-options">
            {enhancementSetup.executablePath && <button className="play-button" onClick={() => void completeEnhancementSetup("configured")}>{enhancementSetup.toolId === "magpie" ? "应用所选方案" : "启用"}</button>}
            <button className="soft-button" onClick={() => void completeEnhancementSetup("existing")}>{enhancementSetup.executablePath ? "更换" : "选择已有"} {enhancementSetup.toolId === "magpie" ? "Magpie.exe" : "LEProc.exe"}</button>
            {!enhancementSetup.executablePath && <button className="play-button" onClick={() => void completeEnhancementSetup("install")}>一键安装并启用</button>}
            {enhancementSetup.toolId === "magpie" && enhancementSetup.game.magpieEnabled && <button className="soft-button danger" onClick={() => { void toggleGameEnhancement(enhancementSetup.game, "magpie"); setEnhancementSetup(null); }}>关闭当前游戏超分</button>}
          </div>}
          {enhancementError && <p role="alert">{enhancementError}</p>}
          <small>{enhancementSetup.toolId === "magpie" ? "方案仅对当前游戏生效，可随时更换。" : "配置完成后仅为当前游戏启用；其他作品可以复用已安装的工具。"}</small>
        </section>
      </div>}
      {lib.libraryBlocked && (
        <div className="library-blocked" role="alertdialog" aria-labelledby="library-blocked-title">
          <h2 id="library-blocked-title">游戏库无法读取</h2>
          <p>启动器暂时无法读取保存的游戏记录，已停止自动保存，避免覆盖原文件。</p>
          <details><summary>查看详细信息</summary><pre>{lib.libraryBlocked.message}</pre></details>
          {lib.libraryBlocked.path && <p className="library-blocked-path">文件位置：{lib.libraryBlocked.path}</p>}
          <p className="library-blocked-hint">
            如果有以前导出的备份，请点击“从备份恢复”；如果刚刚恢复了磁盘连接，请点击“重新读取游戏库”。不要删除游戏库文件。
          </p>
          <div className="library-blocked-actions">
            <button className="play-button" onClick={() => void lib.importBackup()}>从备份恢复</button>
            <button className="soft-button" onClick={() => window.location.reload()}>重新读取游戏库</button>
          </div>
        </div>
      )}
      {(lib.saveFailure || lib.operationFailure) && <div className="recovery-notices">
        {lib.saveFailure && <RecoveryNotice issue={{ ...lib.saveFailure, retry: lib.saveCurrentLibrary,
          secondary: { label: "导出当前修改备份", run: lib.exportBackup } }} busy={lib.recoveryBusy}
          onRetry={() => void lib.runRecovery({ ...lib.saveFailure!, retry: lib.saveCurrentLibrary })} />}
        {lib.operationFailure && <RecoveryNotice issue={lib.operationFailure} busy={lib.recoveryBusy}
          onRetry={() => void lib.runRecovery(lib.operationFailure!)} onDismiss={lib.dismissOperationFailure} />}
      </div>}
      {notice && (
        <button className="toast" onClick={() => setNotice("")} title="关闭提示">
          <span role="status" aria-live="polite">{notice}</span>
          <X size={16} aria-hidden="true" />
        </button>
      )}
    </div>
  );
}

createRoot(document.getElementById("root")!).render(
  <React.StrictMode>
    <UiErrorBoundary><App /></UiErrorBoundary>
  </React.StrictMode>
);
