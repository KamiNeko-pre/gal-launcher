import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import App from "../App";
import { createPreviewLauncherApi, resetLauncherApi, setLauncherApi } from "../api/client";
import type { Game } from "../domain/types";
import { useFilterStore } from "../stores/filterStore";
import { useLibraryStore } from "../stores/libraryStore";
import { useSessionStore } from "../stores/sessionStore";
import { useTaskStore } from "../stores/taskStore";
import { useUiStore } from "../stores/uiStore";
import { MetadataQueueBanner } from "./bulk-import/MetadataQueueBanner";
import { CategoriesOverlay } from "./categories-overlay/CategoriesOverlay";
import { ContextMenu } from "./context-menu/ContextMenu";
import { CoverPickerModal } from "./cover-picker/CoverPickerModal";
import { SettingsModal } from "./settings/SettingsModal";
import { TrashModal } from "./trash-backup/TrashModal";

const sampleGame: Game = {
  id: "g1",
  title: "命运石之门",
  developer: "5pb.",
  status: "进行中",
  tags: ["科幻"],
  installPath: "D:\\Games\\sg",
  executablePath: "D:\\Games\\sg\\sg.exe"
};

describe("i5 features: cover-picker, categories, context-menu, trash, settings & gamepad", () => {
  beforeEach(() => {
    useLibraryStore.getState().reset();
    useFilterStore.getState().reset();
    useSessionStore.getState().reset();
    useTaskStore.getState().reset();
    useUiStore.getState().reset();
    resetLauncherApi();
  });

  afterEach(() => {
    resetLauncherApi();
  });

  it("cover-picker handles zero-results recovery and broken image fallback without legacy provider tab button", async () => {
    const api = createPreviewLauncherApi([sampleGame]);
    const findSpy = vi.spyOn(api.cover, "findCoverCandidates").mockResolvedValueOnce([]);
    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);
    useUiStore.getState().openCoverPicker("g1");

    render(
      <>
        <CoverPickerModal />
        <SettingsModal />
      </>
    );

    await waitFor(() => {
      expect(screen.getByText(/没有找到可用的图片/)).toBeInTheDocument();
    });
    expect(screen.queryByRole("button", { name: "图片来源设置" })).toBeNull();

    // Re-open with broken candidate -> disabled card
    findSpy.mockResolvedValueOnce([
      {
        id: "c1",
        title: "broken",
        source: "VNDB封面",
        path: "D:\\bad.jpg",
        width: 1280,
        height: 720,
        score: 0.9,
        reason: "匹配"
      }
    ]);
    act(() => {
      useUiStore.getState().closeCoverPicker();
    });
    act(() => {
      useUiStore.getState().openCoverPicker("g1");
    });
    const img = await screen.findByAltText("VNDB封面候选图片");
    fireEvent.error(img);
    expect(screen.getAllByText(/图片无法显示/).length).toBeGreaterThan(0);
  });

  it("wires every context menu action to real store/API commands", async () => {
    const api = createPreviewLauncherApi([sampleGame]);
    const openPathSpy = vi.spyOn(api.window, "openPath").mockResolvedValue();
    const softDeleteSpy = vi.spyOn(api.backup, "softDeleteGames").mockResolvedValue({
      removed: [{ id: "g1", game: sampleGame, removedAt: "2026-10-01T00:00:00Z", expiresAt: "2026-10-31T00:00:00Z" }],
      skipped: [],
      missing: [],
      recentlyRemoved: [{ id: "g1", game: sampleGame, removedAt: "2026-10-01T00:00:00Z", expiresAt: "2026-10-31T00:00:00Z" }]
    });
    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);

    render(<ContextMenu />);

    // Open install folder
    act(() => useUiStore.getState().openContextMenu("g1", 10, 20));
    fireEvent.click(screen.getByRole("menuitem", { name: /打开安装目录/ }));
    expect(openPathSpy).toHaveBeenCalledWith("D:\\Games\\sg");

    // Change status
    act(() => useUiStore.getState().openContextMenu("g1", 10, 20));
    fireEvent.click(screen.getByRole("menuitem", { name: "已通关" }));
    await waitFor(() => {
      expect(useLibraryStore.getState().gamesById["g1"].status).toBe("已通关");
    });

    // Open editor, cover picker, categories
    act(() => useUiStore.getState().openContextMenu("g1", 10, 20));
    fireEvent.click(screen.getByRole("menuitem", { name: /编辑资料/ }));
    expect(useUiStore.getState().editingGameId).toBe("g1");

    act(() => useUiStore.getState().openContextMenu("g1", 10, 20));
    fireEvent.click(screen.getByRole("menuitem", { name: /更换封面/ }));
    expect(useUiStore.getState().isCoverPickerOpen).toBe(true);

    act(() => useUiStore.getState().openContextMenu("g1", 10, 20));
    fireEvent.click(screen.getByRole("menuitem", { name: /管理书架与标签/ }));
    expect(useUiStore.getState().isCategoriesOpen).toBe(true);

    // Move to trash
    act(() => useUiStore.getState().openContextMenu("g1", 10, 20));
    fireEvent.click(screen.getByRole("menuitem", { name: /移入最近移除/ }));
    await waitFor(() => {
      expect(softDeleteSpy).toHaveBeenCalledWith(["g1"], "context-menu");
    });
  });

  it("categories-overlay creates shelf and assigns games; trash-backup restores removed games", async () => {
    const api = createPreviewLauncherApi([sampleGame]);
    vi.spyOn(api.backup, "listRecentlyRemoved").mockResolvedValue([
      { id: "g2", game: { id: "g2", title: "CLANNAD" }, removedAt: "2026-10-01T00:00:00Z", expiresAt: "2026-10-31T00:00:00Z" }
    ]);
    vi.spyOn(api.backup, "restoreGames").mockResolvedValue({
      restored: [{ id: "g2", title: "CLANNAD" }],
      expired: [],
      conflicts: [],
      unavailable: [],
      recentlyRemoved: []
    });
    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);
    useUiStore.getState().setIsCategoriesOpen(true);

    render(
      <>
        <CategoriesOverlay />
        <TrashModal />
      </>
    );

    fireEvent.click(screen.getAllByRole("button", { name: "新建分类" })[0]);
    fireEvent.change(screen.getByLabelText("分类名称"), { target: { value: "神作收藏" } });
    fireEvent.click(screen.getByRole("button", { name: "创建并选游戏" }));

    await waitFor(() => {
      expect(useLibraryStore.getState().bookshelves.some((s) => s.name === "神作收藏")).toBe(true);
    });

    // Open trash modal and restore CLANNAD
    act(() => {
      useUiStore.getState().setIsCategoriesOpen(false);
      useUiStore.getState().setIsTrashOpen(true);
    });
    const restoreBtn = await screen.findByRole("button", { name: "恢复" });
    fireEvent.click(restoreBtn);
    await waitFor(() => {
      expect(useLibraryStore.getState().gamesById["g2"]?.title).toBe("CLANNAD");
    });
  });

  it("settings renders 3 clean tabs without providers tab, removes per-game provider-title toggle, and updates display language", async () => {
    const api = createPreviewLauncherApi([sampleGame]);
    const setPrefSpy = vi.spyOn(api.window, "setMachinePreferences");
    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);
    useFilterStore.getState().setSelectedId("g1");
    useUiStore.getState().setIsThemeOpen(true);

    render(<SettingsModal />);

    // 3 clean tabs (providers tab removed for upcoming plugin marketplace) & per-game preferProviderName switch is NOT in global settings
    expect(screen.getByRole("tab", { name: "外观与主题" })).toBeInTheDocument();
    expect(screen.queryByRole("tab", { name: "资料源与封面" })).toBeNull();
    expect(screen.getByRole("tab", { name: "增强工具" })).toBeInTheDocument();
    expect(screen.getByRole("tab", { name: "数据与备份" })).toBeInTheDocument();
    expect(screen.queryByText(/当前作品优先显示资料源标题/)).toBeNull();

    // Update display language on Appearance tab
    fireEvent.change(screen.getByLabelText("标题显示语言"), { target: { value: "original" } });
    expect(useFilterStore.getState().displayTitlePreference).toBe("original");
    expect(setPrefSpy).toHaveBeenCalledWith({ displayLanguage: "original" });

    // Switch to Data & Backup tab and trigger remote cover archival action
    fireEvent.click(screen.getByRole("tab", { name: "数据与备份" }));
    expect(screen.getByRole("button", { name: /导出备份/ })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /恢复备份/ })).toBeInTheDocument();

    const archiveSpy = vi.spyOn(api.cover, "archiveRemoteCovers").mockResolvedValue({
      archived: 3,
      failed: 0,
      updatedGames: 2
    });
    fireEvent.click(await screen.findByRole("button", { name: "归档外链封面到本地" }));
    await waitFor(() => {
      expect(archiveSpy).toHaveBeenCalledTimes(1);
    });
  });

  it("clamps context menu inside viewport bounds and supports streamlined batch bar, inline rename/delete, and no native prompt/confirm", async () => {
    const api = createPreviewLauncherApi([
      sampleGame,
      { id: "g2", title: "CLANNAD", status: "未开始", tags: ["催泪"] }
    ]);
    const enqueueSpy = vi.spyOn(api.metadata, "enqueueMetadata");
    const softDeleteSpy = vi.spyOn(api.backup, "softDeleteGames").mockResolvedValue({
      removed: [],
      skipped: [],
      missing: [],
      recentlyRemoved: []
    });
    const promptSpy = vi.spyOn(window, "prompt");
    const confirmSpy = vi.spyOn(window, "confirm");
    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);
    const createdShelf = await useLibraryStore.getState().createBookshelf("临时书架");

    // 1. ContextMenu viewport clamping
    Object.defineProperty(window, "innerWidth", { value: 1280, configurable: true });
    Object.defineProperty(window, "innerHeight", { value: 720, configurable: true });
    const rectSpy = vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockReturnValue({
      width: 220,
      height: 380,
      top: 0,
      left: 0,
      right: 220,
      bottom: 380,
      x: 0,
      y: 0,
      toJSON: () => ({})
    });
    useUiStore.getState().openContextMenu("g1", 1250, 700);
    const { unmount } = render(<ContextMenu />);
    const menu = screen.getByRole("menu");
    expect(parseInt(menu.style.left, 10) + 220).toBeLessThanOrEqual(1280 - 8);
    expect(parseInt(menu.style.top, 10) + 380).toBeLessThanOrEqual(720 - 8);
    rectSpy.mockRestore();
    unmount();

    // 2. CategoriesOverlay inline rename/delete + streamlined BatchActionBar
    useFilterStore.getState().selectCollectionScope("shelf", createdShelf.id);
    useUiStore.getState().setIsCategoriesOpen(true);
    render(<CategoriesOverlay />);

    // Inline rename without window.prompt
    fireEvent.click(screen.getByRole("button", { name: "重命名分类" }));
    fireEvent.change(screen.getByRole("textbox", { name: "重命名分类" }), { target: { value: "已改名书架" } });
    fireEvent.click(screen.getByRole("button", { name: "保存名称" }));
    await waitFor(() => {
      expect(useLibraryStore.getState().bookshelves.some((s) => s.name === "已改名书架")).toBe(true);
    });

    // Inline delete without window.confirm
    fireEvent.click(screen.getByRole("button", { name: "删除分类" }));
    fireEvent.click(screen.getByRole("button", { name: "确认删除" }));
    await waitFor(() => {
      expect(useLibraryStore.getState().bookshelves).toHaveLength(0);
    });

    // Batch status applies immediately on select change
    fireEvent.click(screen.getByRole("button", { name: "批量管理" }));
    fireEvent.click(screen.getByRole("button", { name: "全选当前结果" }));
    expect(screen.getByText("已选 2 部")).toBeInTheDocument();

    fireEvent.change(screen.getByLabelText("批量状态"), { target: { value: "已通关" } });
    await waitFor(() => {
      expect(useLibraryStore.getState().gamesById["g1"]?.status).toBe("已通关");
      expect(useLibraryStore.getState().gamesById["g2"]?.status).toBe("已通关");
    });

    // Batch more panel exposes batch metadata scraping
    fireEvent.click(screen.getByRole("button", { name: "全选当前结果" }));
    fireEvent.click(screen.getByRole("button", { name: /批量更多/ }));
    fireEvent.click(screen.getByRole("button", { name: /批量刮削资料/ }));
    await waitFor(() => {
      expect(enqueueSpy).toHaveBeenCalledWith(expect.arrayContaining(["g1", "g2"]));
    });

    // Inline batch trash confirmation without window.confirm
    fireEvent.click(screen.getByRole("button", { name: "全选当前结果" }));
    fireEvent.click(screen.getByRole("button", { name: /移入最近移除/ }));
    fireEvent.click(screen.getByRole("button", { name: "确认移入" }));
    await waitFor(() => {
      expect(softDeleteSpy).toHaveBeenCalledWith(expect.arrayContaining(["g1", "g2"]), "batch-organize");
    });

    expect(promptSpy).not.toHaveBeenCalled();
    expect(confirmSpy).not.toHaveBeenCalled();
    promptSpy.mockRestore();
    confirmSpy.mockRestore();
  });

  it("MetadataQueueBanner surfaces background scraping progress, review action, and retry failures on main screen", async () => {
    const api = createPreviewLauncherApi([sampleGame]);
    const retrySpy = vi.spyOn(api.metadata, "retryMetadataFailures").mockResolvedValue(["g1"]);
    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);

    useTaskStore.getState().setMetadataQueueSnapshot(
      {
        total: 3,
        processed: 2,
        autoCompleted: 0,
        review: 1,
        unmatched: 0,
        failed: 1,
        remaining: 1,
        pending: 0,
        processing: 1
      },
      [
        { id: "t1", gameId: "g1", status: "review" },
        { id: "t2", gameId: "g2", status: "failed" }
      ]
    );

    render(<MetadataQueueBanner />);
    expect(screen.getByText(/正在匹配资料 \(2\/3\)/)).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: /确认待匹配 \(1\)/ }));
    expect(useUiStore.getState().metadataPickerGameId).toBe("g1");
    expect(useUiStore.getState().isMetadataReviewMode).toBe(true);

    fireEvent.click(screen.getByRole("button", { name: /重试失败 \(1\)/ }));
    await waitFor(() => {
      expect(retrySpy).toHaveBeenCalledTimes(1);
    });
  });

  it("App persists collectionScope changes via setMachinePreferences and focuses search on '/' shortcut outside inputs", async () => {
    const api = createPreviewLauncherApi([sampleGame]);
    const setPrefSpy = vi.spyOn(api.window, "setMachinePreferences");
    setLauncherApi(api);

    render(<App />);
    await waitFor(() => {
      expect(useLibraryStore.getState().hydrated).toBe(true);
    });

    // '/' shortcut focuses search box when not in an editable input
    const searchInput = await screen.findByPlaceholderText("搜索标题、会社、标签");
    expect(document.activeElement).not.toBe(searchInput);
    fireEvent.keyDown(window, { key: "/" });
    expect(document.activeElement).toBe(searchInput);

    // Changing collection scope persists back to setMachinePreferences
    fireEvent.change(screen.getByLabelText("当前游戏分类"), { target: { value: "unfiled" } });
    await waitFor(() => {
      expect(setPrefSpy).toHaveBeenCalledWith({
        collectionScope: "unfiled",
        collectionBookshelfId: ""
      });
    });
  });

  it("mounts App end-to-end and supports spatial arrow & gamepad navigation + recovery notices", async () => {
    const api = createPreviewLauncherApi([
      sampleGame,
      { id: "g2", title: "魔法使之夜" }
    ]);
    vi.spyOn(api.session, "launchGame").mockResolvedValue({
      launched: false,
      reason: "missing-working-directory",
      details: "工作目录不存在"
    });
    setLauncherApi(api);

    const { container } = render(<App />);

    await waitFor(() => {
      expect(screen.getByRole("button", { name: "启动" })).toBeInTheDocument();
      expect(container.querySelectorAll(".shelf-card")).toHaveLength(2);
    });

    // Real spatial keyboard ArrowRight navigation moves focus/selection to second card
    const cards = Array.from(container.querySelectorAll<HTMLElement>(".shelf-card"));
    cards.forEach((el, idx) => {
      el.getBoundingClientRect = () =>
        ({ left: idx * 200, top: 400, right: idx * 200 + 150, bottom: 600, width: 150, height: 200 } as DOMRect);
    });
    cards[0].focus();
    await act(async () => {
      fireEvent.keyDown(window, { key: "ArrowRight" });
    });
    expect(useFilterStore.getState().selectedId).toBe("g2");

    // Launch failure renders actionable recovery bar to open editor
    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: "启动" }));
    });
    const fixBtn = await screen.findByRole("button", { name: "修复工作目录" });
    await act(async () => {
      fireEvent.click(fixBtn);
    });
    expect(await screen.findByText("编辑资料")).toBeInTheDocument();
  });
});
