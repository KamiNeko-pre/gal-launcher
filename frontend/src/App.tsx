import { useEffect, useMemo, useRef, useState } from "react";
import { Shield, X } from "lucide-react";
import { getLauncherApi, normalizeApiError } from "./api/client";
import { getLauncherEventBus } from "./api/events";
import { resolveEffectiveNsfwMode } from "./domain/nsfw";
import type { LegacyLibraryDetection } from "./domain/types";
import { FaultRecoveryModal } from "./components/FaultRecoveryModal";
import { BulkImportManager } from "./features/bulk-import/BulkImportModal";
import { MetadataQueueBanner } from "./features/bulk-import/MetadataQueueBanner";
import { CategoriesOverlay } from "./features/categories-overlay/CategoriesOverlay";
import { CommandPalette } from "./features/command-palette/CommandPalette";
import { ContextMenu } from "./features/context-menu/ContextMenu";
import { CoverPickerModal } from "./features/cover-picker/CoverPickerModal";
import { DetailSheet } from "./features/detail-sheet/DetailSheet";
import { GameEditorModal } from "./features/detail-sheet/GameEditorModal";
import { MetadataCandidateModal } from "./features/detail-sheet/MetadataCandidateModal";
import { DiscoverModal } from "./features/discover/DiscoverModal";
import { GamepadAndImmersiveControls } from "./features/gamepad/GamepadAndImmersiveControls";
import { SupportExport } from "./features/settings/SupportExport";
import { SettingsModal } from "./features/settings/SettingsModal";
import { PlayStatsModal } from "./features/stats/PlayStatsModal";
import { SteamImportModal } from "./features/steam-import/SteamImportModal";
import { TrashModal, runLegacyImportWithFeedback, runPortableImportWithFeedback } from "./features/trash-backup/TrashModal";
import { UpdateModal } from "./features/updater/UpdateModal";
import { useFilterStore } from "./stores/filterStore";
import { useLibraryStore } from "./stores/libraryStore";
import { useSessionStore } from "./stores/sessionStore";
import { useTaskStore } from "./stores/taskStore";
import { useUiStore } from "./stores/uiStore";
import { ThemeHost } from "./themes/ThemeHost";
import { scalingNoticeId, showScalingFailure } from "./features/launch/magpieRecovery";
import { showSteamUnobservedNotice } from "./features/launch/launchGameWithRecovery";

export function App() {
  const blocked = useLibraryStore((s) => s.blocked);
  const gamesCount = useLibraryStore((s) => s.games.length);
  const hydrate = useLibraryStore((s) => s.hydrate);
  const applyAuthoritativeGame = useLibraryStore((s) => s.applyAuthoritativeGame);
  const applyInstallStatusBatch = useLibraryStore((s) => s.applyInstallStatusBatch);
  const [legacyDetection, setLegacyDetection] = useState<LegacyLibraryDetection | null>(null);
  const [legacyPromptDismissed, setLegacyPromptDismissed] = useState(false);

  const applyObservation = useSessionStore((s) => s.applyObservation);
  const endSession = useSessionStore((s) => s.endSession);
  const setRecoveredNotices = useSessionStore((s) => s.setRecoveredNotices);
  const recordSaveFailure = useSessionStore((s) => s.recordSaveFailure);

  const updateMetadataProgress = useTaskStore((s) => s.updateMetadataProgress);
  const setMetadataQueueSnapshot = useTaskStore((s) => s.setMetadataQueueSnapshot);
  const setMetadataQueueError = useTaskStore((s) => s.setMetadataQueueError);
  const updateBulkScanProgress = useTaskStore((s) => s.updateBulkScanProgress);
  const updateEnhancementProgress = useTaskStore((s) => s.updateEnhancementProgress);
  const setSearchDiagnostics = useTaskStore((s) => s.setSearchDiagnostics);

  const toastNotice = useUiStore((s) => s.toastNotice);
  const errorNotices = useUiStore((s) => s.errorNotices);
  const recoveryBusy = useUiStore((s) => s.recoveryBusy);
  const setActiveTheme = useUiStore((s) => s.setActiveTheme);
  const setIsFullscreen = useUiStore((s) => s.setIsFullscreen);
  const setStartFullscreen = useUiStore((s) => s.setStartFullscreen);
  const setAppVersion = useUiStore((s) => s.setAppVersion);
  const updateSettings = useUiStore((s) => s.updateSettings);
  const setUpdateSettings = useUiStore((s) => s.setUpdateSettings);
  const setLatestRelease = useUiStore((s) => s.setLatestRelease);
  const setPendingUpdate = useUiStore((s) => s.setPendingUpdate);
  const setUpdateProgress = useUiStore((s) => s.setUpdateProgress);
  const privacy = useUiStore((s) => s.privacy);
  const bossPrivacyActive = useUiStore((s) => s.bossPrivacyActive);
  const setPrivacy = useUiStore((s) => s.setPrivacy);
  const toggleBossPrivacy = useUiStore((s) => s.toggleBossPrivacy);
  const setIsThemeOpen = useUiStore((s) => s.setIsThemeOpen);
  const showToast = useUiStore((s) => s.showToast);
  const clearToast = useUiStore((s) => s.clearToast);
  const pauseToast = useUiStore((s) => s.pauseToast);
  const resumeToast = useUiStore((s) => s.resumeToast);
  const pushErrorNotice = useUiStore((s) => s.pushErrorNotice);
  const dismissErrorNotice = useUiStore((s) => s.dismissErrorNotice);
  const runRecoveryAction = useUiStore((s) => s.runRecoveryAction);
  const closeTopOverlay = useUiStore((s) => s.closeTopOverlay);

  const collectionScope = useFilterStore((s) => s.collectionScope);
  const collectionBookshelfId = useFilterStore((s) => s.collectionBookshelfId);
  const setDisplayTitlePreference = useFilterStore((s) => s.setDisplayTitlePreference);
  const selectCollectionScope = useFilterStore((s) => s.selectCollectionScope);

  const bannerNotices = useMemo(
    () => errorNotices.filter((item) => item.severity === "banner"),
    [errorNotices]
  );

  const enqueueImportedMetadata = async (gameIds: string[], trackSingle: boolean) => {
    if (!gameIds.length) return;
    if (trackSingle && gameIds.length === 1) {
      useTaskStore.getState().trackSingleImportMetadata(gameIds[0]);
    }
    try {
      await getLauncherApi().metadata.enqueueMetadata(gameIds);
    } catch (err) {
      const normalized = normalizeApiError(err, "加入后台资料匹配队列失败");
      pushErrorNotice({
        severity: "modal",
        code: normalized.code,
        title: "加入后台资料匹配队列失败",
        guidance: "游戏已成功导入，但自动资料匹配未能入队。可重试或稍后在详情页手动搜索资料。",
        details: normalized.message,
        actions: [
          { label: "重试资料匹配", variant: "primary", run: () => enqueueImportedMetadata(gameIds, trackSingle) }
        ]
      });
    }
  };

  const processDroppedPaths = async (paths: string[]) => {
    if (!paths.length) return;
    const api = getLauncherApi();
    const beforeIds = new Set(useLibraryStore.getState().games.map((g) => g.id));
    const pickSingleFileAndImport = async () => {
      try {
        const picked = await api.import.pickLaunchFile();
        if (!picked) return;
        const imported = await api.import.importGames([picked]);
        for (const game of imported) applyAuthoritativeGame(game);
        if (imported.length === 0) {
          pushErrorNotice({
            severity: "modal",
            title: "未能导入所选启动文件",
            guidance: "所选文件可能已无效或未能创建游戏条目，请重新确认文件后重试。",
            actions: [{ label: "重新选择启动文件", variant: "primary", run: pickSingleFileAndImport }]
          });
          return;
        }
        useFilterStore.getState().setSelectedId(imported[0].id);
        showToast(`已手动导入 ${imported.length} 部游戏`);
        void enqueueImportedMetadata(imported.map((g) => g.id), imported.length === 1);
      } catch (error) {
        pushErrorNotice({
          severity: "modal",
          title: "手动导入启动文件失败",
          guidance: "请确认选择了有效的 EXE/BAT/CMD/LNK 文件后重试。",
          details: normalizeApiError(error).message,
          actions: [{ label: "重新选择启动文件", variant: "primary", run: pickSingleFileAndImport }]
        });
      }
    };
    try {
      const res = await api.import.importDroppedPaths(paths);
      const newlyAddedIds: string[] = [];
      let existingCount = 0;
      for (const game of res.games) {
        if (beforeIds.has(game.id)) existingCount += 1;
        else newlyAddedIds.push(game.id);
        applyAuthoritativeGame(game);
      }
      const newCount = newlyAddedIds.length;
      if (newlyAddedIds.length > 0) {
        useFilterStore.getState().setSelectedId(newlyAddedIds[0]);
        void enqueueImportedMetadata(newlyAddedIds, newlyAddedIds.length === 1);
      }
      if (res.scanResult) {
        useTaskStore.getState().finishBulkScan(res.scanResult);
      }
      const hasReviewOrIso = Boolean(
        res.scanResult?.items?.some((item) => ["iso", "needs-review", "incomplete", "skipped"].includes(item.status))
      );
      if (res.failures?.length) {
        const failed = res.failures;
        pushErrorNotice({
          severity: "modal", title: "部分拖入项目未能写入游戏库",
          guidance: `已新增 ${newCount} 部、已有 ${existingCount} 部，以下 ${failed.length} 项失败。请按路径检查文件或游戏库写入权限，再仅重试失败项。`,
          details: failed.map((f) => `${f.path}：${f.reason}`).join("\n"),
          actions: [{ label: "仅重试失败项", variant: "primary", run: () => processDroppedPaths(failed.map((f) => f.path)) }]
        });
        return;
      }
      if (newCount > 0 || existingCount > 0) {
        showToast(
          hasReviewOrIso
            ? `拖放处理完成：新增 ${newCount} 部，已有 ${existingCount} 部；另有待确认或 ISO 项目请在导入列表中确认`
            : `拖放处理完成：新增 ${newCount} 部，已有 ${existingCount} 部`
        );
        return;
      }
      const scannedCount = res.scanResult?.scannedFiles ?? 0;
      if (hasReviewOrIso) {
        showToast("已扫描拖入路径，请在导入列表中确认候选或挂载结果");
        return;
      }
      pushErrorNotice({
        id: "drop-empty-result",
        title: "拖入路径未导入新游戏",
        guidance:
          scannedCount > 0
            ? `共扫描了 ${scannedCount} 个文件，未识别出可直接导入的新游戏程序（或已在书库中）。`
            : "未从拖入的路径中识别到有效游戏文件或目录。",
        steps: [
          "确认拖入的是包含游戏 .exe / .lnk / .bat / .iso 的文件夹或启动文件",
          "若目录层级较深，可在「导入游戏 → 批量扫描目录」中调整扫描深度"
        ],
        actions: [
          { label: "手动选择启动文件", variant: "primary", run: pickSingleFileAndImport },
          {
            label: "打开导入菜单",
            variant: "secondary",
            run: () => useUiStore.getState().setIsImportMenuOpen(true)
          }
        ]
      });
    } catch (error) {
      pushErrorNotice({
        title: "拖放导入失败",
        guidance: "请确认拖入的文件夹、可执行文件或 ISO 路径可读取。",
        details: normalizeApiError(error).message,
        actions: [
          { label: "重试拖放导入", variant: "primary", run: () => processDroppedPaths(paths) },
          { label: "手动选择启动文件", variant: "secondary", run: pickSingleFileAndImport }
        ]
      });
    }
  };
  const processDroppedPathsRef = useRef(processDroppedPaths);
  processDroppedPathsRef.current = processDroppedPaths;

  const routeDroppedPaths = (paths: string[]) => {
    if (!paths.length) return;
    const ui = useUiStore.getState();
    if (ui.isCoverPickerOpen) {
      window.dispatchEvent(new CustomEvent("gal:native-image-drop", { detail: { target: "cover-picker", paths } }));
      return;
    }
    if (ui.editingGameId) {
      window.dispatchEvent(new CustomEvent("gal:native-image-drop", { detail: { target: "game-editor", paths } }));
      return;
    }
    void processDroppedPathsRef.current(paths);
  };
  const routeDroppedPathsRef = useRef(routeDroppedPaths);
  routeDroppedPathsRef.current = routeDroppedPaths;
  const [prefsHydrated, setPrefsHydrated] = useState(false);
  const lastSavedScopeRef = useRef<{ scope: string; bookshelfId: string }>({
    scope: "all",
    bookshelfId: ""
  });
  const hasAutoCheckedUpdateRef = useRef(false);

  useEffect(() => {
    const api = getLauncherApi();
    const bus = getLauncherEventBus();

    const loadInitial = async () => {
      try {
        const snapshot = await hydrate(api);
        const { recoveredSessions } = snapshot;
        if (recoveredSessions.length > 0) {
          setRecoveredNotices(recoveredSessions);
          showToast(
            `检测到上次会话中断，保留已确认的游玩时长，未确认的时间未自动补记：${recoveredSessions
              .map((item) => item.title || "未命名")
              .join("、")}`
          );
        }
        if (!snapshot.blocked && useLibraryStore.getState().games.length === 0 && typeof api.backup?.detectLegacyV3Library === "function") {
          void api.backup
            .detectLegacyV3Library()
            .then((detected) => {
              if (detected?.found) setLegacyDetection(detected);
            })
            .catch(() => {});
        }
      } catch (error) {
        const normalized = normalizeApiError(error, "游戏库读取失败");
        pushErrorNotice({
          id: "library-load-failed",
          code: normalized.code,
          title: "游戏库读取失败",
          guidance: "原有文件没有被本次读取操作修改。点击“重新读取游戏库”再试一次。",
          details: normalized.message,
          actionLabel: "重新读取游戏库",
          onRecover: () => loadInitial()
        });
      }

      void api.window
        .getMachinePreferences()
        .then((prefs) => {
          if (prefs.themeId) setActiveTheme(prefs.themeId);
          if (prefs.displayLanguage) setDisplayTitlePreference(prefs.displayLanguage);
          if (typeof prefs.startFullscreen === "boolean") setStartFullscreen(prefs.startFullscreen);
          if (prefs.privacy) setPrivacy(prefs.privacy);
          if (prefs.update) setUpdateSettings(prefs.update);
          const loadedScope = prefs.collectionScope || "all";
          const loadedShelf = loadedScope === "shelf" ? (prefs.collectionBookshelfId || "") : "";
          lastSavedScopeRef.current = { scope: loadedScope, bookshelfId: loadedShelf };
          if (prefs.collectionScope) {
            selectCollectionScope(prefs.collectionScope, prefs.collectionBookshelfId);
          }
          setPrefsHydrated(true);
        })
        .catch((error) => {
          setPrefsHydrated(true);
          pushErrorNotice({
            id: "machine-prefs",
            severity: "banner",
            title: "界面偏好未能读取",
            guidance: "当前使用默认界面外观，不影响游戏库数据。",
            details: normalizeApiError(error).message,
            actionLabel: "重试读取",
            onRecover: () => loadInitial()
          });
        });

      void api.metadata
        .getMetadataQueue()
        .then(({ summary, tasks }) => {
          setMetadataQueueError(null);
          if (
            summary.total > 0 ||
            summary.processing > 0 ||
            summary.pending > 0 ||
            summary.review > 0 ||
            summary.unmatched > 0 ||
            summary.failed > 0 ||
            tasks.length > 0
          ) {
            setMetadataQueueSnapshot(summary, tasks);
          }
        })
        .catch((error) => {
          setMetadataQueueError(normalizeApiError(error, "读取后台资料匹配队列失败").message);
        });

      void api.window
        .isFullscreen()
        .then(setIsFullscreen)
        .catch((error) => {
          console.warn("[window] isFullscreen failed", normalizeApiError(error).message);
        });

      if (typeof api.window.getAppVersion === "function") {
        void api.window
          .getAppVersion()
          .then((ver) => {
            if (ver) setAppVersion(ver);
          })
          .catch((error) => {
            console.debug("[updater] getAppVersion failed", normalizeApiError(error).message);
          });
      }
      if (typeof api.window.getPendingUpdate === "function") {
        void api.window
          .getPendingUpdate()
          .then((pending) => {
            if (pending) setPendingUpdate(pending);
          })
          .catch((error) => {
            console.debug("[updater] getPendingUpdate failed", normalizeApiError(error).message);
          });
      }

      void api.window.reportFirstPaint().catch((error) => {
        console.warn("[window] reportFirstPaint failed", normalizeApiError(error).message);
      });
    };

    void loadInitial();

    const unsubs = [
      bus.on("session:observed", (obs) => {
        applyObservation(obs);
        useUiStore.getState().dismissErrorNotice(`steam-observation-${obs.gameId}`);
        if (obs.state === "frozen") {
          const game = useLibraryStore.getState().gamesById[obs.gameId];
          const title = game?.title || obs.gameId;
          pushErrorNotice({
            id: `session-frozen-${obs.sessionId}`,
            severity: "banner",
            title: "检测到异常冻结的游戏会话",
            guidance: `「${title}」进程监测中断，计时已暂停${obs.reason ? `（${obs.reason}）` : ""}。若游戏已关闭，请强制结束该异常会话。`,
            actionLabel: api.session.forceEndSession ? "强制结束异常会话" : undefined,
            onRecover: api.session.forceEndSession
              ? async () => {
                  await api.session.forceEndSession!(obs.sessionId);
                  showToast(`已强制结束「${title}」的异常会话`);
                }
              : undefined
          });
        } else {
          useUiStore.getState().dismissErrorNotice(`session-frozen-${obs.sessionId}`);
        }
      }),
      bus.on("session:steamUnobserved", (payload) => {
        if (payload?.gameId) {
          showSteamUnobservedNotice(payload.gameId, payload.suggestedWorkingDirectory, payload.message);
        }
      }),
      bus.on("session:ended", (event) => {
        endSession(event);
        useUiStore.getState().dismissErrorNotice(scalingNoticeId(event.sessionId));
        useUiStore.getState().dismissErrorNotice(`session-frozen-${event.sessionId}`);
        useUiStore.getState().dismissErrorNotice(`session-snapshot-${event.sessionId}`);
        if (event.game) applyAuthoritativeGame(event.game);
      }),
      bus.on("session:recovered", (sessions) => {
        if (sessions.length > 0) {
          setRecoveredNotices(sessions);
          showToast(
            `已恢复 ${sessions.length} 条中断会话的已观测时长（未自动补记未观测时段）`
          );
          void hydrate(api).catch((error) => {
            console.warn("[session] hydrate after recovery failed", normalizeApiError(error).message);
          });
        }
      }),
      bus.on("session:recoveryFailed", (payload) => {
        pushErrorNotice({
          id: "session-recovery-failed",
          severity: "modal",
          title: payload?.journalDamaged ? "游玩会话日志损坏，未能自动恢复" : "异常中断会话恢复失败",
          guidance: payload?.journalDamaged
            ? "本地会话恢复日志已损坏，本次未自动补记中断时长，不影响已有游戏库数据。请在详情页核对游玩时长或手动修正。"
            : "未能自动恢复上次异常中断的游玩会话，请在详情页核对或手动修正游玩时长。",
          details: normalizeApiError(payload?.message || payload, "会话恢复失败").message
        });
      }),
      bus.on("session:snapshotWarning", (payload) => {
        const game = payload?.gameId ? useLibraryStore.getState().gamesById[payload.gameId] : null;
        pushErrorNotice({
          id: `session-snapshot-${payload?.sessionId || "warn"}`,
          severity: "banner",
          title: "游玩时长记录快照异常",
          guidance: game
            ? `「${game.title}」的实时时长快照未能正常写入，退出前请留意时长保存状态。`
            : "当前运行会话的时长快照未能正常写入，退出前请留意时长保存状态。",
          details: normalizeApiError(payload?.message || payload, "快照写入失败").message
        });
      }),
      bus.on("session:saveFailed", (failure) => {
        recordSaveFailure(failure);
        pushErrorNotice({
          id: `session-save-${failure.sessionId}`,
          title: "本次游玩时长尚未保存",
          guidance: "点击“重试保存”把已观测时长写入数据库。",
          details: failure.error,
          actionLabel: "重试保存",
          onRecover: async () => {
            await api.session.retrySessionSave(failure.sessionId);
          }
        });
      }),
      bus.on("library:installStatusBatch", (updates) => applyInstallStatusBatch(updates)),
      bus.on("metadata:progress", (progress) => {
        updateMetadataProgress(progress);
        if (progress.game) {
          applyAuthoritativeGame(progress.game);
        } else if (
          progress.task?.status === "auto-completed" &&
          progress.task.result?.kind === "apply" &&
          progress.task.gameId
        ) {
          const existing = useLibraryStore.getState().gamesById[progress.task.gameId];
          if (existing) {
            applyAuthoritativeGame({ ...existing, ...progress.task.result.metadata });
          }
        }
        const task = progress.task;
        if (
          task?.gameId &&
          (task.status === "unmatched" || task.status === "failed" || task.status === "review") &&
          useTaskStore.getState().consumeSingleImportMetadata(task.gameId)
        ) {
          const game = progress.game ?? useLibraryStore.getState().gamesById[task.gameId];
          const title = game?.title || task.gameId;
          const message =
            task.status === "unmatched"
              ? `未能自动匹配到《${title}》的资料。可修改标题关键词、粘贴 VNDB/Bangumi/月幕/Steam/DLsite 链接或 ID，或手动填写资料。`
              : task.status === "failed"
                ? `《${title}》自动匹配资料失败：${task.error?.message || "资料源请求失败，请检查网络或代理设置"}`
                : `找到多条与《${title}》相近的候选资料，未自动覆盖本地数据，请手动确认。`;
          useUiStore.getState().openMetadataPicker(task.gameId, task.status === "review", {
            reason: task.status,
            message
          });
        }
      }),
      bus.on("metadata:queueError", (payload) => {
        setMetadataQueueError(normalizeApiError(payload?.message || payload, "后台资料匹配队列异常").message);
      }),
      bus.on("metadata:searchDiagnostics", (diag) => setSearchDiagnostics(diag)),
      bus.on("cover:searchDiagnostics", (diag) => setSearchDiagnostics(diag)),
      bus.on("backup:autoFailed", (payload) => {
        const game = payload?.gameId ? useLibraryStore.getState().gamesById[payload.gameId] : null;
        pushErrorNotice({
          id: `auto-backup-${payload?.gameId || "err"}`,
          severity: "banner",
          title: "退出游戏自动备份存档失败",
          guidance: game
            ? `「${game.title}」退出后未能自动备份存档，请检查存档路径或目录权限。`
            : "游戏退出后未能自动备份存档，请检查存档路径或目录权限。",
          details: normalizeApiError(payload?.message || payload, "自动备份失败").message,
          actionLabel: payload?.gameId ? "打开作品详情" : undefined,
          onRecover: payload?.gameId
            ? () => {
                useFilterStore.getState().setSelectedId(payload.gameId);
                useUiStore.getState().setIsInfoOpen(true);
              }
            : undefined
        });
      }),
      bus.on("backup:autoSyncFailed", (payload) => {
        const game = payload?.gameId ? useLibraryStore.getState().gamesById[payload.gameId] : null;
        pushErrorNotice({
          id: `auto-sync-${payload?.gameId || "err"}`,
          severity: "banner",
          title: "存档自动云同步失败",
          guidance: game
            ? `「${game.title}」的本地存档已备份，但自动同步到云端失败。`
            : "本地存档已备份，但自动同步到云端失败。",
          details: normalizeApiError(payload?.message || payload, "自动云同步失败").message,
          actionLabel: "检查云同步设置",
          onRecover: () => {
            useUiStore.getState().setIsThemeOpen(true, "data");
          }
        });
      }),
      bus.on("import:scanProgress", (progress) => updateBulkScanProgress(progress)),
      bus.on("session:scalingFailed", showScalingFailure),
      bus.on("enhancement:progress", (progress) => updateEnhancementProgress(progress)),
      bus.on("window:fullscreenChanged", (next) => setIsFullscreen(next)),
      bus.on("iso:releasePending", (payload) => {
        if (!payload?.leaseId) return;
        pushErrorNotice({
          id: `iso-release-${payload.leaseId}`,
          severity: "banner",
          title: "虚拟光驱尚未卸载",
          guidance: "ISO 镜像可能仍被文件管理器、安装程序或游戏占用，请关闭占用后点击重试卸载。",
          details: normalizeApiError(payload.error || "虚拟光驱仍被占用").message,
          actionLabel: "重试卸载虚拟光驱",
          onRecover: async () => {
            const rel = await api.integration.releaseIso(payload.leaseId);
            if (!rel.released) {
              throw new Error(rel.error || rel.reason || "虚拟光驱仍被占用");
            }
            showToast("已卸载虚拟光驱");
          }
        });
      }),
      bus.on("updater:progress", (progress) => setUpdateProgress(progress)),
      bus.onNativeFileDrop((drop) => {
        routeDroppedPathsRef.current(drop.paths);
      })
    ];

    const onKeyDown = (event: KeyboardEvent) => {
      if ((event.ctrlKey || event.metaKey) && event.shiftKey && !event.altKey && event.key.toLowerCase() === "p") {
        if (event.isComposing || event.keyCode === 229) return;
        event.preventDefault();
        const nextBoss = useUiStore.getState().toggleBossPrivacy();
        showToast(nextBoss ? "已开启一键隐私模糊（Ctrl+Shift+P 恢复）" : "已退出一键隐私模糊");
        return;
      }
      if ((event.ctrlKey || event.metaKey) && !event.altKey && event.key.toLowerCase() === "k") {
        if (event.isComposing || event.keyCode === 229) return;
        event.preventDefault();
        useUiStore.getState().toggleCommandPalette();
        return;
      }
      if (event.key === "F11") {
        event.preventDefault();
        void api.window.toggleFullscreen().then(setIsFullscreen).catch((error) => {
          pushErrorNotice({
            title: "全屏切换失败",
            guidance: "请重试或使用系统窗口按钮。",
            details: normalizeApiError(error).message,
            actionLabel: "重试",
            onRecover: async () => {
              setIsFullscreen(await api.window.toggleFullscreen());
            }
          });
        });
      } else if (event.key === "Escape") {
        if (event.defaultPrevented) return;
        if (closeTopOverlay()) event.preventDefault();
      } else if (event.key === "/" && !event.ctrlKey && !event.metaKey && !event.altKey) {
        const target = event.target as HTMLElement | null;
        const isEditable = Boolean(
          target &&
            (target.tagName === "INPUT" ||
              target.tagName === "TEXTAREA" ||
              target.tagName === "SELECT" ||
              target.isContentEditable)
        );
        if (isEditable) return;
        const ui = useUiStore.getState();
        if (
          ui.errorNotices.some((item) => (item.severity ?? "modal") === "modal") ||
          ui.editingGameId ||
          ui.metadataPickerGameId ||
          ui.isCoverPickerOpen ||
          ui.isImportMenuOpen ||
          ui.isSteamImportOpen ||
          ui.isCommandPaletteOpen ||
          ui.isStatsOpen ||
          ui.isDiscoverOpen ||
          ui.isUpdateModalOpen ||
          ui.isThemeOpen ||
          ui.isTrashOpen
        ) {
          return;
        }
        const searchEl = ui.isCategoriesOpen
          ? document.querySelector<HTMLInputElement>('.category-controls input[data-search-input="true"]')
          : document.querySelector<HTMLInputElement>('input[data-search-input="true"]');
        if (searchEl) {
          event.preventDefault();
          searchEl.focus();
          searchEl.select();
        }
      }
    };
    window.addEventListener("keydown", onKeyDown);

    return () => {
      window.removeEventListener("keydown", onKeyDown);
      for (const unsub of unsubs) unsub();
      useUiStore.getState().clearToast();
    };
  }, [
    applyAuthoritativeGame,
    applyInstallStatusBatch,
    applyObservation,
    closeTopOverlay,
    endSession,
    hydrate,
    pushErrorNotice,
    recordSaveFailure,
    selectCollectionScope,
    setActiveTheme,
    setAppVersion,
    setDisplayTitlePreference,
    setIsFullscreen,
    setPendingUpdate,
    setRecoveredNotices,
    setStartFullscreen,
    setUpdateProgress,
    setUpdateSettings,
    showToast,
    setMetadataQueueError,
    setMetadataQueueSnapshot,
    setSearchDiagnostics,
    updateBulkScanProgress,
    updateEnhancementProgress,
    updateMetadataProgress
  ]);

  useEffect(() => {
    if (!prefsHydrated || hasAutoCheckedUpdateRef.current) return;
    if (updateSettings.autoCheck === false) return;
    const checkFn = getLauncherApi().window.checkForUpdates;
    if (typeof checkFn !== "function") return;

    let cancelled = false;
    const timer = setTimeout(() => {
      if (cancelled || hasAutoCheckedUpdateRef.current) return;
      hasAutoCheckedUpdateRef.current = true;
      void checkFn(false)
        .then((info) => {
          if (cancelled) return;
          if (info?.updateAvailable) {
            setLatestRelease(info);
          }
        })
        .catch((error) => {
          console.debug("[updater] silent startup check skipped", normalizeApiError(error).message);
        });
    }, 4000);

    return () => {
      cancelled = true;
      clearTimeout(timer);
    };
  }, [prefsHydrated, updateSettings.autoCheck, setLatestRelease]);

  useEffect(() => {
    if (!prefsHydrated) return;
    const normalizedShelf = collectionScope === "shelf" ? collectionBookshelfId : "";
    if (
      lastSavedScopeRef.current.scope === collectionScope &&
      lastSavedScopeRef.current.bookshelfId === normalizedShelf
    ) {
      return;
    }
    lastSavedScopeRef.current = { scope: collectionScope, bookshelfId: normalizedShelf };
    const persistScope = async () => {
      try {
        await getLauncherApi().window.setMachinePreferences({
          collectionScope,
          collectionBookshelfId: normalizedShelf
        });
      } catch (error) {
        pushErrorNotice({
          id: "machine-prefs-scope",
          severity: "banner",
          title: "分类视角偏好未能保存",
          guidance: "本次切换已生效，但未能写入本地配置；重启后可能恢复原视角。",
          details: normalizeApiError(error).message,
          actionLabel: "重试保存",
          onRecover: persistScope
        });
      }
    };
    void persistScope();
  }, [prefsHydrated, collectionScope, collectionBookshelfId, pushErrorNotice]);

  return (
    <ThemeHost
      onExternalFileDrop={(files) => {
        const paths = Array.from(files)
          .map((file) => {
            const filePath = (file as File & { path?: unknown }).path;
            return typeof filePath === "string" && filePath.trim() ? filePath.trim() : "";
          })
          .filter(Boolean);
        if (paths.length > 0) routeDroppedPaths(paths);
      }}
    >
      <DetailSheet />
      <GameEditorModal />
      <MetadataCandidateModal />
      <CoverPickerModal />
      <BulkImportManager />
      <SteamImportModal />
      <CategoriesOverlay />
      <ContextMenu />
      <SettingsModal />
      <PlayStatsModal />
      <DiscoverModal />
      <CommandPalette />
      <TrashModal />
      <UpdateModal />
      <MetadataQueueBanner />
      <GamepadAndImmersiveControls />
      <FaultRecoveryModal />

      {(bossPrivacyActive || privacy.nsfwMode !== "off") && (
        <button
          type="button"
          className={`privacy-shield-pill ${bossPrivacyActive ? "boss-active" : ""}`}
          onClick={() => {
            if (bossPrivacyActive) {
              toggleBossPrivacy();
              showToast("已退出一键隐私模糊");
            } else {
              setIsThemeOpen(true, "appearance");
            }
          }}
          title="R18 隐私防护已启用（Ctrl+Shift+P 一键全库模糊）"
        >
          <Shield size={14} aria-hidden="true" />
          <span>
            {bossPrivacyActive
              ? "老板键模糊中 · 点此恢复"
              : resolveEffectiveNsfwMode(privacy, false) === "hide-r18"
                ? "已隐藏 R18"
                : resolveEffectiveNsfwMode(privacy, false) === "blur-all"
                  ? "全库模糊中"
                  : "R18 模糊防护中"}
          </span>
        </button>
      )}

      {blocked && (
        <div className="library-blocked" role="alertdialog" aria-labelledby="library-blocked-title">
          {blocked.code === "FUTURE_VERSION" ? (
            <>
              <h2 id="library-blocked-title">需要新版启动器</h2>
              <p>{blocked.message}</p>
              <p>请关闭此版本并使用较新的 Gal Launcher 打开原书库。</p>
            </>
          ) : (<>
          <h2 id="library-blocked-title">游戏库无法读取</h2>
          <p>启动器暂时无法读取保存的游戏记录，已停止自动保存，避免覆盖原文件。</p>
          <details>
            <summary>查看详细信息</summary>
            <pre>{blocked.message}</pre>
          </details>
          {blocked.path && <p className="library-blocked-path">文件位置：{blocked.path}</p>}
          <p className="library-blocked-hint">
            如果有以前导出的备份，请点击“从备份恢复”；如果刚刚恢复了磁盘连接，请点击“重新读取游戏库”。不要删除游戏库文件。
          </p>
          <div className="library-blocked-actions">
            <button
              className="play-button"
              onClick={() => {
                void runPortableImportWithFeedback();
              }}
            >
              从备份恢复
            </button>
            <button
              className="soft-button"
              onClick={() => {
                void runLegacyImportWithFeedback();
              }}
            >
              从旧版书库导入
            </button>
            <button
              className="soft-button"
              onClick={() => {
                void hydrate().catch((error) => {
                  pushErrorNotice({
                    id: "blocked-reload-failed",
                    title: "重新读取游戏库失败",
                    guidance: "请检查游戏库文件权限或先从备份恢复。",
                    details: normalizeApiError(error).message
                  });
                });
              }}
            >
              重新读取游戏库
            </button>
          </div>
          </>)}
          <SupportExport />
        </div>
      )}

      {!blocked &&
        (bannerNotices.length > 0 ||
          toastNotice ||
          (gamesCount === 0 && Boolean(legacyDetection?.found) && !legacyPromptDismissed)) && (
        <div className="floating-feedback-stack">
          {(bannerNotices.length > 0 || (gamesCount === 0 && Boolean(legacyDetection?.found) && !legacyPromptDismissed)) && (
            <div className="recovery-notices" aria-live="polite">
              {gamesCount === 0 && legacyDetection?.found && !legacyPromptDismissed && (
                <section className="recovery-notice" aria-label="旧版书库迁移提醒">
                  <div>
                    <strong>检测到旧版 Gal Launcher 书库</strong>
                    <p>
                      发现 {legacyDetection.gameCount ?? 0} 款作品、{legacyDetection.bookshelfCount ?? 0} 个书架，可一键只读迁移到 v2（不会修改原旧版文件）。
                    </p>
                  </div>
                  <div className="recovery-notice-actions">
                    <button
                      type="button"
                      className="play-button"
                      onClick={() => {
                        void runLegacyImportWithFeedback(legacyDetection.gamesFilePath).then((res) => {
                          if (res) setLegacyPromptDismissed(true);
                        });
                      }}
                    >
                      一键迁移旧版书库
                    </button>
                    <button
                      type="button"
                      className="soft-button"
                      onClick={() => {
                        void runLegacyImportWithFeedback().then((res) => {
                          if (res) setLegacyPromptDismissed(true);
                        });
                      }}
                    >
                      选择其他旧版文件
                    </button>
                    <button
                      type="button"
                      className="icon-button"
                      aria-label="忽略旧版书库迁移提醒"
                      onClick={() => setLegacyPromptDismissed(true)}
                    >
                      <X size={16} />
                    </button>
                  </div>
                </section>
              )}
              {bannerNotices.map((notice) => (
                <section key={notice.id} className="recovery-notice" role="alert">
                  <div>
                    <strong>{notice.title}</strong>
                    <p>{notice.guidance}</p>
                    {notice.details && (
                      <details>
                        <summary>查看详情</summary>
                        <pre>{notice.details}</pre>
                      </details>
                    )}
                  </div>
                  <div className="recovery-notice-actions">
                    {notice.onRecover && (
                      <button
                        type="button"
                        className="play-button"
                        disabled={recoveryBusy}
                        onClick={() => void runRecoveryAction(notice.id, "primary")}
                      >
                        {notice.actionLabel || "重试"}
                      </button>
                    )}
                    {notice.onSecondary && (
                      <button
                        type="button"
                        className="soft-button"
                        disabled={recoveryBusy}
                        onClick={() => void runRecoveryAction(notice.id, "secondary")}
                      >
                        {notice.secondaryLabel || "其他操作"}
                      </button>
                    )}
                    <button
                      type="button"
                      className="icon-button"
                      aria-label="关闭提示"
                      onClick={() => dismissErrorNotice(notice.id)}
                    >
                      <X size={16} />
                    </button>
                  </div>
                </section>
              ))}
            </div>
          )}

          {toastNotice && (
            <button
              type="button"
              className="toast"
              onClick={clearToast}
              onMouseEnter={pauseToast}
              onMouseLeave={resumeToast}
              onFocus={pauseToast}
              onBlur={resumeToast}
              title="点击关闭提示（悬停暂停自动关闭）"
            >
              <span role="status" aria-live="polite">
                {toastNotice}
              </span>
              <X size={16} aria-hidden="true" />
            </button>
          )}
        </div>
      )}
    </ThemeHost>
  );
}

export default App;
