import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import App from "../App";
import { createPreviewLauncherApi, resetLauncherApi, setLauncherApi } from "../api/client";
import { createWailsEventBus, resetLauncherEventBus, setLauncherEventBus } from "../api/events";
import { COLLECTION_REORDER_TYPE } from "../domain/dragProtocol";
import type { Game } from "../domain/types";
import { useFilterStore } from "../stores/filterStore";
import { useLibraryStore } from "../stores/libraryStore";
import { useSessionStore } from "../stores/sessionStore";
import { useTaskStore } from "../stores/taskStore";
import { useUiStore } from "../stores/uiStore";
import { DetailSheet } from "./detail-sheet/DetailSheet";
import { GameEditorModal } from "./detail-sheet/GameEditorModal";

const baseGame: Game = {
  id: "g1",
  title: "雪之恋",
  originalTitle: "雪の恋",
  developer: "Studio A",
  releaseDate: "2024-05-01",
  status: "进行中",
  tags: ["纯爱"],
  bookshelfIds: ["s1"],
  executablePath: "D:\\Games\\snow\\game.exe",
  installPath: "D:\\Games\\snow",
  workingDirectory: "D:\\Games\\snow",
  description: "中文简介内容",
  descriptionOriginal: "日本語のあらすじ",
  descriptionZh: "中文简介内容",
  bgmScore: 8.7,
  bgmRatingStatus: "network_error",
  playCount: 3,
  totalPlaySeconds: 7200,
  playTimeAdjustmentSeconds: 1800,
  savePaths: ["D:\\Games\\snow\\save"]
};

describe("i5 features: detail-sheet, playtime adjustment, bulk-import & drop isolation", () => {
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

  it("saves only baseline-diff changed fields and preserves concurrent edits & bgmScore", async () => {
    const api = createPreviewLauncherApi([{ ...baseGame }]);
    const patchSpy = vi.spyOn(api.library, "patchGame");
    const presetSpy = vi.spyOn(api.integration, "getMagpiePresets");
    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);
    useUiStore.getState().openEditor("g1");

    render(<GameEditorModal />);
    await waitFor(() => expect(presetSpy).toHaveBeenCalled());

    const devInput = screen.getByLabelText("会社");
    fireEvent.change(devInput, { target: { value: "Studio B" } });

    // Simulate concurrent backend + store update to title & bgmScore while editor is open
    await api.library.patchGame("g1", { title: "并发更新后的标题" });
    await act(async () => {
      useLibraryStore.getState().applyAuthoritativeGame({
        ...useLibraryStore.getState().gamesById["g1"],
        title: "并发更新后的标题",
        bgmScore: 9.1
      });
    });
    patchSpy.mockImplementationOnce(async (_id, patch) => ({
      ...useLibraryStore.getState().gamesById["g1"],
      ...patch
    }));

    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: "保存" }));
    });

    await waitFor(() => {
      expect(patchSpy).toHaveBeenCalledWith("g1", {
        mode: "manual",
        developer: "Studio B"
      });
    });
    expect(useLibraryStore.getState().gamesById["g1"].title).toBe("并发更新后的标题");
    expect(useLibraryStore.getState().gamesById["g1"].bgmScore).toBe(9.1);
  });

  it("hides playtime adjustment when running, validates >=1m, clears adjustment, and shows frozen reason", async () => {
    const api = createPreviewLauncherApi([{ ...baseGame }]);
    vi.spyOn(api.session, "applyPlayTimeAdjustment").mockImplementation(async ({ gameId, targetSeconds, clear }) => {
      const g = useLibraryStore.getState().gamesById[gameId];
      if (clear) {
        return { ok: true, cleared: true, game: { ...g, playTimeAdjustmentSeconds: 0 } };
      }
      return {
        ok: true,
        adjustmentSeconds: (targetSeconds || 0) - (g.totalPlaySeconds || 0),
        game: { ...g, playTimeAdjustmentSeconds: (targetSeconds || 0) - (g.totalPlaySeconds || 0) }
      };
    });
    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);
    useFilterStore.getState().setSelectedId("g1");
    useUiStore.getState().setIsInfoOpen(true);

    render(<DetailSheet />);

    expect(screen.getByText("含手动修正")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "手动修正时长" }));

    // Reject < 1 minute (0h 0m)
    fireEvent.change(screen.getByLabelText("修正为"), { target: { value: "0" } });
    fireEvent.change(screen.getByLabelText("分钟"), { target: { value: "0" } });
    fireEvent.click(screen.getByRole("button", { name: "保存" }));
    expect(screen.getByRole("alert")).toHaveTextContent(/至少 1 分钟/);

    // Clear adjustment restores automatic total & removes badge
    fireEvent.click(screen.getByRole("button", { name: "清除修正" }));
    await waitFor(() => {
      expect(screen.queryByText("含手动修正")).toBeNull();
    });

    // Running + frozen session hides adjustment button and surfaces frozen reason
    act(() => {
      useSessionStore.getState().startSession({
        gameId: "g1",
        sessionId: "s1",
        startedAt: "2026-10-01T10:00:00Z"
      });
      useSessionStore.getState().applyObservation({
        gameId: "g1",
        sessionId: "s1",
        seconds: 120,
        observedAt: "2026-10-01T10:02:00Z",
        state: "frozen",
        reason: "权限不足"
      });
    });

    expect(screen.queryByRole("button", { name: "手动修正时长" })).toBeNull();
    expect(screen.getByText(/计时已暂停（权限不足）/)).toBeInTheDocument();
  });

  it("supports description toggle/retranslate (preserving bgmScore) and save backups", async () => {
    const api = createPreviewLauncherApi([{ ...baseGame }]);
    vi.spyOn(api.metadata, "retranslateDescription").mockResolvedValue({
      ...baseGame,
      descriptionZh: "全新中文翻译",
      bgmScore: 8.7
    });
    vi.spyOn(api.backup, "listSaveBackups").mockResolvedValue([]);
    vi.spyOn(api.backup, "createSaveBackup").mockResolvedValue({
      id: "bk1",
      createdAt: "2026-10-01T12:00:00Z",
      reason: "manual",
      sources: [],
      directory: "D:\\backups\\bk1"
    });
    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);
    useFilterStore.getState().setSelectedId("g1");
    useUiStore.getState().setIsInfoOpen(true);

    render(<DetailSheet />);

    expect(screen.getByText("中文简介内容")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "显示原文" }));
    expect(screen.getByText("日本語のあらすじ")).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "重新翻译" }));
    await waitFor(() => {
      expect(useLibraryStore.getState().gamesById["g1"].descriptionZh).toBe("全新中文翻译");
    });
    expect(useLibraryStore.getState().gamesById["g1"].bgmScore).toBe(8.7);

    fireEvent.click(screen.getByRole("button", { name: "立即备份存档" }));
    await waitFor(() => {
      expect(screen.getByText(/手动备份/)).toBeInTheDocument();
    });
  });

  it("handles bulk folder scan, cancel, candidate import, and internal-vs-OS drop isolation", async () => {
    let dropHandler: ((x: number, y: number, paths: string[]) => void) | null = null;
    const bus = createWailsEventBus({
      EventsOn: () => () => {},
      OnFileDrop: (cb) => {
        dropHandler = cb;
      }
    });
    setLauncherEventBus(bus);

    const api = createPreviewLauncherApi([{ ...baseGame }]);
    vi.spyOn(api.import, "pickFolder").mockResolvedValue("D:\\Games");
    vi.spyOn(api.import, "scanLaunchCandidates").mockResolvedValue({
      rootPath: "D:\\Games",
      scannedFiles: 12,
      skippedLinks: 0,
      skippedDirectories: 0,
      limitReached: false,
      candidates: [
        {
          title: "Clannad",
          executablePath: "D:\\Games\\Clannad\\clannad.exe",
          installPath: "D:\\Games\\Clannad",
          workingDirectory: "D:\\Games\\Clannad",
          relativePath: "Clannad\\clannad.exe",
          recommended: true,
          needsReview: false
        }
      ],
      items: [
        {
          path: "D:\\Games\\Clannad",
          relativePath: "Clannad",
          status: "ready",
          candidatePaths: ["D:\\Games\\Clannad\\clannad.exe"],
          isoPaths: [],
          issues: []
        }
      ]
    });
    vi.spyOn(api.import, "importGames").mockResolvedValue([
      { id: "g-clannad", title: "Clannad", executablePath: "D:\\Games\\Clannad\\clannad.exe" }
    ]);
    vi.spyOn(api.import, "importDroppedPaths").mockResolvedValue({
      games: [
        { ...baseGame }, // existing
        { id: "g-new", title: "Air" } // new
      ]
    });
    setLauncherApi(api);

    const { container } = render(<App />);
    await waitFor(() => {
      expect(useLibraryStore.getState().hydrated).toBe(true);
    });

    // Internal drag with COLLECTION_REORDER_TYPE + Files MUST NOT trigger global drop overlay
    const shell = container.querySelector<HTMLElement>(".app-shell")!;
    fireEvent.dragEnter(shell, { dataTransfer: { types: ["Files", COLLECTION_REORDER_TYPE] } });
    expect(container.querySelector(".global-drop-hint")).toBeNull();

    // Native Wails drop reports mixed new + existing count cleanly
    act(() => {
      dropHandler?.(10, 10, ["D:\\Games\\snow", "D:\\Games\\Air"]);
    });
    await waitFor(() => {
      expect(screen.getByText(/新增 1 部，已有 1 部/)).toBeInTheDocument();
    });

    // Open Add Game -> Bulk folder scan -> import candidate
    fireEvent.click(await screen.findByLabelText("添加游戏"));
    fireEvent.click(screen.getByRole("button", { name: /批量导入文件夹/ }));
    await waitFor(() => {
      expect(screen.getByText("批量导入扫描结果")).toBeInTheDocument();
    });

    fireEvent.click(screen.getByRole("button", { name: /导入已选择的 1 项/ }));
    await waitFor(() => {
      expect(useLibraryStore.getState().gamesById["g-clannad"]?.title).toBe("Clannad");
    });
  });

  it("supports personal rating editing/clearing in GameEditorModal, flat DetailSheet quick rating, and wishlist creation without local file", async () => {
    const api = createPreviewLauncherApi([{ ...baseGame, rating: 8.5 }]);
    const patchSpy = vi.spyOn(api.library, "patchGame");
    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);
    useFilterStore.getState().setSelectedId("g1");
    useUiStore.getState().setIsInfoOpen(true);

    // 1. Flat DetailSheet (no outer "更多信息" wrapper) + inline manual rating & review + unified cover button label
    const sheetView = render(<DetailSheet />);
    expect(sheetView.queryByText("更多信息")).toBeNull();
    expect(sheetView.getByRole("button", { name: "更换封面/主视觉" })).toBeInTheDocument();
    expect(sheetView.getByRole("button", { name: "编辑我的评分与评语" })).toHaveTextContent("8.5 / 10");

    fireEvent.click(sheetView.getByRole("button", { name: "编辑我的评分与评语" }));
    fireEvent.change(sheetView.getByLabelText("我的评分"), { target: { value: "9.5" } });
    fireEvent.change(sheetView.getByLabelText("个人评语"), { target: { value: "收束有力，情感真挚" } });
    fireEvent.click(sheetView.getByRole("button", { name: "保存" }));
    await waitFor(() => {
      expect(useLibraryStore.getState().gamesById["g1"].rating).toBe(9.5);
      expect(useLibraryStore.getState().gamesById["g1"].ratingNote).toBe("收束有力，情感真挚");
    });
    expect(sheetView.getByText("收束有力，情感真挚")).toBeInTheDocument();
    sheetView.unmount();

    // 2. GameEditorModal 3 groups + rating & review edit/clear
    useUiStore.getState().openEditor("g1");
    const editorView = render(<GameEditorModal />);
    expect(await editorView.findByText("基础信息")).toBeInTheDocument();
    expect(editorView.getByText("启动与路径")).toBeInTheDocument();
    expect(editorView.getByText("画面与转区")).toBeInTheDocument();

    const ratingInput = editorView.getByLabelText("个人评分（0–10）");
    expect(ratingInput).toHaveValue(9.5);
    expect(editorView.getByLabelText("个人评语")).toHaveValue("收束有力，情感真挚");
    fireEvent.click(editorView.getByRole("button", { name: "清空" }));
    fireEvent.click(editorView.getByRole("button", { name: "保存" }));
    await waitFor(() => {
      expect(patchSpy).toHaveBeenCalledWith("g1", { mode: "manual", rating: 0 });
    });
    editorView.unmount();

    // 3. Wishlist creation from ImportMethodModal ("添加想玩作品")
    const appView = render(<App />);
    await waitFor(() => expect(useLibraryStore.getState().hydrated).toBe(true));
    fireEvent.click(screen.getByLabelText("添加游戏"));
    fireEvent.click(screen.getByRole("button", { name: /添加想玩作品/ }));
    fireEvent.change(screen.getByLabelText("作品标题"), { target: { value: "素晴らしき日々" } });
    fireEvent.click(screen.getByRole("button", { name: "仅建档（想玩）" }));

    await waitFor(() => {
      const created = useLibraryStore.getState().games.find((g) => g.title === "素晴らしき日々");
      expect(created).toBeTruthy();
      expect(created?.status).toBe("想玩");
      expect(created?.executablePath || "").toBe("");
    });
    appView.unmount();
  });
});
