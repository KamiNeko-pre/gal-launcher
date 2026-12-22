import { useEffect, useState } from "react";
import { Plus, X } from "lucide-react";
import { getLauncherApi, normalizeApiError } from "../../api/client";
import { classifyFault } from "../../components/faultDiagnostics";
import {
  buildBulkImportPayload,
  bulkPathKey,
  DEFAULT_SCAN_DEPTH,
  findExistingGameForGroup,
  gameHasLaunchPath,
  groupLaunchCandidates,
  increasedLaunchScanOptions,
  SCAN_DEPTH_PRESETS
} from "../../domain/bulkImport";
import type { IsoMountResult, LaunchCandidate, LaunchScanOptions, PickedLaunchFile } from "../../domain/types";
import { useFilterStore } from "../../stores/filterStore";
import { useLibraryStore } from "../../stores/libraryStore";
import { useTaskStore } from "../../stores/taskStore";
import { useUiStore } from "../../stores/uiStore";
import { BulkLaunchCandidateRow } from "./BulkLaunchCandidateRow";
import { mergeScanRetry, scanIssueHint } from "./scanRecovery";
import { RootRebindModal } from "./RootRebindModal";
import { ImportMethodModal } from "./ImportMethodModal";
import { IsoReviewModal } from "./IsoReviewModal";

export function BulkImportManager() {
  const isImportMenuOpen = useUiStore((s) => s.isImportMenuOpen);
  const setIsImportMenuOpen = useUiStore((s) => s.setIsImportMenuOpen);
  const setIsSteamImportOpen = useUiStore((s) => s.setIsSteamImportOpen);
  const openMetadataPicker = useUiStore((s) => s.openMetadataPicker);
  const pushErrorNotice = useUiStore((s) => s.pushErrorNotice);
  const showToast = useUiStore((s) => s.showToast);

  const setSelectedId = useFilterStore((s) => s.setSelectedId);

  const games = useLibraryStore((s) => s.games);
  const bookshelves = useLibraryStore((s) => s.bookshelves);
  const applyAuthoritativeGame = useLibraryStore((s) => s.applyAuthoritativeGame);
  const patchGame = useLibraryStore((s) => s.patchGame);
  const createBookshelf = useLibraryStore((s) => s.createBookshelf);
  const assignBookshelves = useLibraryStore((s) => s.assignBookshelves);

  const bulkScan = useTaskStore((s) => s.bulkScan);
  const startBulkScan = useTaskStore((s) => s.startBulkScan);
  const finishBulkScan = useTaskStore((s) => s.finishBulkScan);
  const failBulkScan = useTaskStore((s) => s.failBulkScan);
  const clearBulkScan = useTaskStore((s) => s.clearBulkScan);
  const metadataQueue = useTaskStore((s) => s.metadataQueue);

  const [selectedPaths, setSelectedPaths] = useState<string[]>([]);
  const [mergedGroups, setMergedGroups] = useState<string[][]>([]);
  const [mergeChecked, setMergeChecked] = useState<string[]>([]);
  const [splitGroupIds, setSplitGroupIds] = useState<string[]>([]);
  const [targetShelfIds, setTargetShelfIds] = useState<string[]>([]);
  const [creatingShelf, setCreatingShelf] = useState(false);
  const [newShelfName, setNewShelfName] = useState("");
  const [creatingWishlist, setCreatingWishlist] = useState(false);
  const [isoMount, setIsoMount] = useState<IsoMountResult | null>(null);
  const [isoPurpose, setIsoPurpose] = useState<IsoMountResult["purpose"]>("game");
  const [isoEntryKey, setIsoEntryKey] = useState("");
  const [importing, setImporting] = useState(false);
  const [rebindOpen, setRebindOpen] = useState(false);
  const [cancellingScan, setCancellingScan] = useState(false);
  const [scanDepth, setScanDepth] = useState<number>(DEFAULT_SCAN_DEPTH);

  const scanResult = bulkScan.result;
  const retryRoots = scanResult?.rootPaths?.length ? scanResult.rootPaths : scanResult?.rootPath;
  const candidates = scanResult?.candidates ?? [];
  const items = scanResult?.items ?? [];
  const groups = groupLaunchCandidates(candidates, mergedGroups);
  const reviewTasks = Object.values(metadataQueue.tasksById).filter((t) => t.status === "review");
  const unmatchedTasks = Object.values(metadataQueue.tasksById).filter((t) => t.status === "unmatched");
  const failedTasks = Object.values(metadataQueue.tasksById).filter((t) => t.status === "failed");

  async function enqueueImportedMetadata(gameIds: string[], trackSingle = false) {
    if (!gameIds.length) return;
    if (trackSingle && gameIds.length === 1) {
      useTaskStore.getState().trackSingleImportMetadata(gameIds[0]);
    }
    try {
      await getLauncherApi().metadata.enqueueMetadata(gameIds);
    } catch (err) {
      const normalized = normalizeApiError(err, "加入后台资料匹配队列失败");
      const diagnosis = classifyFault({ error: err, message: normalized.message, scope: "metadata" });
      pushErrorNotice({
        severity: "modal",
        code: normalized.code,
        title: "加入后台资料匹配队列失败",
        guidance: `游戏已成功导入，但自动资料匹配未能入队。${diagnosis.summary}`,
        steps: diagnosis.steps,
        details: normalized.message,
        actions: [
          { label: "重试资料匹配", variant: "primary", run: () => enqueueImportedMetadata(gameIds, trackSingle) }
        ]
      });
    }
  }

  async function handlePickSingleFile(defaultPath?: string) {
    setIsImportMenuOpen(false);
    try {
      const picked = await getLauncherApi().import.pickLaunchFile(defaultPath);
      if (!picked) return;
      const imported = await getLauncherApi().import.importGames([picked]);
      for (const game of imported) applyAuthoritativeGame(game);
      if (imported.length > 0) {
        setSelectedId(imported[0].id);
        showToast(`已导入《${imported[0].title}》`);
        void enqueueImportedMetadata(imported.map((g) => g.id), imported.length === 1);
      } else {
        pushErrorNotice({
          severity: "modal",
          title: "未能导入所选启动文件",
          guidance: "所选文件可能已无效或未能创建游戏条目，请重新确认文件后重试。",
          actions: [{ label: "重新选择启动文件", variant: "primary", run: () => handlePickSingleFile(defaultPath) }]
        });
      }
    } catch (error) {
      const normalized = normalizeApiError(error, "导入启动文件失败");
      const diagnosis = classifyFault({
        error,
        code: normalized.code,
        kind: normalized.kind,
        message: normalized.message,
        scope: "import",
        targetPath: normalized.path || defaultPath
      });
      pushErrorNotice({
        severity: "modal",
        code: normalized.code,
        kind: normalized.kind,
        targetPath: normalized.path || defaultPath,
        diagnosticContext: "import.single",
        title: "导入启动文件失败",
        guidance: `请确认选择了有效的 EXE/BAT/CMD/LNK 文件。${diagnosis.summary}`,
        details: normalized.message,
        actions: [{ label: "重新选择启动文件", variant: "primary", run: () => handlePickSingleFile(defaultPath) }]
      });
    }
  }

  async function handleCreateWishlistGame(rawTitle: string, searchAfterCreate: boolean) {
    const title = rawTitle.trim();
    if (!title || creatingWishlist) return;
    setCreatingWishlist(true);
    let createdId = "";
    try {
      const imported = await getLauncherApi().import.importGames([
        {
          title,
          executablePath: "",
          installPath: "",
          workingDirectory: ""
        }
      ]);
      const created = imported[0];
      if (!created) {
        pushErrorNotice({
          severity: "modal",
          title: "添加想玩作品失败",
          guidance: "后端未返回已创建的想玩作品记录，请检查标题或数据库写入状态后重试。",
          actions: [{ label: "重试添加", variant: "primary", run: () => handleCreateWishlistGame(rawTitle, searchAfterCreate) }]
        });
        return;
      }
      createdId = created.id;
      applyAuthoritativeGame(created);
      const updated = await patchGame(created.id, { mode: "system", status: "想玩" });
      setSelectedId(updated.id);
      setIsImportMenuOpen(false);
      if (searchAfterCreate) {
        openMetadataPicker(updated.id, false);
      } else {
        showToast(`已将《${updated.title}》加入想玩清单（绑定启动文件后自动转入游戏库）`);
      }
    } catch (error) {
      pushErrorNotice({
        severity: "modal",
        title: createdId ? "更新想玩状态失败" : "添加想玩作品失败",
        guidance: createdId
          ? "作品条目已创建，请勿重复新建；点击重试仅更新「想玩」状态。"
          : "请检查作品标题或数据库写入状态后重试。",
        details: normalizeApiError(error).message,
        actions: createdId
          ? [
              {
                label: "重试设置想玩状态",
                variant: "primary",
                run: async () => {
                  const updated = await patchGame(createdId, { mode: "system", status: "想玩" });
                  setSelectedId(updated.id);
                  setIsImportMenuOpen(false);
                  if (searchAfterCreate) openMetadataPicker(updated.id, false);
                  else showToast(`已将《${updated.title}》加入想玩清单（绑定启动文件后自动转入游戏库）`);
                }
              }
            ]
          : [{ label: "重试添加", variant: "primary", run: () => handleCreateWishlistGame(rawTitle, searchAfterCreate) }]
      });
    } finally {
      setCreatingWishlist(false);
    }
  }

  async function runFolderScan(rootPath?: string | string[], options?: LaunchScanOptions) {
    setIsImportMenuOpen(false);
    const roots = Array.isArray(rootPath) ? rootPath : undefined;
    let targetFolder = Array.isArray(rootPath) ? rootPath[0] : rootPath;
    try {
      targetFolder = targetFolder || (await getLauncherApi().import.pickFolder()) || undefined;
      if (!targetFolder) return;
      startBulkScan(roots?.join("; ") || targetFolder);
      const res = roots && roots.length > 1
        ? await getLauncherApi().import.scanLaunchRoots(roots, options)
        : await getLauncherApi().import.scanLaunchCandidates(targetFolder, options);
      const previous = rootPath ? scanResult : null;
      const merged = previous ? mergeScanRetry(previous, res, roots?.length ? roots : [targetFolder]) : res;
      finishBulkScan(merged);
      const defaults = groupLaunchCandidates(res.candidates)
        .map((g) => {
          const rec = g.candidates.find((c) => c.recommended && !c.needsReview);
          if (!rec) return undefined;
          const existingGame = findExistingGameForGroup(games, g.candidates);
          return existingGame ? undefined : rec.executablePath;
        })
        .filter((p): p is string => Boolean(p));
      if (previous) {
        const available = new Set(merged.candidates.map((c) => bulkPathKey(c.executablePath)));
        const old = new Set(previous.candidates.map((c) => bulkPathKey(c.executablePath)));
        // Even the absence of a check is a decision: don't silently select a new executable in a previously reviewed group.
        const newGroupDefaults = new Set(groupLaunchCandidates(merged.candidates, mergedGroups)
          .filter((g) => g.candidates.every((c) => !old.has(bulkPathKey(c.executablePath))))
          .flatMap((g) => g.candidates.map((c) => bulkPathKey(c.executablePath))));
        setSelectedPaths((cur) => [...cur.filter((p) => available.has(bulkPathKey(p))), ...defaults.filter((p) => newGroupDefaults.has(bulkPathKey(p)))]);
      } else {
        setSelectedPaths(defaults);
        setMergedGroups([]);
        setMergeChecked([]);
        setSplitGroupIds([]);
      }
      if (res.cancelled) {
        showToast(
          res.candidates.length > 0 || res.items.length > 0
            ? `已取消扫描，已保留已发现的 ${res.candidates.length} 个候选启动项`
            : "已取消目录扫描"
        );
      }
    } catch (error) {
      if (rootPath && scanResult) finishBulkScan(scanResult);
      const normalized = normalizeApiError(error, "批量扫描失败");
      if (normalized.code === "CANCELLED" || /cancel/i.test(normalized.message)) {
        useTaskStore.setState((s) => ({
          bulkScan: { ...s.bulkScan, active: false, error: null }
        }));
        showToast("已取消目录扫描");
        return;
      }
      failBulkScan(normalized.message);
      const diagnosis = classifyFault({
        error,
        code: normalized.code,
        kind: normalized.kind,
        message: normalized.message,
        scope: "import",
        targetPath: normalized.path || targetFolder
      });
      pushErrorNotice({
        severity: "modal",
        code: normalized.code,
        kind: normalized.kind,
        targetPath: normalized.path || targetFolder,
        diagnosticContext: "import.scan",
        title: "批量扫描目录失败",
        guidance: `请确认目录可读后重试。${diagnosis.summary}`,
        details: normalized.message,
        actions: [
          { label: "重试扫描", variant: "primary", run: () => runFolderScan(roots || targetFolder, options) },
          { label: "手动选择单个启动文件", variant: "secondary", run: () => handlePickSingleFile(targetFolder) },
          { label: "换个目录", variant: "secondary", run: () => runFolderScan() }
        ]
      });
    }
  }

  async function handleCancelScan() {
    setCancellingScan(true);
    try {
      await getLauncherApi().import.cancelLaunchScan();
      showToast("已请求取消扫描（保留已发现的完成项）");
    } catch (error) {
      pushErrorNotice({
        severity: "modal",
        title: "取消扫描失败",
        guidance: "扫描进程可能正在收尾，可稍候重试。",
        details: normalizeApiError(error).message,
        actions: [{ label: "重试取消", variant: "primary", run: () => handleCancelScan() }]
      });
    } finally {
      setCancellingScan(false);
    }
  }

  async function mountIsoPath(isoPath: string) {
    try {
      const mount = await getLauncherApi().integration.mountIso(isoPath);
      setIsoMount(mount);
      setIsoPurpose(mount.purpose || "game");
      setIsoEntryKey("");
    } catch (error) {
      const normalized = normalizeApiError(error, "挂载 ISO 镜像失败");
      const diagnosis = classifyFault({
        error,
        code: normalized.code,
        kind: normalized.kind,
        message: normalized.message,
        scope: "import",
        targetPath: normalized.path || isoPath
      });
      pushErrorNotice({
        severity: "modal",
        code: normalized.code,
        kind: normalized.kind,
        targetPath: normalized.path || isoPath,
        diagnosticContext: "import.iso",
        title: "挂载 ISO 镜像失败",
        guidance: `请确认镜像文件完整且未被其他程序占用。${diagnosis.summary}`,
        details: normalized.message,
        actions: [
          { label: "重试挂载", variant: "primary", run: () => mountIsoPath(isoPath) },
          { label: "重选 ISO 文件", variant: "secondary", run: () => handlePickIso() }
        ]
      });
    }
  }

  async function handlePickIso(imagePathArg?: string) {
    setIsImportMenuOpen(false);
    try {
      const isoPath = imagePathArg || (await getLauncherApi().import.pickIsoFile());
      if (!isoPath) return;
      await mountIsoPath(isoPath);
    } catch (error) {
      pushErrorNotice({
        severity: "modal",
        title: "选择 ISO 镜像失败",
        guidance: "请确认镜像路径可访问后重试。",
        details: normalizeApiError(error).message,
        actions: [{ label: "重新选择 ISO", variant: "primary", run: () => handlePickIso() }]
      });
    }
  }

  async function releaseIsoWithFeedback(leaseId: string) {
    const rel = await getLauncherApi().integration.releaseIso(leaseId);
    if (!rel.released) {
      const reasonMsg = rel.error || rel.reason || "虚拟光驱暂未释放";
      pushErrorNotice({
        severity: "modal",
        title: "释放虚拟光驱租约失败",
        guidance: rel.retryScheduled
          ? "虚拟光驱当前被占用，后台已安排自动重试；你也可以关闭占用程序后立即重试卸载。"
          : "虚拟光驱可能仍被文件管理器或安装程序占用，请关闭后重试卸载。",
        details: reasonMsg,
        actions: [
          {
            label: "重试卸载虚拟光驱",
            variant: "primary",
            run: async () => {
              const retry = await getLauncherApi().integration.releaseIso(leaseId);
              if (!retry.released) {
                throw new Error(retry.error || retry.reason || "虚拟光驱仍被占用");
              }
              showToast("已卸载虚拟光驱");
            }
          }
        ]
      });
    }
  }

  async function closeIsoModal() {
    if (!isoMount) return;
    const leaseId = isoMount.leaseId;
    setIsoMount(null);
    try {
      await releaseIsoWithFeedback(leaseId);
    } catch (error) {
      pushErrorNotice({
        severity: "modal",
        title: "释放虚拟光驱租约失败",
        guidance: "如有游戏正在运行，退出后会自动重试释放；否则请关闭占用后重试。",
        details: normalizeApiError(error).message,
        actions: [
          {
            label: "重试卸载虚拟光驱",
            variant: "primary",
            run: async () => {
              await releaseIsoWithFeedback(leaseId);
            }
          }
        ]
      });
    }
  }

  async function handleCommitIso() {
    if (!isoMount) return;
    const fileName = isoMount.imagePath.split(/[\\/]/).pop()?.replace(/\.iso$/i, "") || "ISO 游戏";
    const sepIdx = isoEntryKey.indexOf(":");
    const volumeIndex = sepIdx > 0 ? Number(isoEntryKey.slice(0, sepIdx)) : undefined;
    const entryPath = sepIdx >= 0 ? isoEntryKey.slice(sepIdx + 1) : "";
    const selectedVolume =
      (Number.isFinite(volumeIndex)
        ? isoMount.volumes.find((v) => v.index === volumeIndex)
        : undefined) ?? isoMount.volumes[0];
    const volumeLabel = (selectedVolume?.label || isoMount.volumes[0]?.label || "").trim();
    const isoTitle = volumeLabel || fileName;

    const picked: PickedLaunchFile = {
      title: isoTitle,
      executablePath: "",
      installPath: isoMount.imagePath,
      workingDirectory: "",
      isoPath: isoMount.imagePath,
      isoInternalPath: entryPath || undefined,
      isoVolumeIndex: selectedVolume?.index,
      isoVolumeLabel: selectedVolume?.label,
      isoVolumeFileSystem: selectedVolume?.fileSystem,
      isoPurpose
    };
    setImporting(true);
    try {
      const imported = await getLauncherApi().import.importGames([picked]);
      if (imported.length === 0) {
        pushErrorNotice({
          severity: "modal",
          title: "未能保存 ISO 记录",
          guidance: "后端未返回已创建的 ISO 作品记录，原有游戏库未被修改，请重试或取消并卸载镜像。",
          actions: [
            { label: "重试保存", variant: "primary", run: () => handleCommitIso() },
            { label: "取消并卸载镜像", variant: "secondary", run: () => closeIsoModal() }
          ]
        });
        return;
      }
      for (const game of imported) applyAuthoritativeGame(game);
      setSelectedId(imported[0].id);
      await closeIsoModal();
      showToast(`已保存 ISO 记录：${isoTitle}`);
      void enqueueImportedMetadata(imported.map((g) => g.id), imported.length === 1);
    } catch (error) {
      pushErrorNotice({
        severity: "modal",
        title: "保存 ISO 记录失败",
        guidance: "原有游戏库未被破坏，请重试保存或取消并卸载镜像。",
        details: normalizeApiError(error).message,
        actions: [
          { label: "重试保存", variant: "primary", run: () => handleCommitIso() },
          { label: "取消并卸载镜像", variant: "secondary", run: () => closeIsoModal() }
        ]
      });
    } finally {
      setImporting(false);
    }
  }

  async function assignShelvesAfterImport(gameIds: string[], shelfIds: string[]) {
    try {
      await assignBookshelves(gameIds, shelfIds);
    } catch (err) {
      pushErrorNotice({
        severity: "modal",
        title: "作品已导入，但放入书架失败",
        guidance: "新导入的作品已保存到游戏库中，你可以点击重试将其放入所选书架。",
        details: normalizeApiError(err, "分配书架失败").message,
        actions: [
          { label: "重试放入书架", variant: "primary", run: () => assignShelvesAfterImport(gameIds, shelfIds) }
        ]
      });
    }
  }

  async function handleImportSelected() {
    const chosen = buildBulkImportPayload(groups, selectedPaths, splitGroupIds);
    if (!chosen.length) return;
    const existingIdsBefore = new Set(games.map((g) => g.id));
    setImporting(true);
    let newlyAddedIds: string[] = [];
    try {
      const api = getLauncherApi().import;
      const { games: imported, failures } = api.importGamesDetailed
        ? await api.importGamesDetailed(chosen)
        : { games: await api.importGames(chosen), failures: [] };
      const newIds = new Set<string>();
      for (const game of imported) {
        applyAuthoritativeGame(game);
        if (!existingIdsBefore.has(game.id)) newIds.add(game.id);
      }
      newlyAddedIds = [...newIds];
      const existing = imported.length - newIds.size;
      if (failures.length) {
        const remaining = failures.map((f) => chosen[f.index]?.executablePath).filter((p): p is string => !!p);
        setSelectedPaths(remaining);
        pushErrorNotice({
          severity: "modal", title: "所选启动项未全部导入",
          guidance: `新增 ${newIds.size} 部、已有 ${existing} 部、失败 ${failures.length} 项。成功项已保留；关掉提示后，只有失败项仍被勾选。`,
          details: failures.map((f) => `${f.path}：${f.reason}`).join("\n"),
          steps: ["按上面的具体路径检查文件是否可读、游戏库所在磁盘是否有写入权限和空间，然后点「导入已选择的项」。"]
        });
      } else if (!imported.length) {
        pushErrorNotice({ severity: "modal", title: "未能导入所选启动项", guidance: "请检查所选启动文件是否仍存在，然后重新扫描该目录。" });
      } else {
        clearBulkScan();
        showToast(`新增导入 ${newIds.size} 部，跳过已在库中 ${existing} 部`);
      }
    } catch (error) {
      const msg = normalizeApiError(error, "导入所选游戏失败").message;
      const diagnosis = classifyFault({ error, message: msg, scope: "import" });
      pushErrorNotice({
        severity: "modal",
        title: "导入所选游戏失败",
        guidance: `请检查路径权限后重试。${diagnosis.summary}`,
        steps: diagnosis.steps,
        details: msg,
        actions: [{ label: "重试导入", variant: "primary", run: () => handleImportSelected() }]
      });
      return;
    } finally {
      setImporting(false);
    }

    if (targetShelfIds.length > 0 && newlyAddedIds.length > 0) {
      void assignShelvesAfterImport(newlyAddedIds, targetShelfIds.slice());
    }
    if (newlyAddedIds.length > 0) {
      void enqueueImportedMetadata(newlyAddedIds);
    }
  }

  useEffect(() => {
    if (!scanResult && !isoMount) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.defaultPrevented || e.key !== "Escape") return;
      const hasModalNotice = useUiStore
        .getState()
        .errorNotices.some((n) => (n.severity ?? "modal") === "modal");
      if (hasModalNotice) return;
      e.preventDefault();
      e.stopPropagation();
      if (importing) return;
      if (isoMount) void closeIsoModal();
      else if (scanResult) clearBulkScan();
    };
    window.addEventListener("keydown", onKeyDown, true);
    return () => window.removeEventListener("keydown", onKeyDown, true);
  });

  async function handleCreateShelfInline() {
    const name = newShelfName.trim();
    if (!name) return;
    try {
      const created = await createBookshelf(name);
      setTargetShelfIds((cur) => (cur.includes(created.id) ? cur : [...cur, created.id]));
      setNewShelfName("");
      setCreatingShelf(false);
      showToast(`已创建书架「${created.name}」`);
    } catch (err) {
      pushErrorNotice({
        severity: "modal",
        title: "创建书架失败",
        guidance: "请更换不重复的名称后重试。",
        details: normalizeApiError(err).message,
        actions: [{ label: "重试创建", variant: "primary", run: () => handleCreateShelfInline() }]
      });
    }
  }

  function selectAllImportableGroups() {
    const next: string[] = [];
    for (const group of groups) {
      const existingGame = findExistingGameForGroup(games, group.candidates);
      if (existingGame) continue;
      const pick = group.candidates.find((c) => c.recommended && !c.needsReview) ?? (group.candidates.length === 1 ? group.candidates[0] : undefined);
      if (pick) next.push(pick.executablePath);
    }
    setSelectedPaths(next);
  }

  function toggleCandidate(candidate: LaunchCandidate, checked: boolean, groupCandidates: LaunchCandidate[], split: boolean) {
    const key = bulkPathKey(candidate.executablePath);
    if (!split && groupCandidates.length > 1) {
      const groupKeys = new Set(groupCandidates.map((c) => bulkPathKey(c.executablePath)));
      setSelectedPaths((cur) => [...cur.filter((p) => !groupKeys.has(bulkPathKey(p))), ...(checked ? [candidate.executablePath] : [])]);
    } else {
      setSelectedPaths((cur) =>
        checked ? [...cur.filter((p) => bulkPathKey(p) !== key), candidate.executablePath] : cur.filter((p) => bulkPathKey(p) !== key)
      );
    }
  }

  function clearGroupSelection(groupCandidates: readonly LaunchCandidate[]) {
    const groupKeys = new Set(groupCandidates.map((c) => bulkPathKey(c.executablePath)));
    setSelectedPaths((cur) => cur.filter((p) => !groupKeys.has(bulkPathKey(p))));
  }

  async function retryFailedMetadataFromMenu() {
    setIsImportMenuOpen(false);
    try {
      const retried = await getLauncherApi().metadata.retryMetadataFailures();
      showToast(retried.length > 0 ? `已重新入队 ${retried.length} 个失败任务` : "没有需要重试的失败任务");
    } catch (err) {
      pushErrorNotice({
        severity: "modal",
        title: "重试资料补全失败",
        guidance: "请稍后重试或检查资料源设置。",
        details: normalizeApiError(err).message,
        actions: [
          { label: "重试资料补全", variant: "primary", run: () => retryFailedMetadataFromMenu() }
        ]
      });
    }
  }

  return (
    <>
      <ImportMethodModal
        isOpen={isImportMenuOpen}
        scanning={bulkScan.active}
        creatingWishlist={creatingWishlist}
        scanDepth={scanDepth}
        onScanDepthChange={setScanDepth}
        reviewTasks={reviewTasks}
        unmatchedTasks={unmatchedTasks}
        failedTasks={failedTasks}
        onClose={() => setIsImportMenuOpen(false)}
        onRebindRoot={() => { setIsImportMenuOpen(false); setRebindOpen(true); }}
        onPickSingleFile={() => void handlePickSingleFile()}
        onStartFolderScan={() => void runFolderScan(undefined, { maxDepth: scanDepth })}
        onPickIso={() => void handlePickIso()}
        onOpenSteamImport={() => { setIsImportMenuOpen(false); setIsSteamImportOpen(true); }}
        onCreateWishlistGame={handleCreateWishlistGame}
        onOpenReview={(gameId) => { setIsImportMenuOpen(false); openMetadataPicker(gameId, true); }}
        onOpenUnmatched={(gameId) => {
          setIsImportMenuOpen(false);
          openMetadataPicker(gameId, false, {
            reason: "unmatched",
            message: "未自动匹配到该作品的资料，可修改标题关键词或粘贴链接手动搜索。"
          });
        }}
        onRetryFailures={() => void retryFailedMetadataFromMenu()}
      />

      {rebindOpen && <RootRebindModal onClose={() => setRebindOpen(false)} />}

      {bulkScan.active && (
        <div className="bulk-enrichment-toast bulk-task-panel" role="status" aria-live="polite">
          <div className="bulk-task-panel-heading"><strong>正在扫描游戏目录</strong></div>
          <span>已检查 {bulkScan.progress?.gameFolderCount ?? 0} 个游戏目录，发现 {bulkScan.progress?.scannedFiles ?? 0} 个文件。</span>
          <button type="button" className="soft-button" disabled={cancellingScan} onClick={() => void handleCancelScan()}>
            {cancellingScan ? "正在取消…" : "取消扫描"}
          </button>
        </div>
      )}

      {scanResult && (
        <div
          className="modal-backdrop"
          onClick={(e) => {
            if (e.target === e.currentTarget && !importing) clearBulkScan();
          }}
        >
          <section className="modal bulk-import-modal" role="dialog" aria-modal="true" aria-labelledby="bulk-import-title">
            <div className="modal-header">
              <div>
                <h2 id="bulk-import-title">批量导入扫描结果{scanResult.cancelled ? "（已取消，显示已完成部分）" : ""}</h2>
                <p>{scanResult.lastScanOnly ? "本次重扫文件" : "扫描文件"} {scanResult.scannedFiles} 个 · 结果 {items.length} 项 · 候选启动项 {candidates.length} 个 · 待确认 {scanResult.needsReviewCount ?? 0} 组。扫描器只读取文件，不会运行候选程序。</p>
              </div>
              <button type="button" className="icon-button" aria-label="关闭扫描结果" disabled={importing} onClick={clearBulkScan}><X size={18} /></button>
            </div>

            {items.length > 0 && (
              <div className="bulk-scan-results" aria-label="每个输入项的扫描状态">
                {items.map((item) => {
                  const existingCount = item.candidatePaths.filter((p) => games.some((g) => gameHasLaunchPath(g, p))).length;
                  const existingByFolder = games.some(
                    (g) => !g.archived && Boolean(g.installPath) && bulkPathKey(g.installPath || "") === bulkPathKey(item.path)
                  );
                  const existing = existingByFolder || (item.candidatePaths.length > 0 && existingCount === item.candidatePaths.length);
                  return (
                    <div key={item.path + ":" + item.status + ":" + item.scanRootPath} className={`bulk-scan-result ${item.status}`}>
                      <span><strong>{item.relativePath === "." ? item.path : item.relativePath}</strong><small>{existing ? "已在游戏库中" : `${item.status} · ${item.candidatePaths.length} 个启动项`}</small></span>
                      {item.isoPaths.map((iso) => <button key={iso} type="button" className="soft-button" onClick={() => void handlePickIso(iso)}>检查 ISO · {iso.split(/[\\/]/).pop()}</button>)}
                      {item.issues.length > 0 && <details open={item.status === "incomplete"}><summary>扫描说明（{item.issues.length}）</summary>
                        {item.issues.map((issue, i) => <p key={i}><strong>{issue.path}</strong><br />{issue.reason}。{scanIssueHint(issue.code)}</p>)}
                      </details>}
                      {item.status === "skipped" && item.issues.some((q) => q.code === "inaccessible") &&
                        <button type="button" className="soft-button" onClick={() => void handlePickSingleFile(item.path)}>重新选择可访问的启动文件</button>}
                      {item.status === "incomplete" && (
                        <div className="bulk-scan-actions">
                          <button type="button" className="soft-button" onClick={() => void runFolderScan(item.path, item.scanOptions)}>重试此目录</button>
                          <button type="button" className="soft-button" onClick={() => void runFolderScan(item.path, increasedLaunchScanOptions(item.scanOptions))}>提高上限继续扫描</button>
                        </div>
                      )}
                    </div>
                  );
                })}
              </div>
            )}

            {candidates.length === 0 && (
              <div className="search-recovery" role="status">
                <p>
                  已扫描 {scanResult.scannedFiles} 个文件、{items.length} 个目录
                  {scanResult.skippedDirectories > 0 ? `（跳过目录 ${scanResult.skippedDirectories} 个）` : ""}
                  {scanResult.skippedLinks > 0 ? `（跳过符号链接 ${scanResult.skippedLinks} 个）` : ""}，
                  {scanResult.cancelled
                    ? "本次扫描已取消，尚未识别到可导入的启动项。"
                    : scanResult.limitReached || scanResult.timeLimitReached
                      ? "已达到默认扫描深度或数量上限，尚未识别出游戏启动文件（.exe / .bat / .cmd / .lnk）。"
                      : "未在该目录中识别到可导入的游戏启动文件（支持 .exe / .bat / .cmd / .lnk；若游戏尚未解压，请先解压后再扫描）。"}
                </p>
                <div className="search-recovery-actions">
                  <button
                    type="button"
                    className="play-button"
                    onClick={() => void runFolderScan(retryRoots, increasedLaunchScanOptions(items[0]?.scanOptions))}
                  >
                    放宽深度重新扫描
                  </button>
                  <button
                    type="button"
                    className="soft-button"
                    onClick={() => {
                      const root = scanResult.rootPaths?.[0] ?? scanResult.rootPath;
                      clearBulkScan();
                      void handlePickSingleFile(root);
                    }}
                  >
                    手动选择单个启动文件
                  </button>
                  <button
                    type="button"
                    className="soft-button"
                    onClick={() => void runFolderScan()}
                  >
                    换个目录
                  </button>
                </div>
              </div>
            )}

            {candidates.length > 0 && (
              <>
                {(scanResult.limitReached || scanResult.timeLimitReached) && (
                  <div className="bulk-merge-toolbar" role="status">
                    <span>部分深层或超限子目录已达默认扫描上限，可能仍有未识别的游戏。</span>
                    <div className="bulk-scan-actions">
                      <button
                        type="button"
                        className="soft-button"
                        onClick={() => void runFolderScan(retryRoots, increasedLaunchScanOptions(items[0]?.scanOptions))}
                      >
                        提高上限重新扫描
                      </button>
                    </div>
                  </div>
                )}
                <div className="bulk-merge-toolbar">
                  <span>跨目录合并时，勾选要归为同一作品的启动项</span>
                  <div className="bulk-scan-actions">
                    {retryRoots && (
                      <label className="scan-depth-picker">
                        <span>深度</span>
                        <select
                          aria-label="重新扫描深度"
                          value={scanDepth}
                          onChange={(e) => {
                            const nextDepth = Number(e.target.value) || DEFAULT_SCAN_DEPTH;
                            setScanDepth(nextDepth);
                            void runFolderScan(retryRoots, { ...(items[0]?.scanOptions || {}), maxDepth: nextDepth });
                          }}
                        >
                          {SCAN_DEPTH_PRESETS.map((preset) => (
                            <option key={preset.value} value={preset.value}>{preset.label}</option>
                          ))}
                        </select>
                      </label>
                    )}
                    <button type="button" className="soft-button" onClick={selectAllImportableGroups}>全选未入库项</button>
                    <button type="button" className="soft-button" disabled={!selectedPaths.length} onClick={() => setSelectedPaths([])}>清空选择</button>
                    <button type="button" className="soft-button" disabled={mergeChecked.length < 2} onClick={() => { setMergedGroups((cur) => [...cur, mergeChecked]); setMergeChecked([]); }}>
                      合并所选启动项 ({mergeChecked.length})
                    </button>
                  </div>
                </div>
                <div className="bulk-import-list">
                  {groups.map((group) => {
                    const isSplit = splitGroupIds.includes(group.id);
                    const existingGroupGame = findExistingGameForGroup(games, group.candidates);
                    const groupHasSelection = group.candidates.some((c) =>
                      selectedPaths.some((p) => bulkPathKey(p) === bulkPathKey(c.executablePath))
                    );
                    return (
                      <div key={group.id} className="bulk-import-group">
                        <div className="bulk-import-group-title">
                          <strong>{group.candidates[0].title}</strong>
                          <small>
                            {group.candidates.length} 个候选
                            {existingGroupGame ? ` · 已在库中（同目录：《${existingGroupGame.title}》）` : ""}
                          </small>
                          {group.candidates.length > 1 && (
                            <div className="bulk-import-group-mode">
                              <button type="button" className={isSplit ? "active" : ""} onClick={() => setSplitGroupIds((cur) => (cur.includes(group.id) ? cur : [...cur, group.id]))}>拆分为多个作品</button>
                              <button type="button" className={!isSplit ? "active" : ""} onClick={() => setSplitGroupIds((cur) => cur.filter((id) => id !== group.id))}>合并为一部</button>
                              {!isSplit && groupHasSelection && (
                                <button type="button" onClick={() => clearGroupSelection(group.candidates)}>不导入此组</button>
                              )}
                            </div>
                          )}
                        </div>
                        {group.candidates.map((candidate) => (
                          <BulkLaunchCandidateRow
                            key={candidate.executablePath}
                            candidate={candidate}
                            alreadyInLibrary={
                              Boolean(existingGroupGame && !isSplit) ||
                              games.some((g) => gameHasLaunchPath(g, candidate.executablePath, candidate.launchTargetPath))
                            }
                            selected={selectedPaths.some((p) => bulkPathKey(p) === bulkPathKey(candidate.executablePath))}
                            mergeSelected={mergeChecked.some((p) => bulkPathKey(p) === bulkPathKey(candidate.executablePath))}
                            radioName={group.candidates.length > 1 && !isSplit ? `bulk-launch-${group.id}` : undefined}
                            onSelect={(checked) => toggleCandidate(candidate, checked, group.candidates, isSplit)}
                            onMergeSelect={(checked) => setMergeChecked((cur) => checked ? [...cur.filter((p) => bulkPathKey(p) !== bulkPathKey(candidate.executablePath)), candidate.executablePath] : cur.filter((p) => bulkPathKey(p) !== bulkPathKey(candidate.executablePath)))}
                          />
                        ))}
                      </div>
                    );
                  })}
                </div>
                <div className="bulk-import-shelf-row">
                  <div className="bulk-import-shelves">
                    <span className="bulk-import-shelves-label">同时放入书架（可多选）</span>
                    <div className="bulk-shelf-pills" role="group" aria-label="同时放入书架">
                      {bookshelves.map((shelf) => {
                        const checked = targetShelfIds.includes(shelf.id);
                        return (
                          <label key={shelf.id} className={`bulk-shelf-pill ${checked ? "selected" : ""}`}>
                            <input
                              type="checkbox"
                              checked={checked}
                              onChange={(e) => {
                                setTargetShelfIds((cur) =>
                                  e.target.checked
                                    ? cur.includes(shelf.id) ? cur : [...cur, shelf.id]
                                    : cur.filter((id) => id !== shelf.id)
                                );
                              }}
                            />
                            <span>{shelf.name}</span>
                          </label>
                        );
                      })}
                      {bookshelves.length === 0 && !creatingShelf && (
                        <small className="bulk-import-shelf-hint">暂无自定义书架，可直接新建</small>
                      )}
                    </div>
                  </div>
                  {creatingShelf ? (
                    <div className="inline-input-bar">
                      <input
                        aria-label="新书架名称"
                        autoFocus
                        value={newShelfName}
                        onChange={(e) => setNewShelfName(e.target.value)}
                        onKeyDown={(e) => {
                          if (e.key === "Enter") {
                            e.preventDefault();
                            void handleCreateShelfInline();
                          } else if (e.key === "Escape") {
                            setCreatingShelf(false);
                            setNewShelfName("");
                          }
                        }}
                        placeholder="输入书架名称"
                        maxLength={36}
                      />
                      <button type="button" className="soft-button" disabled={!newShelfName.trim()} onClick={() => void handleCreateShelfInline()}>
                        创建
                      </button>
                      <button type="button" className="soft-button" onClick={() => { setCreatingShelf(false); setNewShelfName(""); }}>
                        取消
                      </button>
                    </div>
                  ) : (
                    <button type="button" className="soft-button" onClick={() => setCreatingShelf(true)}>
                      <Plus size={14} /> 新建书架
                    </button>
                  )}
                </div>
              </>
            )}

            <div className="modal-actions">
              <button type="button" className="soft-button" disabled={importing} onClick={clearBulkScan}>关闭</button>
              {candidates.length > 0 && <button type="button" className="play-button" disabled={!selectedPaths.length || importing} onClick={() => void handleImportSelected()}>{importing ? "导入中…" : `导入已选择的 ${selectedPaths.length} 项`}</button>}
            </div>
          </section>
        </div>
      )}

      {isoMount && (
        <IsoReviewModal
          isoMount={isoMount}
          isoPurpose={isoPurpose}
          isoEntryKey={isoEntryKey}
          importing={importing}
          onPurposeChange={setIsoPurpose}
          onEntryChange={setIsoEntryKey}
          onClose={() => void closeIsoModal()}
          onCommit={() => void handleCommitIso()}
        />
      )}
    </>
  );
}
