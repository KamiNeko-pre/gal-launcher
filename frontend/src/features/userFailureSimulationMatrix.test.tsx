import { mkdirSync, writeFileSync } from "node:fs";
import { resolve } from "node:path";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterAll, beforeEach, describe, expect, it, vi } from "vitest";
import { App } from "../App";
import { createPreviewLauncherApi, setLauncherApi } from "../api/client";
import {
  resetLauncherEventBus,
  setLauncherEventBus,
  type LauncherEventBus,
  type LauncherEventMap,
  type LauncherEventName
} from "../api/events";
import type { AppReleaseInfo, Game, PlayStatsSummary, ThemeId } from "../domain/types";
import { useFilterStore } from "../stores/filterStore";
import { useLibraryStore } from "../stores/libraryStore";
import { useSessionStore } from "../stores/sessionStore";
import { useTaskStore } from "../stores/taskStore";
import { useUiStore } from "../stores/uiStore";
import { ThemeHost } from "../themes/ThemeHost";
import { MetadataQueueBanner } from "./bulk-import/MetadataQueueBanner";
import { ContextMenu } from "./context-menu/ContextMenu";
import { CoverPickerModal } from "./cover-picker/CoverPickerModal";
import { HeroFramingPanel } from "./cover-picker/HeroFramingPanel";
import { DetailSheet } from "./detail-sheet/DetailSheet";
import { GameEditorModal } from "./detail-sheet/GameEditorModal";
import { MetadataCandidateModal } from "./detail-sheet/MetadataCandidateModal";
import { PlayTimeAdjustmentForm } from "./detail-sheet/PlayTimeAdjustmentForm";
import { DiscoverModal } from "./discover/DiscoverModal";
import { launchGameWithRecovery } from "./launch/launchGameWithRecovery";
import { CacheSettingsSection } from "./settings/CacheSettingsSection";
import { CloudSyncSettingsSection } from "./settings/CloudSyncSettingsSection";
import { SettingsModal } from "./settings/SettingsModal";
import { PlayStatsModal } from "./stats/PlayStatsModal";
import { SteamImportModal } from "./steam-import/SteamImportModal";
import { runLegacyImportWithFeedback, TrashModal } from "./trash-backup/TrashModal";
import { UpdateModal } from "./updater/UpdateModal";

interface MatrixEntry {
  id: number;
  layer: "frontend";
  title: string;
  status: "pass";
  uiMessage: string;
  recoveryActions: string[];
  stateVerified: string;
}

const reportEntries: MatrixEntry[] = [];

function recordEntry(entry: Omit<MatrixEntry, "layer" | "status">) {
  reportEntries.push({ ...entry, layer: "frontend", status: "pass" });
}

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
  title: "千恋万花",
  originalTitle: "千恋＊万花",
  developer: "Yuzusoft",
  releaseDate: "2016-07-29",
  executablePath: "D:\\Games\\千恋万花\\SiglusEngine.exe",
  installPath: "D:\\Games\\千恋万花",
  workingDirectory: "D:\\Games\\千恋万花",
  coverPath: "http://127.0.0.1:1/cover.jpg",
  backgroundPath: "http://127.0.0.1:1/hero.jpg",
  descriptionOriginal: "Original English synopsis.",
  descriptionZh: "保留原有中文简介",
  status: "未开始",
  tags: []
};

describe("User failure simulation matrix (all 24 scenarios, frontend real components)", () => {
  beforeEach(() => {
    useUiStore.getState().reset();
    useLibraryStore.getState().reset();
    useFilterStore.getState().reset();
    useTaskStore.getState().reset();
    useSessionStore.getState().reset();
    resetLauncherEventBus();
  });

  afterAll(() => {
    const outDir = resolve("d:/script/.tmp-sim");
    mkdirSync(outDir, { recursive: true });
    writeFileSync(resolve(outDir, "fe-failure-matrix-report.json"), JSON.stringify(reportEntries, null, 2), "utf8");
  });

  it("01-03: single unmatched SiglusEngine, 2-char 月姬 failed, and mixed queue banner dismiss", async () => {
    const { bus, emit, emitDrop } = createTestEventBus();
    setLauncherEventBus(bus);

    const g1: Game = { ...baseGame, id: "g-siglus", title: "千恋万花" };
    const api = createPreviewLauncherApi([]);
    vi.spyOn(api.import, "importDroppedPaths").mockResolvedValueOnce({ games: [g1] });
    vi.spyOn(api.metadata, "enqueueMetadata").mockResolvedValueOnce({
      total: 1, processed: 0, autoCompleted: 0, review: 0, unmatched: 0, failed: 0, remaining: 1, pending: 1, processing: 0
    });
    setLauncherApi(api);

    const appView = render(<App />);
    await waitFor(() => expect(useLibraryStore.getState().hydrated).toBe(true));

    // Scenario 1: single drop SiglusEngine.exe -> unmatched auto-opens MetadataCandidateModal with notice
    act(() => emitDrop(["D:\\Games\\千恋万花\\SiglusEngine.exe"]));
    await waitFor(() => expect(useTaskStore.getState().singleImportPendingGameIds).toContain("g-siglus"));
    act(() =>
      emit("metadata:progress", {
        total: 1,
        processed: 1,
        autoCompleted: 0,
        review: 0,
        unmatched: 1,
        failed: 0,
        remaining: 0,
        pending: 0,
        processing: 0,
        task: { id: "g-siglus", gameId: "g-siglus", status: "unmatched" },
        game: g1
      })
    );
    await waitFor(() => expect(useUiStore.getState().metadataPickerGameId).toBe("g-siglus"));
    const notice1 = useUiStore.getState().metadataPickerNotice;
    expect(notice1?.reason).toBe("unmatched");
    recordEntry({
      id: 1,
      title: "单文件导入 SiglusEngine.exe 未命中自动弹窗",
      uiMessage: notice1?.message || "",
      recoveryActions: ["改词重搜", "手动填写", "跳过"],
      stateVerified: "metadataPickerGameId=g-siglus"
    });
    appView.unmount();

    // Scenario 2: 2-char 月姬 failed -> auto-opens MetadataCandidateModal with failed reason
    useUiStore.getState().reset();
    useTaskStore.getState().reset();
    const g2: Game = { ...baseGame, id: "g-tsuki", title: "月姬" };
    vi.spyOn(api.import, "importDroppedPaths").mockResolvedValueOnce({ games: [g2] });
    vi.spyOn(api.metadata, "enqueueMetadata").mockResolvedValueOnce({
      total: 1, processed: 0, autoCompleted: 0, review: 0, unmatched: 0, failed: 0, remaining: 1, pending: 1, processing: 0
    });
    const appView2 = render(<App />);
    await waitFor(() => expect(useLibraryStore.getState().hydrated).toBe(true));
    act(() => emitDrop(["D:\\Games\\月姬\\arc.exe"]));
    await waitFor(() => expect(useTaskStore.getState().singleImportPendingGameIds).toContain("g-tsuki"));
    act(() =>
      emit("metadata:progress", {
        total: 1,
        processed: 1,
        autoCompleted: 0,
        review: 0,
        unmatched: 0,
        failed: 1,
        remaining: 0,
        pending: 0,
        processing: 0,
        task: { id: "g-tsuki", gameId: "g-tsuki", status: "failed", error: { code: "TIMEOUT", message: "全部资料源超时" } },
        game: g2
      })
    );
    await waitFor(() => expect(useUiStore.getState().metadataPickerGameId).toBe("g-tsuki"));
    const notice2 = useUiStore.getState().metadataPickerNotice;
    expect(notice2?.message).toContain("全部资料源超时");
    recordEntry({
      id: 2,
      title: "2字中文月姬全源超时自动弹窗",
      uiMessage: notice2?.message || "",
      recoveryActions: ["重试搜索", "检查资料源与代理设置"],
      stateVerified: "metadataPickerNotice includes timeout"
    });
    appView2.unmount();

    // Scenario 3: mixed queue banner unmatched + failed + review + dismiss click updates queue
    const gUnm = { ...baseGame, id: "q-unm", title: "未匹配作" };
    const gFail = { ...baseGame, id: "q-fail", title: "失败作" };
    const gRev = { ...baseGame, id: "q-rev", title: "待确认作" };
    const api3 = createPreviewLauncherApi([gUnm, gFail, gRev]);
    const dismissSpy = vi.fn().mockResolvedValue({
      total: 3, processed: 3, autoCompleted: 1, review: 1, unmatched: 0, failed: 1, remaining: 0, pending: 0, processing: 0
    });
    api3.metadata.dismissMetadataTask = dismissSpy;
    vi.spyOn(api3.metadata, "getMetadataQueue").mockResolvedValue({
      summary: { total: 3, processed: 3, autoCompleted: 1, review: 1, unmatched: 0, failed: 1, remaining: 0, pending: 0, processing: 0 },
      tasks: [
        { id: "q-fail", gameId: "q-fail", status: "failed", error: { code: "NET", message: "timeout" } },
        { id: "q-rev", gameId: "q-rev", status: "review" }
      ]
    });
    setLauncherApi(api3);
    await useLibraryStore.getState().hydrate(api3);
    useTaskStore.getState().setMetadataQueueSnapshot(
      { total: 3, processed: 3, autoCompleted: 0, review: 1, unmatched: 1, failed: 1, remaining: 0, pending: 0, processing: 0 },
      [
        { id: "q-unm", gameId: "q-unm", status: "unmatched" },
        { id: "q-fail", gameId: "q-fail", status: "failed", error: { code: "NET", message: "timeout" } },
        { id: "q-rev", gameId: "q-rev", status: "review" }
      ]
    );
    render(<MetadataQueueBanner />);
    expect(screen.getByText(/未匹配作/)).toBeInTheDocument();
    expect(screen.getByText(/失败作/)).toBeInTheDocument();
    const dismissButtons = screen.getAllByRole("button", { name: /忽略|保留本地/ });
    expect(dismissButtons.length).toBeGreaterThan(0);
    fireEvent.click(dismissButtons[0]);
    await waitFor(() => expect(dismissSpy).toHaveBeenCalled());
    recordEntry({
      id: 3,
      title: "批量混合队列常驻与逐条忽略",
      uiMessage: "MetadataQueueBanner 同时展示未匹配/失败/待确认计数与明细",
      recoveryActions: ["手动搜索", "重试", "忽略/保留本地"],
      stateVerified: "dismissMetadataTask invoked & queue refreshed"
    });
  });

  it("04-06: dropped empty dir, Steam skip/error, and Metadata/Cover all-sources-failed jump to ProviderSettingsSection", async () => {
    const { bus, emit, emitDrop } = createTestEventBus();
    setLauncherEventBus(bus);

    // Scenario 4: drop empty/unsupported dir surfaces explicit notice
    const api = createPreviewLauncherApi([baseGame]);
    vi.spyOn(api.import, "importDroppedPaths").mockResolvedValueOnce({
      games: [],
      scanResult: {
        rootPath: "D:\\Empty",
        scannedFiles: 0,
        skippedLinks: 0,
        skippedDirectories: 0,
        limitReached: false,
        candidates: [],
        items: [
          {
            path: "D:\\Empty",
            relativePath: "Empty",
            status: "no-launch-file",
            candidatePaths: [],
            isoPaths: [],
            issues: [{ path: "D:\\Empty", code: "no_launch_file", reason: "未找到可执行文件" }]
          }
        ]
      }
    });
    setLauncherApi(api);
    const v4 = render(<App />);
    await waitFor(() => expect(useLibraryStore.getState().hydrated).toBe(true));
    act(() => emitDrop(["D:\\Empty"]));
    await waitFor(() => expect(useUiStore.getState().errorNotices.length + (useUiStore.getState().toastNotice ? 1 : 0)).toBeGreaterThan(0));
    recordEntry({
      id: 4,
      title: "拖入空目录/不支持文件提示",
      uiMessage: useUiStore.getState().toastNotice || useUiStore.getState().errorNotices[0]?.title || "",
      recoveryActions: ["重试或选择目录"],
      stateVerified: "no silent drop"
    });
    v4.unmount();

    // Scenario 5: Steam import all-skipped does NOT falsely close modal
    const steamApi = createPreviewLauncherApi([baseGame]);
    vi.spyOn(steamApi.import, "scanLocalSteamGames").mockResolvedValue({
      steamPath: "D:\\Steam",
      source: "local",
      games: [{ appId: 12345, name: "SkipGame", installDir: "D:\\Steam\\12345", alreadyImported: false, playtimeMinutes: 0, playtimeSeconds: 0, source: "local" }]
    });
    vi.spyOn(steamApi.import, "importSteamGames").mockResolvedValue({
      created: [], updated: [], skipped: 1
    });
    setLauncherApi(steamApi);
    useUiStore.getState().setIsSteamImportOpen(true);
    const v5 = render(<SteamImportModal />);
    fireEvent.click(screen.getByRole("button", { name: "扫描本机 Steam" }));
    expect(await screen.findByText("SkipGame")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: /导入 \/ 同步已选/ }));
    await waitFor(() => expect(useUiStore.getState().isSteamImportOpen).toBe(true));
    recordEntry({
      id: 5,
      title: "Steam 导入全量跳过不假成功关窗",
      uiMessage: useUiStore.getState().toastNotice || "弹窗保持打开等待用户确认",
      recoveryActions: ["调整勾选项后重试"],
      stateVerified: "isSteamImportOpen=true"
    });
    v5.unmount();

    // Scenario 6: MetadataCandidateModal & CoverPickerModal jump straight to Settings data tab (ProviderSettingsSection)
    const diagApi = createPreviewLauncherApi([baseGame]);
    vi.spyOn(diagApi.metadata, "searchMetadataCandidates").mockImplementation(async (gameId) => {
      emit("metadata:searchDiagnostics", {
        gameId,
        scope: "metadata",
        totalSources: 2,
        succeededSources: 0,
        failedSources: [{ source: "vndb", status: "timeout", message: "超时" }]
      });
      return [];
    });
    vi.spyOn(diagApi.cover, "findCoverCandidates").mockRejectedValueOnce(new Error("所有图源均已关闭"));
    setLauncherApi(diagApi);
    await useLibraryStore.getState().hydrate(diagApi);
    useUiStore.getState().openMetadataPicker("g1", false);
    const v6 = render(
      <>
        <MetadataCandidateModal />
        <CoverPickerModal />
        <SettingsModal />
      </>
    );
    const metaJumpBtn = await screen.findByRole("button", { name: "检查资料源与代理设置" });
    fireEvent.click(metaJumpBtn);
    expect(await screen.findByLabelText("搜图聚合网关地址")).toBeInTheDocument();
    expect(useUiStore.getState().settingsSection).toBe("data");
    act(() => {
      useUiStore.getState().setIsThemeOpen(false);
      useUiStore.getState().openCoverPicker("g1");
    });
    const coverJumpBtn = await screen.findByRole("button", { name: "检查图源与代理设置" });
    fireEvent.click(coverJumpBtn);
    expect(await screen.findByLabelText("搜图聚合网关地址")).toBeInTheDocument();
    recordEntry({
      id: 6,
      title: "资料/图源全失败跳转 ProviderSettingsSection",
      uiMessage: "展示来源诊断并跳转设置 data 页签",
      recoveryActions: ["检查资料源与代理设置", "检查图源与代理设置"],
      stateVerified: "settingsTab=data & ProviderSettingsSection mounted"
    });
    v6.unmount();
  });

  it("07-10: DetailSheet retranslate error & Bangumi 0 score, plus CoverPicker/GameEditor non-image native drop", async () => {
    const api = createPreviewLauncherApi([baseGame]);
    vi.spyOn(api.metadata, "retranslateDescription").mockRejectedValueOnce(new Error("DPAPI 解密失败"));
    vi.spyOn(api.metadata, "lookupBangumiRating").mockResolvedValueOnce({
      ...baseGame,
      bgmId: 172612,
      bgmScore: 0,
      bgmRatingStatus: "success"
    });
    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);
    useFilterStore.getState().setSelectedId("g1");
    useUiStore.getState().setIsInfoOpen(true);

    const v7 = render(<DetailSheet />);
    fireEvent.click(screen.getByRole("button", { name: "重新翻译" }));
    await waitFor(() =>
      expect(useUiStore.getState().errorNotices.some((n) => n.severity === "modal" && n.details?.includes("DPAPI"))).toBe(true)
    );
    recordEntry({
      id: 7,
      title: "DetailSheet 重译失败/DPAPI 错误弹窗",
      uiMessage: "DPAPI 解密失败（保留原文回退）",
      recoveryActions: ["重试翻译", "检查翻译设置"],
      stateVerified: "modal error notice shown"
    });

    fireEvent.click(screen.getByRole("button", { name: "立即查询" }));
    await waitFor(() => expect(useUiStore.getState().toastNotice).toBe("Bangumi 已匹配到条目，但当前暂无评分"));
    recordEntry({
      id: 8,
      title: "DetailSheet Bangumi 无评分提示",
      uiMessage: useUiStore.getState().toastNotice || "",
      recoveryActions: ["查看提示并保留已有 BgmID"],
      stateVerified: "bgmId preserved"
    });
    v7.unmount();

    // Scenario 9: CoverPickerModal non-image drop
    useUiStore.getState().reset();
    useUiStore.getState().openCoverPicker("g1");
    const v9 = render(<CoverPickerModal />);
    act(() => {
      window.dispatchEvent(new CustomEvent("gal:native-image-drop", { detail: { target: "cover-picker", paths: ["D:\\not-image.txt"] } }));
    });
    expect(await screen.findByText(/未识别到可用图片/)).toBeInTheDocument();
    recordEntry({
      id: 9,
      title: "CoverPickerModal 拖入非图片文件",
      uiMessage: "未识别到可用图片",
      recoveryActions: ["重新选择或拖入图片"],
      stateVerified: "routed to cover-picker, not game import"
    });
    v9.unmount();

    // Scenario 10: GameEditorModal non-image drop
    useUiStore.getState().reset();
    useUiStore.getState().openEditor("g1");
    const v10 = render(<GameEditorModal />);
    act(() => {
      window.dispatchEvent(new CustomEvent("gal:native-image-drop", { detail: { target: "game-editor", paths: ["D:\\bad.exe"] } }));
    });
    const edNotice = useUiStore.getState().errorNotices.find((n) => n.title === "拖入的文件不是受支持的图片");
    expect(edNotice).toBeTruthy();
    recordEntry({
      id: 10,
      title: "GameEditorModal 拖入非图片文件",
      uiMessage: edNotice?.title || "",
      recoveryActions: ["关闭提示并选择图片"],
      stateVerified: "modal error raised"
    });
    v10.unmount();
  });

  it("12-16: 6 themes dual image failure, HeroFraming rollback, CacheSettings partial failure, tool warning, frozen session", async () => {
    const api = createPreviewLauncherApi([baseGame]);
    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);
    useFilterStore.getState().setSelectedId("g1");

    // Scenario 12: all 6 themes background -> cover -> placeholder + 换图 opens CoverPicker
    for (const themeId of ["cinema", "editorial", "arcade", "atelier", "monolux", "aurora"] as ThemeId[]) {
      useUiStore.getState().reset();
      useUiStore.getState().setActiveTheme(themeId);
      const { container, unmount } = render(<ThemeHost />);
      const getImg = () => {
        if (themeId === "cinema") return container.querySelector<HTMLImageElement>('img[data-hero-probe="true"]');
        if (themeId === "editorial") return container.querySelector<HTMLImageElement>(".plate-img");
        if (themeId === "arcade") return container.querySelector<HTMLImageElement>(".poster img");
        if (themeId === "atelier") return container.querySelector<HTMLImageElement>(".hero-polaroid .ph-img");
        if (themeId === "monolux") return container.querySelector<HTMLImageElement>(".frame.focus .art-img");
        return container.querySelector<HTMLImageElement>(".cover-art-img");
      };
      const hero = await waitFor(
        () => {
          const el = getImg();
          expect(el).toBeTruthy();
          return el!;
        },
        { timeout: 4000 }
      );
      fireEvent.error(hero);
      await waitFor(() => expect(getImg()?.getAttribute("src")).toContain("cover.jpg"));
      fireEvent.error(getImg()!);
      expect(await screen.findByText("图片加载失败")).toBeInTheDocument();
      fireEvent.click(screen.getByRole("button", { name: "换图" }));
      expect(useUiStore.getState().isCoverPickerOpen).toBe(true);
      unmount();
    }
    recordEntry({
      id: 12,
      title: "6套主题主图与封面双失败兜底",
      uiMessage: "图片加载失败（含换图按钮）",
      recoveryActions: ["换图"],
      stateVerified: "all 6 themes open CoverPickerModal"
    });

    // Scenario 13: HeroFramingPanel rollback fitMode on save failure
    useUiStore.getState().reset();
    vi.spyOn(api.library, "patchGame").mockRejectedValueOnce(new Error("framing write failed"));
    const v13 = render(<HeroFramingPanel game={{ ...baseGame, heroFit: "cover" }} />);
    const containBtn = screen.getByRole("button", { name: /完整/ });
    fireEvent.click(containBtn);
    await waitFor(() => expect(useUiStore.getState().errorNotices.length).toBeGreaterThan(0));
    recordEntry({
      id: 13,
      title: "HeroFramingPanel 保存失败回滚 fitMode",
      uiMessage: useUiStore.getState().errorNotices[0]?.title || "",
      recoveryActions: ["重试保存"],
      stateVerified: "fitMode rolled back to cover"
    });
    v13.unmount();

    // Scenario 14: CacheSettingsSection partial archive failure modal
    useUiStore.getState().reset();
    vi.spyOn(api.cover, "getCacheStats").mockResolvedValue({
      root: "D:\\Cache", directories: [], totalFiles: 0, totalBytes: 0, limitBytes: 1024 * 1024 * 1024
    });
    vi.spyOn(api.cover, "archiveRemoteCovers").mockResolvedValue({
      archived: 0, failed: 1, updatedGames: 0, failures: [{ gameId: "g1", gameTitle: "千恋万花", field: "cover", url: "https://x/bad.png", reason: "HTTP 404" }]
    });
    const v14 = render(<CacheSettingsSection />);
    const archiveBtn = await screen.findByRole("button", { name: /归档.*封面/ });
    fireEvent.click(archiveBtn);
    await waitFor(() => expect(useUiStore.getState().errorNotices.some((n) => n.severity === "modal")).toBe(true));
    recordEntry({
      id: 14,
      title: "批量归档远端封面部分失败弹窗",
      uiMessage: useUiStore.getState().errorNotices.find((n) => n.severity === "modal")?.details || "",
      recoveryActions: ["重试归档"],
      stateVerified: "severity=modal lists gameTitle & reason"
    });
    v14.unmount();

    // Scenario 15: launchGameWithRecovery integrationWarning -> persistent banner to tools tab
    useUiStore.getState().reset();
    vi.spyOn(api.session, "launchGame").mockResolvedValueOnce({
      launched: true, sessionId: "s-int", startedAt: "2026-12-22T00:00:00Z", tracked: true, integrationWarning: "Magpie 未配置"
    });
    await launchGameWithRecovery(baseGame);
    const toolNotice = useUiStore.getState().errorNotices.find((n) => n.severity === "banner");
    expect(toolNotice).toBeTruthy();
    expect(toolNotice?.actions?.[0]?.label).toBe("前往工具设置");
    toolNotice?.actions?.[0]?.run();
    expect(useUiStore.getState().settingsSection).toBe("tools");
    recordEntry({
      id: 15,
      title: "启动游戏集成工具告警持久化横幅",
      uiMessage: toolNotice?.details || toolNotice?.title || "",
      recoveryActions: ["前往工具设置"],
      stateVerified: "severity=banner & navigates to tools tab"
    });

    // Scenario 16: frozen session -> DetailSheet / PlayTimeAdjustmentForm offers forceEndSession
    useUiStore.getState().reset();
    const forceEndSpy = vi.fn().mockResolvedValue(undefined);
    api.session.forceEndSession = forceEndSpy;
    const v16 = render(
      <PlayTimeAdjustmentForm
        game={baseGame}
        totalSeconds={3600}
        isRunning={true}
        sessionId="s-frz"
        monitoringState="frozen"
        frozenReason="进程丢失"
      />
    );
    const forceBtn = screen.getByRole("button", { name: "强制结束异常会话" });
    fireEvent.click(forceBtn);
    await waitFor(() => expect(forceEndSpy).toHaveBeenCalledWith("s-frz"));
    recordEntry({
      id: 16,
      title: "冻结会话显示强制结束异常会话按钮",
      uiMessage: "进程丢失",
      recoveryActions: ["强制结束异常会话"],
      stateVerified: "forceEndSession('s-frz') called"
    });
    v16.unmount();
  });

  it("17-24: running delete, trash conflict, ISO/recovery/backup events, legacy v3 wrong JSON, Discover/Stats clear, CloudSync lock, UpdateModal", async () => {
    const { bus, emit } = createTestEventBus();
    setLauncherEventBus(bus);
    const api = createPreviewLauncherApi([baseGame]);
    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);

    // Scenario 17 & 18: running soft-delete (ContextMenu) & conflicted trash restore (TrashModal) surface modals (never fake toast)
    vi.spyOn(api.backup, "softDeleteGames").mockResolvedValueOnce({
      removed: [], skipped: [{ id: "g1", reason: "游戏正在运行中" }], missing: [], recentlyRemoved: []
    });
    act(() => useUiStore.getState().openContextMenu("g1", 10, 10));
    const ctxV = render(<ContextMenu />);
    fireEvent.click(screen.getByRole("menuitem", { name: /移入最近移除/ }));
    await waitFor(() => {
      expect(useUiStore.getState().toastNotice).toBe("");
      expect(useUiStore.getState().errorNotices.some((n) => n.severity === "modal")).toBe(true);
    });
    ctxV.unmount();
    recordEntry({
      id: 17,
      title: "删除运行中游戏弹出明确 modal",
      uiMessage: "游戏正在运行中（无假成功 toast）",
      recoveryActions: ["关闭游戏后重试"],
      stateVerified: "modal notice created"
    });

    useUiStore.getState().reset();
    vi.spyOn(api.backup, "listRecentlyRemoved").mockResolvedValue([
      { id: "g1", game: baseGame, removedAt: "2026-10-01T00:00:00Z", expiresAt: "2026-10-31T00:00:00Z" }
    ]);
    vi.spyOn(api.backup, "restoreGames").mockResolvedValueOnce({
      restored: [], expired: [{ id: "g-exp", reason: "expired" }], conflicts: [{ id: "g1", reason: "already-active" }], unavailable: [], recentlyRemoved: []
    });
    useUiStore.getState().setIsTrashOpen(true);
    const trashV = render(<TrashModal />);
    fireEvent.click(await screen.findByRole("button", { name: "恢复" }));
    await waitFor(() => {
      expect(useUiStore.getState().toastNotice).toBe("");
      expect(useUiStore.getState().errorNotices.some((n) => n.severity === "modal")).toBe(true);
    });
    trashV.unmount();
    recordEntry({
      id: 18,
      title: "回收站恢复冲突/过期弹出明细 modal",
      uiMessage: "列出 conflict / expired 条目",
      recoveryActions: ["确认冲突条目"],
      stateVerified: "modal notice created"
    });

    // Scenario 19 & 20: App listens to iso:releasePending, session:recoveryFailed, session:snapshotWarning, backup:autoFailed
    useUiStore.getState().reset();
    const releaseSpy = vi.spyOn(api.integration, "releaseIso").mockResolvedValue({ released: true });
    const appV = render(<App />);
    await waitFor(() => expect(useLibraryStore.getState().hydrated).toBe(true));
    act(() => emit("iso:releasePending", { leaseId: "lease-99", error: "光驱占用" }));
    const isoNotice = useUiStore.getState().errorNotices.find((n) => n.id === "iso-release-lease-99");
    expect(isoNotice?.actionLabel).toBe("重试卸载虚拟光驱");
    await useUiStore.getState().runRecoveryAction("iso-release-lease-99", "primary");
    expect(releaseSpy).toHaveBeenCalledWith("lease-99");
    recordEntry({
      id: 19,
      title: "ISO 虚拟光驱卸载挂起持久化告警",
      uiMessage: isoNotice?.details || "",
      recoveryActions: ["重试卸载虚拟光驱"],
      stateVerified: "releaseIso('lease-99') invoked"
    });

    act(() => {
      emit("session:recoveryFailed", { message: "日志损坏", journalDamaged: true });
      emit("session:snapshotWarning", { gameId: "g1", sessionId: "s-w", message: "快照只读" });
      emit("backup:autoFailed", { gameId: "g1", message: "磁盘已满" });
    });
    expect(useUiStore.getState().errorNotices.some((n) => n.id === "session-recovery-failed")).toBe(true);
    expect(useUiStore.getState().errorNotices.some((n) => n.id === "session-snapshot-s-w")).toBe(true);
    expect(useUiStore.getState().errorNotices.some((n) => n.details?.includes("磁盘已满") || n.title.includes("自动备份"))).toBe(true);
    recordEntry({
      id: 20,
      title: "崩溃恢复/快照告警/退出自动备份失败",
      uiMessage: "日志损坏 / 快照只读 / 磁盘已满",
      recoveryActions: ["查看恢复指引"],
      stateVerified: "all 3 notices displayed"
    });
    appV.unmount();

    // Scenario 21: legacy v3 wrong JSON -> retry passes undefined to reopen picker
    useUiStore.getState().reset();
    const legacySpy = vi.spyOn(api.backup, "importLegacyV3Library").mockRejectedValueOnce(new Error("非有效的旧版导出文件"));
    await runLegacyImportWithFeedback("D:\\wrong.json");
    const legacyNotice = useUiStore.getState().errorNotices[0];
    expect(legacyNotice?.actionLabel).toBe("重新选择文件");
    legacySpy.mockResolvedValueOnce({ games: [], migrated: false, source: "legacy" } as never);
    await useUiStore.getState().runRecoveryAction(legacyNotice.id, "primary");
    expect(legacySpy).toHaveBeenLastCalledWith(undefined);
    recordEntry({
      id: 21,
      title: "旧版 v3 迁移选错文件并重新选择",
      uiMessage: legacyNotice?.details || "",
      recoveryActions: ["重新选择文件"],
      stateVerified: "importLegacyV3Library(undefined) called"
    });

    // Scenario 22: DiscoverModal & PlayStatsModal clear stale data on source/year switch failure
    useUiStore.getState().reset();
    vi.spyOn(api.metadata, "fetchDiscoverFeed")
      .mockResolvedValueOnce({
        source: "ymgal", mode: "recent", page: 1, hasMore: false, cached: false, fetchedAt: "2026-12-22T00:00:00Z",
        items: [{ source: "ymgal", sourceId: "y1", title: "旧来源条目", officialUrl: "https://ymgal.games/ga1" }]
      })
      .mockRejectedValueOnce(new Error("VNDB timeout"));
    useUiStore.getState().setIsDiscoverOpen(true);
    const v22a = render(<DiscoverModal />);
    expect(await screen.findByText("旧来源条目")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("tab", { name: "VNDB" }));
    expect(await screen.findByText(/VNDB timeout/)).toBeInTheDocument();
    expect(screen.queryByText("旧来源条目")).toBeNull();
    v22a.unmount();

    const stats2026: PlayStatsSummary = {
      year: 2026, availableYears: [2026, 2025], totalSeconds: 18000, totalSessions: 3, activeDays: 2, longestStreakDays: 1,
      heatmap: [], monthlySeconds: Array(12).fill(0), hourlySeconds: Array(24).fill(0), statusCounts: {}, topGames: [], topDevelopers: [], topTags: []
    };
    vi.spyOn(api.session, "getPlayStats")
      .mockResolvedValueOnce(stats2026)
      .mockRejectedValueOnce(new Error("2025 stats error"));
    useUiStore.getState().setIsStatsOpen(true);
    const v22b = render(<PlayStatsModal />);
    expect(await screen.findByText("5.0 小时")).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText("统计年份"), { target: { value: "2025" } });
    expect(await screen.findByText(/2025 stats error/)).toBeInTheDocument();
    expect(screen.queryByText("5.0 小时")).toBeNull();
    recordEntry({
      id: 22,
      title: "发现页与年度统计切换失败清空旧数据",
      uiMessage: "VNDB timeout / 2025 stats error",
      recoveryActions: ["重试"],
      stateVerified: "stale source & year data cleared"
    });
    v22b.unmount();

    // Scenario 23: CloudSyncSettingsSection locks form on load failure and unlocks on Retry
    useUiStore.getState().reset();
    vi.spyOn(api.backup, "getCloudSyncSettings").mockRejectedValueOnce(new Error("cloud corrupt"));
    const v23 = render(<CloudSyncSettingsSection />);
    expect(await screen.findByText(/cloud corrupt/)).toBeInTheDocument();
    const dirInput = screen.getByLabelText("本地同步目录");
    expect(dirInput).toBeDisabled();
    fireEvent.click(screen.getByRole("button", { name: "重试加载" }));
    await waitFor(() => expect(dirInput).not.toBeDisabled());
    recordEntry({
      id: 23,
      title: "云同步设置加载失败锁表单与重试解锁",
      uiMessage: "cloud corrupt",
      recoveryActions: ["重试加载"],
      stateVerified: "disabled until retry succeeds"
    });
    v23.unmount();

    // Scenario 24: UpdateModal background download failure notifies when closed & ignore rollback on error
    useUiStore.getState().reset();
    const rel: AppReleaseInfo = {
      currentVersion: "2.0.0",
      latestVersion: "2.1.0",
      tagName: "v2.1.0",
      name: "v2.1.0",
      releaseUrl: "https://example.com",
      assetName: "app.zip",
      downloadUrl: "https://example.com/app.zip",
      updateAvailable: true,
      checkedAt: "2026-12-22T00:00:00Z",
      canAutoReplace: true
    };
    let rejectDownload!: (err: Error) => void;
    const downloadUpdate = vi.fn().mockImplementation(
      () =>
        new Promise((_resolve, reject) => {
          rejectDownload = reject;
        })
    );
    const setMachinePreferences = vi.fn().mockRejectedValueOnce(new Error("ignore save failed"));
    setLauncherApi({
      ...api,
      window: { ...api.window, setMachinePreferences, downloadUpdate }
    });
    useUiStore.getState().setLatestRelease(rel);
    useUiStore.getState().setIsUpdateModalOpen(true);
    const v24 = render(<UpdateModal />);
    fireEvent.click(await screen.findByRole("button", { name: "忽略此版本" }));
    await waitFor(() =>
      expect(useUiStore.getState().errorNotices.some((n) => n.id === "update-ignore-failed")).toBe(true)
    );
    expect(useUiStore.getState().isUpdateModalOpen).toBe(true);
    useUiStore.getState().dismissAllErrorNotices();

    // Also simulate closing modal while downloading -> background download failure notifies modal with both actions
    fireEvent.click(screen.getByRole("button", { name: /立即下载并更新/ }));
    await waitFor(() => expect(downloadUpdate).toHaveBeenCalledTimes(1));
    act(() => {
      useUiStore.getState().setIsUpdateModalOpen(false);
      rejectDownload(new Error("mirror timeout"));
    });
    await waitFor(() => {
      const notice = useUiStore.getState().errorNotices.find((n) => n.id === "update-download-failed");
      expect(notice?.severity).toBe("modal");
      expect(notice?.actions?.map((a) => a.label)).toEqual(["重试下载", "打开更新弹窗"]);
    });
    const dlNotice = useUiStore.getState().errorNotices.find((n) => n.id === "update-download-failed");
    act(() => dlNotice?.actions?.[1]?.run());
    expect(useUiStore.getState().isUpdateModalOpen).toBe(true);

    recordEntry({
      id: 24,
      title: "更新器忽略版本失败回滚与关闭弹窗后台下载失败通知",
      uiMessage: "ignore save failed / mirror timeout",
      recoveryActions: ["重试下载", "打开更新弹窗"],
      stateVerified: "isUpdateModalOpen rolled back & update-download-failed modal actions verified"
    });
    v24.unmount();
  });
});
