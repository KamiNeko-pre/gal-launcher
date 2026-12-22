import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { App } from "../App";
import { createPreviewLauncherApi, setLauncherApi } from "../api/client";
import {
  resetLauncherEventBus,
  setLauncherEventBus,
  type LauncherEventBus,
  type LauncherEventMap,
  type LauncherEventName
} from "../api/events";
import type { Game } from "../domain/types";
import { useFilterStore } from "../stores/filterStore";
import { useLibraryStore } from "../stores/libraryStore";
import { useSessionStore } from "../stores/sessionStore";
import { useTaskStore } from "../stores/taskStore";
import { useUiStore } from "../stores/uiStore";
import { BulkImportManager } from "./bulk-import/BulkImportModal";
import { MetadataQueueBanner } from "./bulk-import/MetadataQueueBanner";
import { BatchActionBar } from "./categories-overlay/BatchActionBar";
import { ContextMenu } from "./context-menu/ContextMenu";
import { DetailSheet } from "./detail-sheet/DetailSheet";
import { DetailSheetMetadataSection } from "./detail-sheet/DetailSheetMetadataSection";
import { GameEditorModal } from "./detail-sheet/GameEditorModal";
import { MetadataCandidateModal } from "./detail-sheet/MetadataCandidateModal";
import { PlayTimeAdjustmentForm } from "./detail-sheet/PlayTimeAdjustmentForm";
import { SettingsModal } from "./settings/SettingsModal";
import { integrationWarningNoticeId, presetWarningNoticeId, scalingNoticeId, showScalingFailure } from "./launch/magpieRecovery";
import { SteamImportModal } from "./steam-import/SteamImportModal";
import { TrashModal, runLegacyImportWithFeedback, runPortableImportWithFeedback } from "./trash-backup/TrashModal";

function createTestEventBus() {
  const listeners = new Map<string, Set<(payload: unknown) => void>>();
  let dropHandler: ((payload: { x: number; y: number; paths: string[] }) => void) | null = null;
  const bus: LauncherEventBus = {
    on(event, handler) {
      let set = listeners.get(event);
      if (!set) {
        set = new Set();
        listeners.set(event, set);
      }
      const wrapped = handler as (payload: unknown) => void;
      set.add(wrapped);
      return () => set?.delete(wrapped);
    },
    onNativeFileDrop(handler) {
      dropHandler = handler;
      return () => {
        if (dropHandler === handler) dropHandler = null;
      };
    }
  };
  return {
    bus,
    emit<K extends LauncherEventName>(event: K, payload: LauncherEventMap[K]) {
      const set = listeners.get(event);
      if (!set) return;
      for (const fn of Array.from(set)) fn(payload);
    },
    emitDrop(paths: string[]) {
      dropHandler?.({ x: 0, y: 0, paths });
    }
  };
}

const baseGame: Game = {
  id: "g1",
  title: "测试作品",
  originalTitle: "テスト作品",
  developer: "TestSoft",
  releaseDate: "2024-01-01",
  executablePath: "D:\\Games\\Test\\SiglusEngine.exe",
  installPath: "D:\\Games\\Test",
  workingDirectory: "D:\\Games\\Test",
  status: "未开始",
  tags: []
};

describe("shell flows silent failure root-cause fixes", () => {
  beforeEach(() => {
    useUiStore.getState().reset();
    useLibraryStore.getState().reset();
    useFilterStore.getState().reset();
    useTaskStore.getState().reset();
    useSessionStore.getState().reset();
    resetLauncherEventBus();
  });

  it("auto-opens MetadataCandidateModal with notice for single-import unmatched/failed and ignores untracked bulk tasks", async () => {
    const { bus, emit, emitDrop } = createTestEventBus();
    setLauncherEventBus(bus);

    const droppedGame: Game = {
      id: "g-siglus",
      title: "SiglusEngine",
      executablePath: "D:\\Games\\Unknown\\SiglusEngine.exe",
      installPath: "D:\\Games\\Unknown",
      workingDirectory: "D:\\Games\\Unknown",
      status: "未开始",
      tags: []
    };
    const bulkGame: Game = {
      id: "g-bulk",
      title: "BulkGame",
      status: "未开始",
      tags: []
    };

    const api = createPreviewLauncherApi([bulkGame]);
    vi.spyOn(api.import, "importDroppedPaths").mockResolvedValue({ games: [droppedGame] });
    const enqueueSpy = vi.spyOn(api.metadata, "enqueueMetadata").mockResolvedValue({
      total: 1,
      processed: 0,
      autoCompleted: 0,
      review: 0,
      unmatched: 0,
      failed: 0,
      remaining: 1,
      pending: 1,
      processing: 0
    });
    vi.spyOn(api.metadata, "searchMetadataCandidates").mockResolvedValue([]);
    setLauncherApi(api);

    render(<App />);
    await waitFor(() => expect(useLibraryStore.getState().hydrated).toBe(true));

    // Drop single SiglusEngine.exe
    act(() => emitDrop(["D:\\Games\\Unknown\\SiglusEngine.exe"]));
    await waitFor(() => {
      expect(useFilterStore.getState().selectedId).toBe("g-siglus");
      expect(enqueueSpy).toHaveBeenCalledWith(["g-siglus"]);
      expect(useTaskStore.getState().singleImportPendingGameIds).toContain("g-siglus");
    });

    // Counterexample: untracked bulk game going unmatched must NOT hijack UI
    act(() => {
      emit("metadata:progress", {
        total: 2,
        processed: 1,
        autoCompleted: 0,
        review: 0,
        unmatched: 1,
        failed: 0,
        remaining: 1,
        pending: 0,
        processing: 1,
        task: { id: "t-bulk", gameId: "g-bulk", status: "unmatched" },
        game: bulkGame
      });
    });
    expect(useUiStore.getState().metadataPickerGameId).toBeNull();

    // Reported case: tracked single-import unmatched auto-opens picker with clear notice
    act(() => {
      emit("metadata:progress", {
        total: 2,
        processed: 2,
        autoCompleted: 0,
        review: 0,
        unmatched: 2,
        failed: 0,
        remaining: 0,
        pending: 0,
        processing: 0,
        task: { id: "t-siglus", gameId: "g-siglus", status: "unmatched" },
        game: droppedGame
      });
    });

    expect(useUiStore.getState().metadataPickerGameId).toBe("g-siglus");
    expect(useUiStore.getState().metadataPickerNotice?.reason).toBe("unmatched");
    expect(await screen.findByText(/未能自动匹配到《SiglusEngine》的资料/)).toBeInTheDocument();
  });

  it("MetadataQueueBanner displays unmatched tasks and supports 手动搜索 / 重试 / 忽略/保留本地", async () => {
    const api = createPreviewLauncherApi([baseGame]);
    const dismissSpy = vi.fn().mockResolvedValue({
      total: 1,
      processed: 1,
      autoCompleted: 0,
      review: 0,
      unmatched: 0,
      failed: 0,
      remaining: 0,
      pending: 0,
      processing: 0
    });
    api.metadata.dismissMetadataTask = dismissSpy;
    vi.spyOn(api.metadata, "getMetadataQueue").mockResolvedValue({
      summary: {
        total: 1,
        processed: 1,
        autoCompleted: 0,
        review: 0,
        unmatched: 0,
        failed: 0,
        remaining: 0,
        pending: 0,
        processing: 0
      },
      tasks: []
    });
    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);
    useTaskStore.getState().setMetadataQueueSnapshot(
      {
        total: 1,
        processed: 1,
        autoCompleted: 0,
        review: 0,
        unmatched: 1,
        failed: 0,
        remaining: 0,
        pending: 0,
        processing: 0
      },
      [{ id: "t-u1", gameId: "g1", status: "unmatched" }]
    );

    render(<MetadataQueueBanner />);
    expect(screen.getByText(/未匹配 1/)).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "手动搜索" }));
    expect(useUiStore.getState().metadataPickerGameId).toBe("g1");
    expect(useUiStore.getState().metadataPickerNotice?.reason).toBe("unmatched");

    fireEvent.click(screen.getByRole("button", { name: "忽略/保留本地" }));
    await waitFor(() => expect(dismissSpy).toHaveBeenCalledWith("g1"));
  });

  it("BulkImportModal surfaces wishlist empty-create failure and uses ISO volume label + enqueueMetadata", async () => {
    const api = createPreviewLauncherApi([]);
    const importSpy = vi.spyOn(api.import, "importGames").mockResolvedValueOnce([]);
    setLauncherApi(api);
    useUiStore.getState().setIsImportMenuOpen(true);

    render(<BulkImportManager />);
    fireEvent.click(screen.getByRole("button", { name: /添加想玩作品/ }));
    fireEvent.change(screen.getByLabelText("作品标题"), { target: { value: "新想玩作品" } });
    fireEvent.click(screen.getByRole("button", { name: "仅建档（想玩）" }));

    await waitFor(() => {
      expect(importSpy).toHaveBeenCalledTimes(1);
      expect(useUiStore.getState().errorNotices.some((n) => n.title === "添加想玩作品失败")).toBe(true);
    });
  });

  it("BulkImportModal ISO import uses volumes[0].label, handles empty import, and enqueues metadata", async () => {
    const isoGame: Game = {
      id: "g-iso",
      title: "CLANNAD_DISC1",
      isoPath: "D:\\ISO\\disc.iso",
      status: "未开始",
      tags: []
    };
    const api = createPreviewLauncherApi([]);
    vi.spyOn(api.import, "pickIsoFile").mockResolvedValue("D:\\ISO\\disc.iso");
    vi.spyOn(api.integration, "mountIso").mockResolvedValue({
      leaseId: "lease-1",
      imagePath: "D:\\ISO\\disc.iso",
      purpose: "game",
      mountedByUs: true,
      listingTruncated: false,
      warnings: [],
      shouldRecordPlayTime: true,
      volumes: [{ index: 0, driveLetter: "E:", label: "CLANNAD_DISC1", rootPath: "E:\\", fileSystem: "ISO9660" }],
      entries: []
    });
    const importSpy = vi.spyOn(api.import, "importGames").mockResolvedValueOnce([]).mockResolvedValueOnce([isoGame]);
    const enqueueSpy = vi.spyOn(api.metadata, "enqueueMetadata").mockResolvedValue({
      total: 1,
      processed: 0,
      autoCompleted: 0,
      review: 0,
      unmatched: 0,
      failed: 0,
      remaining: 1,
      pending: 1,
      processing: 0
    });
    setLauncherApi(api);
    useUiStore.getState().setIsImportMenuOpen(true);

    render(<BulkImportManager />);
    fireEvent.click(screen.getByRole("button", { name: /导入 ISO 镜像/ }));
    expect(await screen.findByText("检查 ISO 镜像")).toBeInTheDocument();

    // First commit returns [] -> error notice, modal stays open
    fireEvent.click(screen.getByRole("button", { name: "保存镜像记录" }));
    await waitFor(() => {
      expect(useUiStore.getState().errorNotices.some((n) => n.title === "未能保存 ISO 记录")).toBe(true);
    });
    expect(importSpy).toHaveBeenCalledWith(
      expect.arrayContaining([expect.objectContaining({ title: "CLANNAD_DISC1" })])
    );
    expect(screen.getByText("检查 ISO 镜像")).toBeInTheDocument();

    // Second commit succeeds -> enqueues metadata
    fireEvent.click(screen.getByRole("button", { name: "保存镜像记录" }));
    await waitFor(() => {
      expect(enqueueSpy).toHaveBeenCalledWith(["g-iso"]);
      expect(useFilterStore.getState().selectedId).toBe("g-iso");
    });
  });

  it("SteamImportModal keeps modal open without success toast when all items are skipped, and enqueues metadata on created items", async () => {
    const api = createPreviewLauncherApi([]);
    vi.spyOn(api.import, "scanLocalSteamGames").mockResolvedValue({
      source: "local",
      games: [
        {
          appId: 123,
          name: "Steam VN",
          installDir: "C:\\Steam\\SteamVN",
          executablePath: "C:\\Steam\\SteamVN\\game.exe",
          playtimeMinutes: 60,
          playtimeSeconds: 3600,
          source: "local"
        }
      ],
      warnings: []
    });
    const importSpy = vi.spyOn(api.import, "importSteamGames").mockResolvedValueOnce({
      created: [],
      updated: [],
      skipped: 1
    });
    const enqueueSpy = vi.spyOn(api.metadata, "enqueueMetadata");
    setLauncherApi(api);
    useUiStore.getState().setIsSteamImportOpen(true);

    render(<SteamImportModal />);
    fireEvent.click(screen.getByRole("button", { name: /扫描本机 Steam/ }));
    const importBtn = await screen.findByRole("button", { name: /导入 \/ 同步已选 \(1\)/ });
    fireEvent.click(importBtn);

    await waitFor(() => {
      expect(importSpy).toHaveBeenCalledTimes(1);
      expect(useUiStore.getState().isSteamImportOpen).toBe(true);
      expect(useUiStore.getState().toastNotice).toBe("");
      expect(useUiStore.getState().errorNotices.some((n) => n.title === "未导入任何 Steam 游戏")).toBe(true);
    });

    const createdGame: Game = { id: "g-steam-1", title: "Steam VN", status: "未开始", tags: [] };
    importSpy.mockResolvedValueOnce({ created: [createdGame], updated: [], skipped: 0 });
    fireEvent.click(importBtn);
    await waitFor(() => {
      expect(enqueueSpy).toHaveBeenCalledWith(["g-steam-1"]);
      expect(useUiStore.getState().isSteamImportOpen).toBe(false);
    });
  });

  it("MetadataCandidateModal uses kind:dismiss in reviewMode, writes back resp.game, and opens data settings on failure", async () => {
    const reviewGame: Game = {
      ...baseGame,
      metadataReviewCandidates: [
        {
          source: "vndb",
          sourceId: "v999",
          confidence: 0.88,
          title: "候选作品",
          originalTitle: "候補作品",
          developer: "PreviewDev",
          releaseDate: "2024-05-01",
          descriptionPreview: "short preview",
          coverUrl: ""
        }
      ]
    };
    const hydratedGame: Game = {
      ...reviewGame,
      descriptionZh: "完整中文简介",
      developer: "HydratedDev"
    };
    const api = createPreviewLauncherApi([reviewGame]);
    vi.spyOn(api.metadata, "applyMetadataPatch").mockResolvedValue(hydratedGame);
    const resolveSpy = vi.spyOn(api.metadata, "resolveMetadataReview");
    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);
    useUiStore.getState().openMetadataPicker(reviewGame.id, true);

    const getQueueSpy = vi.spyOn(api.metadata, "getMetadataQueue").mockResolvedValue({
      summary: { total: 1, processed: 1, autoCompleted: 1, review: 0, unmatched: 0, failed: 0, remaining: 0, pending: 0, processing: 0 },
      tasks: []
    });
    const view = render(<MetadataCandidateModal />);
    fireEvent.click((await screen.findByText("候选作品")).closest("button")!);
    await waitFor(() => {
      expect(resolveSpy).not.toHaveBeenCalled();
      expect(getQueueSpy).toHaveBeenCalled();
      expect(useLibraryStore.getState().gamesById[reviewGame.id].developer).toBe("HydratedDev");
    });

    // Dismiss review sends kind="dismiss" (never "unmatched" so banner does not bounce back) and writes back resp.game
    const updatedAfterDismiss: Game = { ...reviewGame, metadataReviewCandidates: [] };
    resolveSpy.mockResolvedValueOnce({ id: reviewGame.id, status: "auto_completed", game: updatedAfterDismiss });
    act(() => useUiStore.getState().openMetadataPicker(reviewGame.id, true));
    fireEvent.click(await screen.findByRole("button", { name: "都不是，保留本地资料" }));
    await waitFor(() => {
      expect(resolveSpy).toHaveBeenCalledWith(reviewGame.id, { kind: "dismiss" });
      expect(useLibraryStore.getState().gamesById[reviewGame.id].metadataReviewCandidates).toEqual([]);
    });

    // All sources disabled button opens settings data tab
    vi.spyOn(api.metadata, "searchMetadataCandidates").mockRejectedValueOnce(
      new Error("所有基础资料源都已关闭，请至少开启一个来源")
    );
    act(() => useUiStore.getState().openMetadataPicker(reviewGame.id, false));
    const checkBtn = await screen.findByRole("button", { name: "检查资料源与代理设置" });
    fireEvent.click(checkBtn);
    expect(useUiStore.getState().isThemeOpen).toBe(true);
    expect(useUiStore.getState().settingsSection).toBe("data");
    view.unmount();
  });

  it("DetailSheetMetadataSection falls back to descriptionOriginal and DetailSheet notifies on Bangumi zero score", async () => {
    const api = createPreviewLauncherApi([
      { ...baseGame, descriptionZh: "", description: "", descriptionOriginal: "これは原文の紹介です。" }
    ]);
    vi.spyOn(api.metadata, "lookupBangumiRating").mockResolvedValue({
      ...baseGame,
      bgmRatingStatus: "success",
      bgmScore: 0
    });
    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);
    useFilterStore.getState().setSelectedId(baseGame.id);
    useUiStore.getState().setIsInfoOpen(true);

    render(
      <>
        <DetailSheetMetadataSection game={useLibraryStore.getState().gamesById[baseGame.id]} />
        <DetailSheet />
      </>
    );

    expect(screen.getAllByText("これは原文の紹介です。").length).toBeGreaterThan(0);
    expect(screen.queryByText("暂无简介")).toBeNull();

    fireEvent.click(screen.getByRole("button", { name: "立即查询" }));
    await waitFor(() => {
      expect(useUiStore.getState().toastNotice).toBe("Bangumi 已匹配到条目，但当前暂无评分");
    });
  });

  it("QA round-2: showScalingFailure separates integration_warning / preset_warning / scaling_failed, and DetailSheet surfaces openBangumi unmatched error", async () => {
    const api = createPreviewLauncherApi([baseGame]);
    vi.spyOn(api.metadata, "openBangumi").mockResolvedValueOnce({
      game: baseGame,
      url: "",
      matched: false,
      error: "未找到对应的 Bangumi 条目"
    });
    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);

    // Same Steam session emits integration_warning, preset_warning, and scaling_failed without overwriting each other.
    act(() => {
      showScalingFailure({ gameId: "g1", sessionId: "steam-s1", code: "integration_warning", message: "未配置 TextractorCLI 路径" });
      showScalingFailure({ gameId: "g1", sessionId: "steam-s1", code: "preset_warning", message: "预设写入失败" });
      showScalingFailure({ gameId: "g1", sessionId: "steam-s1", code: "scaling_failed", message: "超分失败" });
    });
    const notices = useUiStore.getState().errorNotices;
    const intNotice = notices.find((n) => n.id === integrationWarningNoticeId("steam-s1"));
    const presetNotice = notices.find((n) => n.id === presetWarningNoticeId("steam-s1"));
    const scaleNotice = notices.find((n) => n.id === scalingNoticeId("steam-s1"));
    expect(intNotice?.title).toContain("增强工具联动出现异常");
    expect(intNotice?.actions?.[0]?.label).toBe("前往工具设置");
    expect(presetNotice?.title).toContain("预设应用异常");
    expect(scaleNotice?.title).toContain("超分尚未确认开启");
    act(() => intNotice?.actions?.[0]?.run());
    expect(useUiStore.getState().isThemeOpen).toBe(true);
    expect(useUiStore.getState().settingsSection).toBe("tools");

    // DetailSheet.handleOpenBgm surfaces unmatched message via toast.
    useUiStore.getState().reset();
    useFilterStore.getState().setSelectedId("g1");
    useUiStore.getState().setIsInfoOpen(true);
    render(<DetailSheet />);
    fireEvent.click(screen.getByRole("button", { name: "在 Bangumi 查看" }));
    await waitFor(() => {
      expect(useUiStore.getState().toastNotice).toBe("未找到对应的 Bangumi 条目");
    });
  });

  it("SettingsModal mounts ProviderSettingsSection in data tab and includes providerDirty in unsaved confirm", async () => {
    const api = createPreviewLauncherApi([baseGame]);
    setLauncherApi(api);
    useUiStore.getState().setIsThemeOpen(true, "data");

    render(<SettingsModal />);
    const gatewayInput = await screen.findByLabelText("搜图聚合网关地址");
    fireEvent.change(gatewayInput, { target: { value: "https://example.invalid/gateway" } });
    fireEvent.click(screen.getByRole("tab", { name: "外观与主题" }));
    expect(await screen.findByText(/当前设置页有未保存的改动/)).toBeInTheDocument();
  });

  it("App routes background exception events and native drops to cover-picker / game-editor", async () => {
    const { bus, emit, emitDrop } = createTestEventBus();
    setLauncherEventBus(bus);

    const api = createPreviewLauncherApi([baseGame]);
    const releaseSpy = vi.spyOn(api.integration, "releaseIso").mockResolvedValue({ released: true });
    const forceEndSpy = vi.fn().mockResolvedValue(undefined);
    api.session.forceEndSession = forceEndSpy;
    const hydrateSpy = vi.spyOn(api.library, "loadLibraryDocument");
    setLauncherApi(api);

    render(<App />);
    await waitFor(() => expect(useLibraryStore.getState().hydrated).toBe(true));

    // iso:releasePending
    act(() => emit("iso:releasePending", { leaseId: "iso-1", error: "device busy" }));
    const isoNotice = useUiStore.getState().errorNotices.find((n) => n.id === "iso-release-iso-1");
    expect(isoNotice?.severity).toBe("banner");
    expect(isoNotice?.actionLabel).toBe("重试卸载虚拟光驱");
    await useUiStore.getState().runRecoveryAction("iso-release-iso-1", "primary");
    expect(releaseSpy).toHaveBeenCalledWith("iso-1");

    // session:recoveryFailed
    act(() => emit("session:recoveryFailed", { message: "corrupt json", journalDamaged: true }));
    expect(
      useUiStore.getState().errorNotices.some((n) => n.id === "session-recovery-failed" && n.severity === "modal")
    ).toBe(true);

    // session:snapshotWarning
    act(() =>
      emit("session:snapshotWarning", { gameId: "g1", sessionId: "s-warn", message: "disk read-only" })
    );
    expect(
      useUiStore.getState().errorNotices.some((n) => n.id === "session-snapshot-s-warn" && n.severity === "banner")
    ).toBe(true);

    // session:recovered triggers hydrate
    const beforeCalls = hydrateSpy.mock.calls.length;
    act(() =>
      emit("session:recovered", [
        { gameId: "g1", title: "测试作品", durationSeconds: 120 }
      ])
    );
    await waitFor(() => expect(hydrateSpy.mock.calls.length).toBeGreaterThan(beforeCalls));

    // session:observed frozen -> banner with forceEndSession
    act(() =>
      emit("session:observed", {
        gameId: "g1",
        sessionId: "s-frozen",
        seconds: 30,
        observedAt: "2026-10-01T00:00:00Z",
        state: "frozen",
        reason: "process lost"
      })
    );
    const frozenNotice = useUiStore.getState().errorNotices.find((n) => n.id === "session-frozen-s-frozen");
    expect(frozenNotice?.actionLabel).toBe("强制结束异常会话");
    await useUiStore.getState().runRecoveryAction("session-frozen-s-frozen", "primary");
    expect(forceEndSpy).toHaveBeenCalledWith("s-frozen");

    // Native drop routing
    const dispatched: Array<{ target?: string; paths?: string[] }> = [];
    const listener = (e: Event) => {
      dispatched.push((e as CustomEvent<{ target?: string; paths?: string[] }>).detail);
    };
    window.addEventListener("gal:native-image-drop", listener);
    act(() => useUiStore.getState().openCoverPicker("g1"));
    act(() => emitDrop(["D:\\img\\cover.png"]));
    act(() => useUiStore.getState().closeCoverPicker());
    act(() => useUiStore.getState().openEditor("g1"));
    act(() => emitDrop(["D:\\img\\bad.txt"]));
    window.removeEventListener("gal:native-image-drop", listener);

    expect(dispatched).toEqual([
      { target: "cover-picker", paths: ["D:\\img\\cover.png"] },
      { target: "game-editor", paths: ["D:\\img\\bad.txt"] }
    ]);
  });

  it("GameEditorModal accepts valid image native drop and rejects non-image with modal error", async () => {
    const api = createPreviewLauncherApi([baseGame]);
    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);
    useUiStore.getState().openEditor("g1");

    render(<GameEditorModal />);
    act(() => {
      window.dispatchEvent(
        new CustomEvent("gal:native-image-drop", { detail: { target: "game-editor", paths: ["D:\\bad.exe"] } })
      );
    });
    expect(useUiStore.getState().errorNotices.some((n) => n.title === "拖入的文件不是受支持的图片")).toBe(true);

    act(() => {
      window.dispatchEvent(
        new CustomEvent("gal:native-image-drop", { detail: { target: "game-editor", paths: ["D:\\cover.webp"] } })
      );
    });
    expect(useUiStore.getState().toastNotice).toBe("已暂存拖入的封面图片，点击保存生效");
  });

  it("eliminates fake success on skipped softDelete and conflicted restore, and fixes legacy/portable feedback", async () => {
    const api = createPreviewLauncherApi([baseGame]);
    vi.spyOn(api.backup, "softDeleteGames").mockResolvedValueOnce({
      removed: [],
      skipped: [{ id: "g1", reason: "游戏正在运行中" }],
      missing: [],
      recentlyRemoved: []
    });
    vi.spyOn(api.backup, "listRecentlyRemoved").mockResolvedValue([
      { id: "g1", game: baseGame, removedAt: "2026-10-01T00:00:00Z", expiresAt: "2026-10-31T00:00:00Z" }
    ]);
    vi.spyOn(api.backup, "restoreGames").mockResolvedValueOnce({
      restored: [],
      expired: [],
      conflicts: [{ id: "g1", reason: "同名游戏已存在" }],
      unavailable: [],
      recentlyRemoved: []
    });
    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);

    // ContextMenu skipped softDelete -> modal error, no fake toast
    act(() => useUiStore.getState().openContextMenu("g1", 10, 10));
    const ctxView = render(<ContextMenu />);
    fireEvent.click(screen.getByRole("menuitem", { name: /移入最近移除/ }));
    await waitFor(() => {
      expect(useUiStore.getState().toastNotice).toBe("");
      expect(useUiStore.getState().errorNotices.some((n) => n.title.includes("未能将「测试作品」移入最近移除"))).toBe(true);
    });
    ctxView.unmount();

    // BatchActionBar skipped softDelete -> modal error, no fake toast
    useUiStore.getState().reset();
    vi.spyOn(api.backup, "softDeleteGames").mockResolvedValueOnce({
      removed: [],
      skipped: [{ id: "g1", reason: "游戏正在运行中" }],
      missing: [],
      recentlyRemoved: []
    });
    const batchView = render(
      <BatchActionBar
        selectedIds={["g1"]}
        games={[baseGame]}
        bookshelves={[]}
        addingTo=""
        destination=""
        onDestinationChange={() => {}}
        onSelectAll={() => {}}
        onClearSelection={() => {}}
        onAssignShelf={async () => {}}
        onRemoveFromShelf={async () => {}}
        onPatchGame={useLibraryStore.getState().patchGame}
        onSoftDelete={useLibraryStore.getState().softDeleteGames}
        onExit={() => {}}
        onToast={useUiStore.getState().showToast}
        onError={() => {}}
      />
    );
    fireEvent.click(screen.getByRole("button", { name: /移入最近移除/ }));
    fireEvent.click(screen.getByRole("button", { name: "确认移入" }));
    await waitFor(() => {
      expect(useUiStore.getState().toastNotice).toBe("");
      expect(useUiStore.getState().errorNotices.some((n) => n.title === "未能将所选游戏移入最近移除")).toBe(true);
    });
    batchView.unmount();

    // TrashModal conflicted restore -> modal error, no fake toast
    useUiStore.getState().reset();
    useUiStore.getState().setIsTrashOpen(true);
    const trashView = render(<TrashModal />);
    fireEvent.click(await screen.findByRole("button", { name: "恢复" }));
    await waitFor(() => {
      expect(useUiStore.getState().toastNotice).toBe("");
      expect(useUiStore.getState().errorNotices.some((n) => n.title === "未能恢复所选游戏")).toBe(true);
    });
    trashView.unmount();

    // Legacy import "重新选择文件" calls importLegacyV3Library(undefined)
    useUiStore.getState().reset();
    const legacySpy = vi
      .spyOn(api.backup, "importLegacyV3Library")
      .mockRejectedValueOnce(new Error("invalid file"))
      .mockResolvedValueOnce(null);
    await runLegacyImportWithFeedback("D:\\old\\games.json");
    const legacyNotice = useUiStore.getState().errorNotices[0];
    await useUiStore.getState().runRecoveryAction(legacyNotice.id, "primary");
    expect(legacySpy).toHaveBeenNthCalledWith(2, undefined);

    // Portable import surfaces missingGameIds
    useUiStore.getState().reset();
    vi.spyOn(api.backup, "importPortableLibrary").mockResolvedValueOnce({
      snapshot: {
        version: 3,
        games: [baseGame],
        bookshelves: [],
        collectionPreferences: {},
        recentlyRemoved: []
      },
      restored: 1,
      missing: ["cover.png"],
      missingGameIds: ["g1"]
    });
    await runPortableImportWithFeedback();
    expect(useUiStore.getState().errorNotices[0].guidance).toContain("涉及 1 部作品");
    expect(useUiStore.getState().errorNotices[0].details).toContain("测试作品");
  });

  it("PlayTimeAdjustmentForm renders 强制结束异常会话 when frozen and calls forceEndSession", async () => {
    const api = createPreviewLauncherApi([baseGame]);
    const forceEndSpy = vi.fn().mockRejectedValueOnce(new Error("busy"));
    api.session.forceEndSession = forceEndSpy;
    setLauncherApi(api);

    render(
      <PlayTimeAdjustmentForm
        game={baseGame}
        totalSeconds={300}
        isRunning={true}
        sessionId="s-f1"
        monitoringState="frozen"
        frozenReason="heartbeat lost"
      />
    );

    fireEvent.click(screen.getByRole("button", { name: "强制结束异常会话" }));
    await waitFor(() => {
      expect(forceEndSpy).toHaveBeenCalledWith("s-f1");
      expect(useUiStore.getState().errorNotices.some((n) => n.title === "强制结束异常会话失败")).toBe(true);
    });
  });
});
