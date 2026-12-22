import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import App from "../App";
import { ApiError, createPreviewLauncherApi, resetLauncherApi, setLauncherApi } from "../api/client";
import {
  resetLauncherEventBus,
  setLauncherEventBus,
  type LauncherEventBus,
  type LauncherEventName
} from "../api/events";
import type { Game, ThemeId } from "../domain/types";
import { useFilterStore } from "../stores/filterStore";
import { useLibraryStore } from "../stores/libraryStore";
import { useSessionStore } from "../stores/sessionStore";
import { useTaskStore } from "../stores/taskStore";
import { useUiStore } from "../stores/uiStore";
import { ThemeHost } from "../themes/ThemeHost";
import { BulkImportManager } from "./bulk-import/BulkImportModal";
import { MetadataQueueBanner } from "./bulk-import/MetadataQueueBanner";
import { CategoriesOverlay } from "./categories-overlay/CategoriesOverlay";
import { ContextMenu } from "./context-menu/ContextMenu";
import { CoverPickerModal } from "./cover-picker/CoverPickerModal";
import { DetailSheetMetadataSection } from "./detail-sheet/DetailSheetMetadataSection";
import { MetadataCandidateModal } from "./detail-sheet/MetadataCandidateModal";
import { DiscoverModal } from "./discover/DiscoverModal";
import { SteamImportModal } from "./steam-import/SteamImportModal";

function createTestEventBus() {
  const listeners = new Map<string, Set<(payload: unknown) => void>>();
  const bus: LauncherEventBus = {
    on(event, handler) {
      let set = listeners.get(event);
      if (!set) {
        set = new Set();
        listeners.set(event, set);
      }
      const wrapped = handler as (payload: unknown) => void;
      set.add(wrapped);
      return () => {
        set?.delete(wrapped);
      };
    },
    onNativeFileDrop() {
      return () => {};
    }
  };
  return {
    bus,
    emit<K extends LauncherEventName>(event: K, payload: unknown) {
      listeners.get(event)?.forEach((fn) => fn(payload));
    }
  };
}

const gBase: Game = {
  id: "g1",
  title: "雪之恋",
  originalTitle: "雪の恋",
  developer: "Studio A",
  status: "进行中",
  executablePath: "D:\\Games\\snow\\game.exe",
  installPath: "D:\\Games\\snow",
  description: "Original description for testing translation.",
  descriptionOriginal: "Original description for testing translation."
};

const gWishlist: Game = {
  id: "g-wish",
  title: "未安装愿望单作品",
  originalTitle: "Wishlist Title",
  status: "想玩"
};

describe("HA import, cover, metadata & cross-entry reliability", () => {
  beforeEach(() => {
    useLibraryStore.getState().reset();
    useFilterStore.getState().reset();
    useSessionStore.getState().reset();
    useTaskStore.getState().reset();
    useUiStore.getState().reset();
    resetLauncherApi();
    resetLauncherEventBus();
  });

  afterEach(() => {
    resetLauncherApi();
    resetLauncherEventBus();
  });

  it("CoverPickerModal distinguishes all-sources-failed, all-disabled, partial-failure banner, apply failure modal & non-image drop", async () => {
    const { bus, emit } = createTestEventBus();
    setLauncherEventBus(bus);

    const api = createPreviewLauncherApi([gBase]);
    const findSpy = vi.spyOn(api.cover, "findCoverCandidates");
    // 1. All sources failed
    findSpy.mockImplementationOnce(async (gameId) => {
      emit("cover:searchDiagnostics", {
        gameId,
        scope: "cover",
        totalSources: 2,
        succeededSources: 0,
        failedSources: [
          { source: "SteamGridDB", status: "timeout", message: "响应超时" },
          { source: "vndb", status: "rate_limited", message: "请求限流" }
        ]
      });
      throw new ApiError("横版图搜索失败：外部来源均不可用", { code: "NETWORK" });
    });

    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);
    useUiStore.getState().openCoverPicker("g1");

    render(<CoverPickerModal />);

    expect(await screen.findByText(/搜图失败（2\/2 个图源失败）/)).toBeInTheDocument();
    expect(screen.getByText(/SteamGridDB（响应超时）/)).toBeInTheDocument();
    expect(screen.getByText(/VNDB（请求限流）/)).toBeInTheDocument();
    expect(screen.queryByText(/没有找到可用的图片/)).toBeNull();
    expect(screen.getByRole("button", { name: "重新搜索" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "检查图源与代理设置" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "选择本地图片" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "修改标题关键词" })).toBeInTheDocument();

    // 2. Partial source failure with candidates: shows dismissible top banner, no modal popup, candidates selectable
    findSpy.mockImplementationOnce(async (gameId) => {
      emit("cover:searchDiagnostics", {
        gameId,
        scope: "cover",
        totalSources: 3,
        succeededSources: 2,
        failedSources: [{ source: "SteamGridDB", status: "timeout", message: "响应超时" }]
      });
      return [
        {
          id: "c-ok",
          title: "OK Hero",
          source: "月幕主图",
          path: "D:\\ok.jpg",
          width: 1920,
          height: 1080,
          score: 90,
          reason: "官方主视觉"
        }
      ];
    });
    fireEvent.click(screen.getByRole("button", { name: "重新搜索" }));

    expect(await screen.findByText(/1 个图源响应失败：SteamGridDB（响应超时）/)).toBeInTheDocument();
    expect(useUiStore.getState().errorNotices).toHaveLength(0);

    fireEvent.click(screen.getByRole("button", { name: "关闭部分图源失败提示" }));
    expect(screen.queryByText(/1 个图源响应失败/)).toBeNull();

    // 3. Dropping non-image file surfaces explicit warning instead of silent no-op
    const nonImg = Object.assign(new File(["hello"], "notes.txt", { type: "text/plain" }), {
      path: "D:\\notes.txt"
    });
    fireEvent.drop(document.querySelector(".modal-backdrop")!, {
      dataTransfer: { types: ["Files"], files: [nonImg], getData: () => "" }
    });
    expect(await screen.findByText(/未识别到可用图片/)).toBeInTheDocument();

    // 4. applyImage failure pushes modal notice with Retry / Local / Pick another
    vi.spyOn(api.library, "patchGame").mockRejectedValueOnce(new Error("disk read-only"));
    fireEvent.click(screen.getByRole("button", { name: /月幕主图/ }));
    await waitFor(() => {
      const notices = useUiStore.getState().errorNotices;
      expect(notices).toHaveLength(1);
      expect(notices[0].severity).toBe("modal");
      expect(notices[0].title).toBe("应用横版主图失败");
      expect(notices[0].actions?.map((a) => a.label)).toEqual(["重试应用", "选择本地图片"]);
    });

    // Retry succeeds
    vi.spyOn(api.library, "patchGame").mockResolvedValueOnce({ ...gBase, backgroundPath: "D:\\ok.jpg" });
    await useUiStore.getState().runRecoveryAction(useUiStore.getState().errorNotices[0].id, 0);
    expect(useUiStore.getState().errorNotices).toHaveLength(0);
    expect(useLibraryStore.getState().gamesById["g1"].backgroundPath).toBe("D:\\ok.jpg");
  });

  it("MetadataCandidateModal & DetailSheetMetadataSection surface source diagnostics & modal recovery; MetadataQueueBanner renders expandable per-game failure details without modals", async () => {
    const { bus, emit } = createTestEventBus();
    setLauncherEventBus(bus);

    const api = createPreviewLauncherApi([gBase, gWishlist]);
    const searchSpy = vi.spyOn(api.metadata, "searchMetadataCandidates");
    // 1. All providers disabled
    searchSpy.mockRejectedValueOnce(new ApiError("所有基础资料源都已关闭，请至少开启一个来源", { code: "VALIDATION" }));

    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);
    useUiStore.getState().openMetadataPicker("g1", false);

    const metaModalView = render(<MetadataCandidateModal />);
    expect(await screen.findByText(/所有基础资料源均已关闭/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "检查资料源与代理设置" })).toBeInTheDocument();

    // 2. Partial failure + apply failure modal recovery
    searchSpy.mockImplementationOnce(async (gameId) => {
      emit("metadata:searchDiagnostics", {
        gameId,
        scope: "metadata",
        totalSources: 2,
        succeededSources: 1,
        failedSources: [{ source: "bangumi", status: "rate_limited", message: "请求限流" }]
      });
      return [
        {
          source: "vndb",
          sourceId: "v100",
          confidence: 0.96,
          title: "雪之恋 VNDB",
          originalTitle: "雪の恋",
          developer: "Studio A",
          releaseDate: "2024-01-01",
          descriptionPreview: "desc",
          coverUrl: ""
        }
      ];
    });
    fireEvent.click(screen.getByRole("button", { name: "搜索" }));
    expect(await screen.findByText(/1 个资料源响应失败：Bangumi（请求限流）/)).toBeInTheDocument();

    vi.spyOn(api.metadata, "applyMetadataPatch").mockRejectedValueOnce(new Error("network timeout"));
    fireEvent.click(screen.getByRole("button", { name: /雪之恋 VNDB/ }));
    await waitFor(() => {
      const n = useUiStore.getState().errorNotices[0];
      expect(n?.severity).toBe("modal");
      expect(n?.title).toBe("应用资料候选失败");
      expect(n?.actions?.map((a) => a.label)).toEqual(["重试应用", "检查资料源与代理设置", "手动编辑资料"]);
    });
    useUiStore.getState().dismissAllErrorNotices();
    metaModalView.unmount();

    // 3. DetailSheetMetadataSection retranslate failure gives actionable modal recovery
    vi.spyOn(api.metadata, "retranslateDescription").mockRejectedValueOnce(new Error("LLM 401 unauthorized"));
    const detailMetaView = render(<DetailSheetMetadataSection game={gBase} />);
    fireEvent.click(screen.getByRole("button", { name: "重新翻译" }));
    await waitFor(() => {
      const n = useUiStore.getState().errorNotices[0];
      expect(n?.severity).toBe("modal");
      expect(n?.title).toBe("重新翻译失败");
      expect(n?.actions?.map((a) => a.label)).toEqual(["重试翻译", "检查翻译与资料源设置", "手动编辑简介"]);
    });
    useUiStore.getState().dismissAllErrorNotices();
    detailMetaView.unmount();

    // 4. MetadataQueueBanner shows per-game failure details + single retry/manual match, zero modal bombs
    const enqueueSpy = vi.spyOn(api.metadata, "enqueueMetadata").mockResolvedValue({
      total: 2,
      processed: 1,
      autoCompleted: 1,
      review: 0,
      unmatched: 0,
      failed: 0,
      remaining: 1,
      pending: 1,
      processing: 0
    });
    vi.spyOn(api.metadata, "getMetadataQueue").mockResolvedValue({
      summary: {
        total: 2,
        processed: 1,
        autoCompleted: 1,
        review: 0,
        unmatched: 0,
        failed: 1,
        remaining: 1,
        pending: 1,
        processing: 0
      },
      tasks: [
        {
          id: "g1",
          gameId: "g1",
          status: "failed",
          error: { message: "VNDB 响应超时", code: "TIMEOUT" }
        }
      ]
    });
    useTaskStore.getState().setMetadataQueueSnapshot(
      {
        total: 2,
        processed: 2,
        autoCompleted: 1,
        review: 0,
        unmatched: 0,
        failed: 1,
        remaining: 0,
        pending: 0,
        processing: 0
      },
      [
        {
          id: "g1",
          gameId: "g1",
          status: "failed",
          error: { message: "VNDB 响应超时", code: "TIMEOUT" }
        }
      ]
    );

    render(<MetadataQueueBanner />);
    expect(useUiStore.getState().errorNotices).toHaveLength(0);
    const list = screen.getByRole("list", { name: "资料匹配失败明细" });
    expect(within(list).getByText("雪之恋")).toBeInTheDocument();
    expect(within(list).getByText("VNDB 响应超时")).toBeInTheDocument();

    fireEvent.click(within(list).getByRole("button", { name: "重试" }));
    await waitFor(() => expect(enqueueSpy).toHaveBeenCalledWith(["g1"]));

    fireEvent.click(within(list).getByRole("button", { name: "手动匹配" }));
    expect(useUiStore.getState().metadataPickerGameId).toBe("g1");
    expect(useUiStore.getState().isMetadataReviewMode).toBe(false);
    expect(screen.getByRole("button", { name: "检查资料源设置" })).toBeInTheDocument();
  });

  it("BulkImportModal handles empty scan (0 candidates & 0 items), enqueueMetadata error recovery, ISO release failure & Steam Web API privacy recovery", async () => {
    const api = createPreviewLauncherApi([gBase]);
    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);

    // 1. Empty folder scan (0 candidates & 0 items) must NOT stay silent
    vi.spyOn(api.import, "pickFolder").mockResolvedValueOnce("D:\\EmptyFolder");
    vi.spyOn(api.import, "scanLaunchCandidates").mockResolvedValueOnce({
      rootPath: "D:\\EmptyFolder",
      scannedFiles: 18,
      skippedLinks: 1,
      skippedDirectories: 0,
      limitReached: false,
      candidates: [],
      items: []
    });

    const bulkView = render(<BulkImportManager />);
    await act(async () => {
      useUiStore.getState().setIsImportMenuOpen(true);
    });
    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: /批量导入文件夹/ }));
    });

    expect(await screen.findByText(/已扫描 18 个文件、0 个目录/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "放宽深度重新扫描" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "手动选择单个启动文件" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "换个目录" })).toBeInTheDocument();

    // 2. Single-file import when enqueueMetadata rejects must surface modal recovery instead of console.warn swallow
    vi.spyOn(api.import, "pickLaunchFile").mockResolvedValueOnce({
      title: "NewVN",
      executablePath: "D:\\NewVN\\game.exe",
      installPath: "D:\\NewVN",
      workingDirectory: "D:\\NewVN"
    });
    vi.spyOn(api.import, "importGames").mockResolvedValueOnce([
      { id: "g-new", title: "NewVN", executablePath: "D:\\NewVN\\game.exe" }
    ]);
    vi.spyOn(api.metadata, "enqueueMetadata").mockRejectedValueOnce(new Error("queue sqlite busy"));

    fireEvent.click(screen.getByRole("button", { name: "手动选择单个启动文件" }));
    await waitFor(() => {
      const n = useUiStore.getState().errorNotices.find((item) => item.title === "加入后台资料匹配队列失败");
      expect(n?.severity).toBe("modal");
      expect(n?.actions?.[0]?.label).toBe("重试资料匹配");
    });
    useUiStore.getState().dismissAllErrorNotices();

    // 3. ISO close when releaseIso returns { released: false } surfaces modal notice with retry
    vi.spyOn(api.import, "pickIsoFile").mockResolvedValueOnce("D:\\ISOs\\disc.iso");
    vi.spyOn(api.integration, "mountIso").mockResolvedValueOnce({
      leaseId: "lease-lock",
      imagePath: "D:\\ISOs\\disc.iso",
      mountedByUs: true,
      volumes: [{ index: 0, driveLetter: "H", label: "DISC", fileSystem: "ISO9660", rootPath: "H:\\" }],
      entries: [],
      listingTruncated: false,
      warnings: [],
      purpose: "game",
      shouldRecordPlayTime: true
    });
    vi.spyOn(api.integration, "releaseIso").mockResolvedValueOnce({
      released: false,
      blocked: true,
      retryScheduled: true,
      reason: "文件资源管理器正在占用虚拟光驱"
    });

    await act(async () => {
      useUiStore.getState().setIsImportMenuOpen(true);
    });
    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: /导入 ISO 镜像/ }));
    });
    await screen.findByText("检查 ISO 镜像");
    fireEvent.click(screen.getByRole("button", { name: "取消并卸载" }));

    await waitFor(() => {
      const n = useUiStore.getState().errorNotices.find((item) => item.title === "释放虚拟光驱租约失败");
      expect(n?.severity).toBe("modal");
      expect(n?.actions?.[0]?.label).toBe("重试卸载虚拟光驱");
    });
    useUiStore.getState().dismissAllErrorNotices();
    bulkView.unmount();

    // 4. SteamImportModal Web API key/privacy error shows actionable recovery buttons
    vi.spyOn(api.import, "fetchSteamOwnedGames").mockRejectedValueOnce(
      new ApiError("Steam API Key 无效或无权访问该库（请检查隐私设置）", { code: "VALIDATION" })
    );
    useUiStore.getState().setIsSteamImportOpen(true);
    render(<SteamImportModal />);

    fireEvent.click(screen.getByRole("tab", { name: /Web API Key/ }));
    fireEvent.change(screen.getByLabelText("SteamID"), { target: { value: "76561198000000000" } });
    fireEvent.change(screen.getByLabelText("Steam Web API Key"), { target: { value: "bad-key" } });
    fireEvent.click(screen.getByRole("button", { name: "拉取全库" }));

    expect(await screen.findByText(/Steam Web API Key 无效、SteamID 有误或个人资料「游戏详情」未设为公开/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "重新拉取" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "检查 API Key 与隐私设置" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "切换到本机免 Key 扫描" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "改用本地目录导入" })).toBeInTheDocument();
  });

  it("enforces cross-entry guards: BatchActionBar blocks unconfigured LE/Magpie, CategoriesOverlay recovers orphaned shelf, ContextMenu/themes guard wishlist games & Discover surfaces load error", async () => {
    const api = createPreviewLauncherApi([gBase, gWishlist]);
    vi.spyOn(api.integration, "getEnhancementTools").mockResolvedValue([
      {
        id: "localeEmulator",
        name: "Locale Emulator",
        version: "2.5.0.1",
        sourceUrl: "",
        license: "MIT",
        executable: "LEProc.exe",
        status: "not-installed",
        executablePath: null,
        reused: false
      },
      {
        id: "magpie",
        name: "Magpie",
        version: "0.12.1",
        sourceUrl: "",
        license: "GPL",
        executable: "Magpie.exe",
        status: "not-installed",
        executablePath: null,
        reused: false
      }
    ]);
    const patchSpy = vi.spyOn(api.library, "patchGame");

    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);

    // 1. Orphaned shelf auto-recovers back to "all" instead of leaving UI stuck empty
    useFilterStore.getState().selectCollectionScope("shelf", "deleted-shelf-id");
    useUiStore.getState().setIsCategoriesOpen(true);
    const catView = render(<CategoriesOverlay />);
    await waitFor(() => {
      expect(useFilterStore.getState().collectionScope).toBe("all");
      expect(useFilterStore.getState().collectionBookshelfId).toBe("");
    });

    // 2. BatchActionBar must NOT enable LE when not-installed
    fireEvent.click(screen.getByRole("button", { name: "批量管理" }));
    fireEvent.click(screen.getByRole("button", { name: "全选当前结果" }));
    fireEvent.click(screen.getByRole("button", { name: /批量更多/ }));
    fireEvent.change(screen.getByLabelText("批量启动增强"), { target: { value: "le-on" } });
    fireEvent.click(screen.getByRole("button", { name: "应用" }));

    await waitFor(() => {
      const n = useUiStore.getState().errorNotices.find((item) => item.code === "batch-missing-localeEmulator");
      expect(n?.severity).toBe("modal");
      expect(n?.actions?.[0]?.label).toBe("前往设置配置工具");
    });
    expect(patchSpy).not.toHaveBeenCalled();
    useUiStore.getState().dismissAllErrorNotices();
    catView.unmount();

    // 3. ContextMenu on virtual wishlist game shows "绑定启动文件" instead of broken "启动"
    useUiStore.getState().openContextMenu("g-wish", 20, 20);
    const ctxView = render(<ContextMenu />);
    expect(screen.queryByRole("menuitem", { name: "启动" })).toBeNull();
    fireEvent.click(screen.getByRole("menuitem", { name: "绑定启动文件" }));
    expect(useUiStore.getState().editingGameId).toBe("g-wish");
    useUiStore.getState().closeEditor();
    ctxView.unmount();

    // 4. All 6 theme layouts route primary button on virtual wishlist game to editor instead of crashing launch
    const launchSpy = vi.spyOn(api.session, "launchGame");
    useFilterStore.getState().selectCollectionScope("wishlist");
    useFilterStore.getState().setSelectedId("g-wish");
    for (const themeId of ["cinema", "editorial", "arcade", "atelier", "monolux", "aurora"] as ThemeId[]) {
      useUiStore.getState().setActiveTheme(themeId);
      const tView = render(<ThemeHost />);
      const bindBtn = await screen.findByTitle("绑定启动文件", {}, { timeout: 4000 });
      fireEvent.click(bindBtn);
      expect(useUiStore.getState().editingGameId).toBe("g-wish");
      useUiStore.getState().closeEditor();
      tView.unmount();
    }
    expect(launchSpy).not.toHaveBeenCalled();

    // 5. DiscoverModal clears stale items on page/source fetch failure and offers Retry
    const feedSpy = vi.spyOn(api.metadata, "fetchDiscoverFeed");
    feedSpy.mockResolvedValueOnce({
      source: "ymgal",
      mode: "recent",
      page: 1,
      hasMore: true,
      cached: false,
      fetchedAt: "2026-12-04T00:00:00Z",
      items: [
        {
          source: "ymgal",
          sourceId: "ym-1",
          title: "旧发现条目",
          officialUrl: "https://www.ymgal.games/GA1"
        }
      ]
    });
    feedSpy.mockRejectedValueOnce(new Error("discover feed timeout"));
    useUiStore.getState().setIsDiscoverOpen(true);
    render(<DiscoverModal />);
    expect(await screen.findByText("旧发现条目")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "下一页" }));
    expect(await screen.findByText(/discover feed timeout/)).toBeInTheDocument();
    expect(screen.queryByText("旧发现条目")).toBeNull();
    expect(screen.getByRole("button", { name: "重试" })).toBeInTheDocument();
  });

  it("QA Round-1 regressions: does not misclassify auth/empty diagnostics as disabled, checks translationStatus on retranslate, and captures Escape on BulkImportModal above App", async () => {
    const { bus, emit } = createTestEventBus();
    setLauncherEventBus(bus);

    const api = createPreviewLauncherApi([gBase]);
    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);

    // 1. MetadataCandidateModal: ErrValidation:provider_auth_failed must NOT claim all sources disabled
    const searchSpy = vi.spyOn(api.metadata, "searchMetadataCandidates");
    searchSpy.mockRejectedValueOnce(
      new ApiError("资料源鉴权失败 (401/403)", { code: "VALIDATION", kind: "provider_auth_failed" })
    );
    useUiStore.getState().openMetadataPicker("g1", false);
    const metaView = render(<MetadataCandidateModal />);
    expect(await screen.findByText(/资料源鉴权失败 \(401\/403\)/)).toBeInTheDocument();
    expect(screen.queryByText(/所有基础资料源均已关闭/)).toBeNull();
    expect(screen.getByRole("button", { name: "重试搜索" })).toBeInTheDocument();

    // Empty query totalSources === 0 without disabled status falls back to genuine no-match
    searchSpy.mockImplementationOnce(async (gameId) => {
      emit("metadata:searchDiagnostics", {
        gameId,
        scope: "metadata",
        totalSources: 0,
        succeededSources: 0,
        failedSources: []
      });
      return [];
    });
    fireEvent.click(screen.getByRole("button", { name: "搜索" }));
    expect(await screen.findByText(/没有找到匹配的作品资料/)).toBeInTheDocument();
    expect(screen.queryByText(/所有基础资料源均已关闭/)).toBeNull();
    metaView.unmount();
    useUiStore.getState().closeMetadataPicker();

    // 2. CoverPickerModal: totalSources === 0 without disabled does NOT claim all sources disabled; provider_disabled DOES
    const coverSpy = vi.spyOn(api.cover, "findCoverCandidates");
    coverSpy.mockImplementationOnce(async (gameId) => {
      emit("cover:searchDiagnostics", {
        gameId,
        scope: "cover",
        totalSources: 0,
        succeededSources: 0,
        failedSources: []
      });
      return [];
    });
    useUiStore.getState().openCoverPicker("g1");
    const coverView = render(<CoverPickerModal />);
    expect(await screen.findByText(/没有找到可用的图片/)).toBeInTheDocument();
    expect(screen.queryByText(/所有图片资料源均已关闭/)).toBeNull();

    coverSpy.mockRejectedValueOnce(
      new ApiError("所有图片资料源均已关闭", { code: "VALIDATION", kind: "provider_disabled" })
    );
    fireEvent.click(screen.getByRole("button", { name: "重新搜索" }));
    expect(await screen.findByText(/所有图片资料源均已关闭/)).toBeInTheDocument();
    coverView.unmount();
    useUiStore.getState().closeCoverPicker();

    // 3. DetailSheetMetadataSection: translationStatus === "failed" triggers modal fault instead of false success toast
    const retransSpy = vi.spyOn(api.metadata, "retranslateDescription");
    retransSpy.mockResolvedValueOnce({ ...gBase, translationStatus: "failed" });
    const detMetaView = render(<DetailSheetMetadataSection game={gBase} />);
    fireEvent.click(screen.getByRole("button", { name: "重新翻译" }));
    await waitFor(() => {
      const n = useUiStore.getState().errorNotices.find((item) => item.title === "重新翻译失败");
      expect(n?.severity).toBe("modal");
    });
    expect(useUiStore.getState().toastNotice).not.toBe("简介翻译已更新");
    useUiStore.getState().dismissAllErrorNotices();

    retransSpy.mockResolvedValueOnce({ ...gBase, translationStatus: "partial" });
    fireEvent.click(screen.getByRole("button", { name: "重新翻译" }));
    await waitFor(() => {
      expect(useUiStore.getState().toastNotice).toBe("部分简介翻译完成，未成功部分保留原文");
    });
    detMetaView.unmount();

    // 4. BulkImportModal mounted inside real <App /> captures Escape without closing underlying DetailSheet
    const appView = render(<App />);
    await waitFor(() => expect(useLibraryStore.getState().hydrated).toBe(true));
    act(() => {
      useFilterStore.getState().setSelectedId("g1");
      useUiStore.getState().setIsInfoOpen(true);
      useTaskStore.getState().finishBulkScan({
        rootPath: "D:\\EmptyScan",
        scannedFiles: 3,
        skippedLinks: 0,
        skippedDirectories: 0,
        limitReached: false,
        candidates: [],
        items: []
      });
    });
    expect(await screen.findByText("批量导入扫描结果")).toBeInTheDocument();
    fireEvent.keyDown(window, { key: "Escape" });
    await waitFor(() => {
      expect(useTaskStore.getState().bulkScan.result).toBeNull();
    });
    expect(useUiStore.getState().isInfoOpen).toBe(true);
    appView.unmount();
  });
});
