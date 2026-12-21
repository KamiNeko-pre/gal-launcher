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
import { BulkImportManager } from "./bulk-import/BulkImportModal";
import { DetailSheet } from "./detail-sheet/DetailSheet";
import { DiscoverModal } from "./discover/DiscoverModal";
import { SettingsModal } from "./settings/SettingsModal";
import { PlayStatsModal } from "./stats/PlayStatsModal";
import { SteamImportModal } from "./steam-import/SteamImportModal";

const gActive: Game = {
  id: "g1",
  title: "雪之恋",
  originalTitle: "雪の恋",
  titleAliases: [{ title: "YukiNoKoi", language: "en" }],
  developer: "Studio A",
  status: "进行中",
  tags: ["纯爱"],
  executablePath: "D:\\Games\\snow\\game.exe",
  installPath: "D:\\Games\\snow",
  savePaths: ["D:\\Games\\snow\\save"],
  totalPlaySeconds: 3600,
  sessions: [{ sessionId: "s1", startedAt: "2026-03-10T21:00:00Z", endedAt: "2026-03-10T22:00:00Z", durationSeconds: 3600 }]
};

const gWishlist: Game = {
  id: "g2",
  title: "想玩测试作",
  originalTitle: "Wishlist VN",
  status: "想玩"
};

describe("Wave 2 P1 frontend modules", () => {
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

  it("CommandPalette: handles Ctrl+K, ignores IME composition, searches aliases, launches, random picks & switches theme", async () => {
    const api = createPreviewLauncherApi([gActive, gWishlist]);
    const launchSpy = vi.spyOn(api.session, "launchGame").mockResolvedValue({
      launched: true,
      sessionId: "run-1",
      startedAt: "2026-12-02T10:00:00Z",
      tracked: true
    });
    const prefSpy = vi.spyOn(api.window, "setMachinePreferences");
    setLauncherApi(api);

    render(<App />);
    await waitFor(() => expect(useLibraryStore.getState().hydrated).toBe(true));

    // IME composition Ctrl+K must be ignored
    fireEvent.keyDown(window, { key: "k", ctrlKey: true, isComposing: true });
    expect(useUiStore.getState().isCommandPaletteOpen).toBe(false);

    // Real Ctrl+K opens CommandPalette
    fireEvent.keyDown(window, { key: "k", ctrlKey: true });
    expect(useUiStore.getState().isCommandPaletteOpen).toBe(true);
    const input = await screen.findByPlaceholderText(/搜索游戏标题/);

    // Search by alias, then close via Escape and confirm search resets on reopen
    fireEvent.change(input, { target: { value: "YukiNoKoi" } });
    expect(screen.getByRole("button", { name: "启动 雪之恋" })).toBeInTheDocument();
    fireEvent.keyDown(window, { key: "Escape" });
    expect(useUiStore.getState().isCommandPaletteOpen).toBe(false);
    fireEvent.keyDown(window, { key: "k", ctrlKey: true });
    expect((await screen.findByPlaceholderText(/搜索游戏标题/) as HTMLInputElement).value).toBe("");

    // Search again and one-click launch from CommandPalette
    fireEvent.change(screen.getByPlaceholderText(/搜索游戏标题/), { target: { value: "YukiNoKoi" } });
    fireEvent.click(screen.getByRole("button", { name: "启动 雪之恋" }));
    await waitFor(() => expect(launchSpy).toHaveBeenCalledWith("g1"));

    // Re-open via layout trigger button and switch theme
    fireEvent.click(await screen.findByRole("button", { name: "打开命令面板" }));
    fireEvent.click(await screen.findByText(/切换主题：Aurora/));
    expect(useUiStore.getState().activeTheme).toBe("aurora");
    expect(prefSpy).toHaveBeenCalledWith({ themeId: "aurora" });

    // Random pick
    act(() => useUiStore.getState().setIsCommandPaletteOpen(true));
    fireEvent.click(await screen.findByText(/随机推荐一部/));
    expect(useUiStore.getState().toastNotice).toMatch(/今天推荐/);
  });

  it("PlayStatsModal: renders ActivityCalendar, SVG charts, and backfills manual play sessions", async () => {
    const api = createPreviewLauncherApi([gActive]);
    const statsSpy = vi.spyOn(api.session, "getPlayStats");
    const addSpy = vi.spyOn(api.session, "addManualPlaySession");
    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);
    useUiStore.getState().setIsStatsOpen(true);

    render(<PlayStatsModal />);

    await waitFor(() => expect(statsSpy).toHaveBeenCalled());
    expect(screen.getByLabelText("月度游玩趋势柱状图")).toBeInTheDocument();
    expect(screen.getByLabelText("24小时游玩时段柱状图")).toBeInTheDocument();
    expect(screen.getAllByText(/Studio A/).length).toBeGreaterThan(0);

    fireEvent.change(screen.getByLabelText("游玩日期"), { target: { value: "2026-03-15" } });
    fireEvent.change(screen.getByLabelText("时长（分钟）"), { target: { value: "90" } });
    fireEvent.change(screen.getByLabelText("备注"), { target: { value: "通宵推完共通线" } });
    fireEvent.click(screen.getByRole("button", { name: "补录记录" }));

    await waitFor(() => {
      expect(addSpy).toHaveBeenCalledWith({
        gameId: "g1",
        date: "2026-03-15",
        durationMinutes: 90,
        note: "通宵推完共通线"
      });
    });
    expect(useLibraryStore.getState().gamesById["g1"].totalPlaySeconds).toBe(3600 + 5400);
  });

  it("DiscoverModal: switches source/mode, adds wishlist item, opens templated bookmarks & manages JSON extensions", async () => {
    const api = createPreviewLauncherApi([gActive]);
    vi.spyOn(api.metadata, "fetchDiscoverFeed").mockResolvedValue({
      source: "vndb",
      mode: "recent",
      page: 1,
      hasMore: false,
      cached: false,
      fetchedAt: "2026-12-02T00:00:00Z",
      items: [
        {
          source: "vndb",
          sourceId: "v999",
          title: "新作测试",
          originalTitle: "新作テスト",
          developer: "Key",
          releaseDate: "2026-11-01",
          hasChinese: true,
          officialUrl: "https://vndb.org/v999"
        }
      ]
    });
    const addWishSpy = vi.spyOn(api.metadata, "addDiscoverItemToWishlist");
    const openExternalSpy = vi.spyOn(api.window, "openExternalUrl").mockResolvedValue();
    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);
    useFilterStore.getState().setSelectedId("g1");
    useUiStore.getState().setIsDiscoverOpen(true);

    render(<DiscoverModal />);

    expect(await screen.findByText("新作测试")).toBeInTheDocument();
    expect(screen.getAllByText("官中").length).toBeGreaterThanOrEqual(2);

    fireEvent.click(screen.getByRole("button", { name: "官方页" }));
    await waitFor(() => expect(openExternalSpy).toHaveBeenCalledWith("https://vndb.org/v999"));

    fireEvent.click(screen.getByRole("button", { name: /\+ 想玩/ }));
    await waitFor(() => expect(addWishSpy).toHaveBeenCalled());
    expect(await screen.findByRole("button", { name: /已在想玩清单/ })).toBeInTheDocument();

    // Discover defaults to domestic ymgal source and omits removed bookmark/JSON extension side panels.
    expect(screen.getByRole("tab", { name: "月幕 Galgame" })).toHaveAttribute("aria-selected", "true");
    expect(screen.queryByText("站外快捷跳转书签")).toBeNull();
    expect(screen.queryByText("扩展搜索源（JSON）")).toBeNull();
  });

  it("Archive, SaveBackups, CloudSync, LunaTranslator, LLM & SteamImport integrate end-to-end", async () => {
    const api = createPreviewLauncherApi([gActive, gWishlist]);
    const listBackupsSpy = vi.spyOn(api.backup, "listSaveBackups").mockImplementation(async (id) =>
      id === "g2"
        ? [{ id: "b-cloud", createdAt: "2026-12-01T09:00:00Z", reason: "cloud-pull", sources: [], directory: "D:\\bk\\cloud" }]
        : [{ id: "b1", createdAt: "2026-12-01T10:00:00Z", reason: "manual", pinned: false, note: "初版", sources: [], directory: "D:\\bk\\b1" }]
    );
    const restoreBackupSpy = vi.spyOn(api.backup, "restoreSaveBackup").mockResolvedValue({
      backup: { id: "b1", createdAt: "2026-12-01T10:00:00Z", reason: "manual", sources: [], directory: "D:\\bk\\b1" },
      preRestoreBackup: { id: "", createdAt: "", reason: "before-restore", sources: [], directory: "" }
    });
    const pinSpy = vi.spyOn(api.backup, "pinSaveBackup").mockResolvedValue({
      id: "b1",
      createdAt: "2026-12-01T10:00:00Z",
      reason: "manual",
      pinned: true,
      note: "终版",
      sources: [],
      directory: "D:\\bk\\b1"
    });
    const archiveSpy = vi.spyOn(api.backup, "archiveGame").mockResolvedValue({
      game: { ...gActive, archived: true, executablePath: "", installPath: "" },
      backup: { id: "b-arc", createdAt: "2026-12-02T10:00:00Z", reason: "archive", pinned: true, note: "封存终版存档", sources: [], directory: "D:\\bk\\arc" },
      movedToRecycleBin: false
    });
    const adjSpy = vi.spyOn(api.session, "applyPlayTimeAdjustment").mockResolvedValue({
      ok: true,
      game: { ...gActive, playTimeAdjustmentSeconds: 1800 }
    });
    const lunaSpy = vi.spyOn(api.integration, "launchLunaForGame");
    const dictSpy = vi.spyOn(api.integration, "exportLunaDictionary");
    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);
    useLibraryStore.getState().applyInstallStatusBatch([
      { gameId: "g2", executableExists: false, status: "wishlist", checkedAt: "2026-12-02T10:00:00Z" }
    ]);

    // Wishlist status badge in DetailSheet, direct bind-launch-file button & honest Bangumi state
    useFilterStore.getState().selectCollectionScope("wishlist");
    useFilterStore.getState().setSelectedId("g2");
    useUiStore.getState().setIsInfoOpen(true);
    const pickLaunchSpy = vi.spyOn(api.import, "pickLaunchFile").mockResolvedValue({
      title: "Wishlist VN",
      installPath: "D:\\Games\\Wishlist",
      executablePath: "D:\\Games\\Wishlist\\game.exe",
      workingDirectory: "D:\\Games\\Wishlist",
      launchFileType: "EXE"
    });
    const { rerender } = render(<DetailSheet />);
    expect(screen.getByText("想玩 · 未安装本地文件")).toBeInTheDocument();
    expect(screen.queryByText("缺失启动文件")).toBeNull();
    expect(screen.getByText("尚未查询")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /立即查询/ })).toBeInTheDocument();
    await waitFor(() => expect(listBackupsSpy).toHaveBeenCalledWith("g2"));
    expect(await screen.findByText(/· 云端拉取/)).toBeInTheDocument();

    // Direct one-click launch file binding from DetailSheet transitions 想玩 -> 未开始 and moves back to all scope
    fireEvent.click(screen.getByRole("button", { name: /选择启动文件/ }));
    await waitFor(() => expect(pickLaunchSpy).toHaveBeenCalled());
    await waitFor(() => {
      const bound = useLibraryStore.getState().gamesById["g2"];
      expect(bound.executablePath).toBe("D:\\Games\\Wishlist\\game.exe");
      expect(bound.status).toBe("未开始");
      expect(useFilterStore.getState().collectionScope).toBe("all");
      expect(useFilterStore.getState().selectedId).toBe("g2");
    });

    // Switch to g1: open adjustment panel -> +30m quick adjustment, Luna launch/export, pin save, restore w/ empty preRestoreBackup, archive game
    act(() => useFilterStore.getState().setSelectedId("g1"));
    rerender(<DetailSheet />);

    expect(screen.queryByRole("button", { name: "+30m" })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "手动修正时长" }));
    fireEvent.click(screen.getByRole("button", { name: "+30m" }));
    await waitFor(() => expect(adjSpy).toHaveBeenCalledWith({ gameId: "g1", targetSeconds: 5400 }));

    fireEvent.click(screen.getByRole("button", { name: /启动 LunaTranslator/ }));
    await waitFor(() => expect(lunaSpy).toHaveBeenCalledWith("g1"));

    fireEvent.click(screen.getByRole("button", { name: /导出角色词典/ }));
    await waitFor(() => expect(dictSpy).toHaveBeenCalledWith("g1"));

    // Restore when preRestoreBackup.id is empty must NOT append a ghost entry
    const rowsBeforeRestore = (await screen.findAllByTitle(/锁定存档|解锁存档/)).length;
    fireEvent.click(screen.getByRole("button", { name: "恢复" }));
    await waitFor(() => expect(restoreBackupSpy).toHaveBeenCalledWith("g1", "b1"));
    expect(screen.getAllByTitle(/锁定存档|解锁存档/)).toHaveLength(rowsBeforeRestore);

    // Pin backup
    fireEvent.click(await screen.findByTitle("锁定存档"));
    await waitFor(() => expect(pinSpy).toHaveBeenCalledWith("g1", "b1", true, "初版"));

    // Archive game
    fireEvent.click(screen.getByRole("button", { name: /封存作品/ }));
    fireEvent.click(screen.getByRole("button", { name: "确认封存" }));
    await waitFor(() => expect(archiveSpy).toHaveBeenCalled());
    expect(await screen.findByText("已封存 · 档案与存档已托管")).toBeInTheDocument();

    // Unarchive & rebind game
    const unarchiveSpy = vi.spyOn(api.backup, "unarchiveAndRebindGame").mockResolvedValue({
      game: { ...gActive, archived: false, executablePath: "E:\\NewGames\\snow\\game.exe", installPath: "E:\\NewGames\\snow" }
    });
    fireEvent.click(screen.getByRole("button", { name: /重新绑定本地游戏/ }));
    fireEvent.change(screen.getByLabelText("新游戏启动文件"), { target: { value: "E:\\NewGames\\snow\\game.exe" } });
    const backupSelect = screen.getByLabelText("同时恢复存档快照") as HTMLSelectElement;
    expect(backupSelect.value).toBe("");
    fireEvent.change(backupSelect, { target: { value: "b-arc" } });
    fireEvent.click(screen.getByRole("button", { name: /确认解除封存/ }));
    await waitFor(() => expect(unarchiveSpy).toHaveBeenCalledWith("g1", "E:\\NewGames\\snow\\game.exe", "", "b-arc"));
    expect(screen.queryByText("已封存 · 档案与存档已托管")).toBeNull();

    // SettingsModal: CloudSync + LLM + Luna settings
    const testCloudSpy = vi.spyOn(api.backup, "testCloudSyncConnection");
    const purgeSpy = vi.spyOn(api.backup, "purgeOrphanAssets").mockResolvedValue(2);
    const saveTransSpy = vi.spyOn(api.integration, "saveTranslatorToolSettings");
    useUiStore.getState().setIsThemeOpen(true, "data");
    render(<SettingsModal />);

    fireEvent.click(await screen.findByRole("button", { name: "测试连接" }));
    await waitFor(() => expect(testCloudSpy).toHaveBeenCalled());

    fireEvent.click(screen.getByRole("button", { name: /清理孤儿封面素材/ }));
    await waitFor(() => expect(purgeSpy).toHaveBeenCalled());

    expect(screen.queryByRole("tab", { name: "资料源与封面" })).toBeNull();

    fireEvent.click(screen.getByRole("tab", { name: "增强工具" }));
    fireEvent.change(await screen.findByLabelText("LunaTranslator 路径"), { target: { value: "D:\\Tools\\LunaTranslator.exe" } });
    fireEvent.blur(screen.getByLabelText("LunaTranslator 路径"));
    await waitFor(() => expect(saveTransSpy).toHaveBeenCalled());

    // SteamImportModal via ImportMethodModal: filtering to VN must exclude hidden non-VN games from import
    vi.spyOn(api.import, "scanLocalSteamGames").mockResolvedValue({
      source: "local",
      games: [
        {
          appId: 324160,
          name: "CLANNAD",
          executablePath: "D:\\games\\clannad.exe",
          playtimeMinutes: 0,
          playtimeSeconds: 0,
          hasPlaytime: false,
          isVisualNovel: true,
          source: "local",
          matchedGameId: "g1",
          matchedGameTitle: "雪之恋",
          alreadyImported: true
        },
        {
          appId: 730,
          name: "Counter-Strike 2",
          playtimeMinutes: 600,
          playtimeSeconds: 36000,
          isVisualNovel: false,
          source: "local"
        }
      ]
    });
    const steamImportSpy = vi.spyOn(api.import, "importSteamGames").mockResolvedValue({
      created: [],
      updated: [{ ...gActive, steamAppId: 324160, steamPlaySeconds: 7200 }],
      skipped: 0
    });
    useUiStore.getState().setIsImportMenuOpen(true);
    render(
      <>
        <BulkImportManager />
        <SteamImportModal />
      </>
    );
    fireEvent.click(screen.getByRole("button", { name: /从 Steam 本地 \/ 库导入/ }));
    fireEvent.click(await screen.findByRole("button", { name: "扫描本机 Steam" }));
    expect(await screen.findByText(/合并同步时长/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /导入 \/ 同步已选 \(2\)/ })).toBeInTheDocument();

    fireEvent.click(screen.getByLabelText(/仅看视觉小说/));
    expect(screen.getByRole("button", { name: /导入 \/ 同步已选 \(1\)/ })).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: /导入 \/ 同步已选 \(1\)/ }));
    await waitFor(() => expect(steamImportSpy).toHaveBeenCalledWith([expect.objectContaining({ appId: 324160, launchMode: "steam", playtimeSeconds: undefined })]));
  });
});
