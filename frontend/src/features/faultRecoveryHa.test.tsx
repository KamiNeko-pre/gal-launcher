import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import App from "../App";
import { createPreviewLauncherApi, resetLauncherApi, setLauncherApi } from "../api/client";
import { resetLauncherEventBus, setLauncherEventBus, type LauncherEventBus, type LauncherEventMap, type LauncherEventName } from "../api/events";
import { FaultRecoveryModal } from "../components/FaultRecoveryModal";
import { classifyFault } from "../components/faultDiagnostics";
import type { EnhancementToolStatus, Game } from "../domain/types";
import { useFilterStore } from "../stores/filterStore";
import { useLibraryStore } from "../stores/libraryStore";
import { useSessionStore } from "../stores/sessionStore";
import { useTaskStore } from "../stores/taskStore";
import { useUiStore } from "../stores/uiStore";
import { ArchiveGamePanel } from "./detail-sheet/ArchiveGamePanel";
import { DetailSheet } from "./detail-sheet/DetailSheet";
import { GameEditorModal } from "./detail-sheet/GameEditorModal";
import { MetadataCandidateModal } from "./detail-sheet/MetadataCandidateModal";
import { CoverPickerModal } from "./cover-picker/CoverPickerModal";
import { launchGameWithRecovery } from "./launch/launchGameWithRecovery";
import { CacheSettingsSection } from "./settings/CacheSettingsSection";
import { EnhancementToolsSection } from "./settings/EnhancementToolsSection";
import { SettingsModal } from "./settings/SettingsModal";

const baseGame: Game = {
  id: "g-ha",
  title: "千恋万花",
  originalTitle: "千恋*万花",
  developer: "Yuzusoft",
  status: "进行中",
  installPath: "D:\\Games\\Senren",
  executablePath: "D:\\Games\\Senren\\Senren.exe",
  workingDirectory: "D:\\Games\\Senren",
  localeEmulator: { enabled: false, executablePath: "" },
  magpieEnabled: false
};

const wishlistGame: Game = {
  id: "g-wish",
  title: "未发售新作",
  status: "想玩"
};

const notInstalledTools: EnhancementToolStatus[] = [
  {
    id: "localeEmulator",
    name: "Locale Emulator",
    version: "2.5.0.1",
    sourceUrl: "https://example.com/le",
    license: "LGPL-3.0",
    executable: "LEProc.exe",
    status: "not-installed",
    executablePath: null,
    reused: false
  },
  {
    id: "magpie",
    name: "Magpie",
    version: "0.11.1",
    sourceUrl: "https://example.com/magpie",
    license: "GPL-3.0",
    executable: "Magpie.exe",
    status: "not-installed",
    executablePath: null,
    reused: false
  },
  {
    id: "lunaTranslator",
    name: "LunaTranslator",
    version: "latest",
    sourceUrl: "https://example.com/luna",
    license: "GPL-3.0",
    executable: "LunaTranslator.exe",
    status: "not-installed",
    executablePath: null,
    reused: false
  }
];

describe("v3.0 High-Availability & Restrained Fault Recovery", () => {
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

  it("FaultRecoveryModal deduplicates by id, renders one modal at a time, closes instantly on Esc/backdrop/X even after failed recovery, and redacts copied diagnostics", async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, "clipboard", {
      value: { writeText },
      configurable: true
    });

    const u = useUiStore.getState();
    const id1 = u.pushErrorNotice({
      id: "same-id",
      code: "runtime-quarantined-or-missing",
      title: "安装 LunaTranslator 失败",
      guidance: "初次说明",
      details: "https://user:secret@example.com/api?token=secret123 sk-testsecretkey1234567890"
    });
    // Same id replaces instead of stacking
    u.pushErrorNotice({
      id: "same-id",
      code: "runtime-quarantined-or-missing",
      title: "安装 LunaTranslator 失败",
      guidance: "更新后的说明",
      details: "Defender quarantined LunaTranslator.exe?api_key=mysecret",
      actions: [
        {
          label: "一定会失败的修复",
          variant: "primary",
          run: async () => {
            throw new Error("二次失败 sk-anothersecret1234567890");
          }
        }
      ]
    });
    expect(useUiStore.getState().errorNotices).toHaveLength(1);

    // Push a second modal notice -> still renders only ONE dialog with compact pager 2/2
    const id2 = u.pushErrorNotice({
      id: "second-id",
      code: "magpie_exited_early",
      title: "Magpie 启动后立即退出",
      guidance: "可能缺少 VC++ 运行库",
      details: "exit code -1073741515"
    });

    render(<FaultRecoveryModal />);
    expect(screen.getAllByRole("alertdialog")).toHaveLength(1);
    expect(screen.getByText("Magpie 启动后立即退出")).toBeInTheDocument();
    expect(screen.getByText("2 / 2")).toBeInTheDocument();
    // Auto-classified steps for VC++
    expect(screen.getByText(/Visual C\+\+ 2015-2022/)).toBeInTheDocument();

    // Esc closes top modal notice immediately and shows first notice
    fireEvent.keyDown(window, { key: "Escape" });
    expect(useUiStore.getState().errorNotices.some((n) => n.id === id2)).toBe(false);
    expect(screen.getByText("安装 LunaTranslator 失败")).toBeInTheDocument();

    // Copy sanitized diagnostic report
    const summaryEl = screen.getByText("技术详情");
    expect(summaryEl).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: /复制诊断信息/ }));
    await waitFor(() => expect(writeText).toHaveBeenCalledTimes(1));
    const copiedText = writeText.mock.calls[0][0] as string;
    expect(copiedText).not.toContain("mysecret");
    expect(copiedText).toContain("[已隐藏]");

    // Recovery action fails -> details update (sanitized) AND close button / backdrop STILL closes immediately
    fireEvent.click(screen.getByRole("button", { name: "一定会失败的修复" }));
    await waitFor(() => {
      const n = useUiStore.getState().errorNotices.find((item) => item.id === id1);
      expect(n?.details).toContain("二次失败");
      expect(n?.details).not.toContain("sk-anothersecret1234567890");
    });

    // Backdrop click closes immediately even after failed recovery
    const backdrop = document.querySelector(".fault-recovery-backdrop")!;
    fireEvent.click(backdrop);
    expect(useUiStore.getState().errorNotices).toHaveLength(0);
  });

  it("classifyFault covers high-frequency Windows error categories", () => {
    expect(classifyFault({ message: "429 too many requests" }).category).toBe("rate_limit");
    expect(classifyFault({ message: "401 unauthorized invalid api key" }).category).toBe("auth");
    expect(classifyFault({ message: "Access is denied" }).category).toBe("permission");
    expect(classifyFault({ message: "The process cannot access the file because it is being used by another process" }).category).toBe("file_locked");
    expect(classifyFault({ message: "SHA-256 mismatch" }).category).toBe("checksum");
    expect(classifyFault({ message: "dial tcp: i/o timeout" }).category).toBe("network");
  });

  it("EnhancementToolsSection requires two-step confirmation for both install and redeploy, and shows modal recovery on failure", async () => {
    const api = createPreviewLauncherApi([baseGame]);
    const toolsWithAvailable: EnhancementToolStatus[] = [
      { ...notInstalledTools[0], status: "available", executablePath: "D:\\Tools\\LE\\LEProc.exe" },
      notInstalledTools[1],
      notInstalledTools[2]
    ];
    vi.spyOn(api.integration, "getEnhancementTools").mockResolvedValue(toolsWithAvailable);
    const installSpy = vi
      .spyOn(api.integration, "installEnhancementTool")
      .mockRejectedValueOnce(new Error("dial tcp timeout"));

    setLauncherApi(api);
    render(
      <>
        <EnhancementToolsSection />
        <FaultRecoveryModal />
      </>
    );

    const redeployBtn = await screen.findByRole("button", { name: "重新部署" });
    fireEvent.click(redeployBtn);
    expect(installSpy).not.toHaveBeenCalled();
    expect(screen.getByRole("region", { name: "确认部署 Locale Emulator" })).toBeInTheDocument();
    expect(screen.getByText(/约 154 KB/)).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "确认重新下载部署" }));
    await waitFor(() => expect(installSpy).toHaveBeenCalledWith("localeEmulator", undefined));

    // Failure opens FaultRecoveryModal with 3 actionable buttons
    expect(await screen.findByRole("alertdialog")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "重试下载安装" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "选择已有 LEProc.exe" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "导入本地安装包" })).toBeInTheDocument();
  });

  it("GameEditorModal protects unsaved edits on Esc/backdrop and discards cleanly on second Esc or confirm", async () => {
    const api = createPreviewLauncherApi([baseGame]);
    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);
    useUiStore.getState().openEditor(baseGame.id);

    render(<GameEditorModal />);
    const titleInput = await screen.findByLabelText("标题");
    fireEvent.change(titleInput, { target: { value: "修改后的标题" } });

    // First Esc / backdrop click asks confirmation instead of silently dropping edits
    fireEvent.keyDown(window, { key: "Escape" });
    expect(screen.getByText("当前资料有未保存的修改，是否放弃？")).toBeInTheDocument();
    expect(useUiStore.getState().editingGameId).toBe(baseGame.id);

    // Clicking "继续编辑" dismisses confirmation and keeps edits
    fireEvent.click(screen.getByRole("button", { name: "继续编辑" }));
    expect(screen.queryByText("当前资料有未保存的修改，是否放弃？")).toBeNull();
    expect((screen.getByLabelText("标题") as HTMLInputElement).value).toBe("修改后的标题");

    // Backdrop click triggers confirmation again, "放弃修改" closes cleanly
    fireEvent.click(document.querySelector(".modal-backdrop")!);
    fireEvent.click(screen.getByRole("button", { name: "放弃修改" }));
    expect(useUiStore.getState().editingGameId).toBeNull();
  });

  it("ArchiveGamePanel requires explicit path warning confirmation before moving files to recycle bin", async () => {
    const api = createPreviewLauncherApi([baseGame]);
    const archiveSpy = vi.spyOn(api.backup, "archiveGame").mockResolvedValue({
      game: { ...baseGame, archived: true, executablePath: "", installPath: "" },
      movedToRecycleBin: true
    });
    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);

    render(<ArchiveGamePanel game={baseGame} backups={[]} busy={false} onBusyChange={() => {}} onBackupCreated={() => {}} />);
    fireEvent.click(screen.getByRole("button", { name: /封存作品/ }));
    fireEvent.click(screen.getByLabelText(/移入 Windows 回收站/));

    expect(screen.getByText(/D:\\Games\\Senren/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "确认封存" }));
    expect(archiveSpy).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole("button", { name: "确认移入回收站并封存" }));
    await waitFor(() =>
      expect(archiveSpy).toHaveBeenCalledWith(expect.objectContaining({ gameId: baseGame.id, moveFilesToRecycleBin: true }))
    );
  });

  it("CloudSync surfaces load errors and SettingsModal warns on unsaved tab switch", async () => {
    const api = createPreviewLauncherApi([baseGame]);
    vi.spyOn(api.backup, "getCloudSyncSettings").mockRejectedValueOnce(new Error("cloud config corrupt"));
    setLauncherApi(api);

    useUiStore.getState().setIsThemeOpen(true, "data");
    render(
      <>
        <SettingsModal />
        <FaultRecoveryModal />
      </>
    );

    expect(await screen.findByText(/cloud config corrupt/)).toBeInTheDocument();

    const dirInput = await screen.findByLabelText("本地同步目录");
    expect(dirInput).toBeDisabled();

    fireEvent.click(screen.getByRole("button", { name: "重试加载" }));
    await waitFor(() => expect(dirInput).not.toBeDisabled());
    fireEvent.change(dirInput, { target: { value: "D:\\UnsavedCloud" } });

    // Switching tabs with unsaved cloud draft warns user instead of silently dropping
    fireEvent.click(screen.getByRole("tab", { name: "外观与主题" }));
    expect(screen.getByText(/当前设置页有未保存的改动/)).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "放弃改动并继续" }));
    expect(screen.getByRole("tab", { name: "外观与主题" })).toHaveAttribute("aria-selected", "true");
  });

  it("CacheSettingsSection rolls back limitBytes when setCacheLimit fails", async () => {
    const api = createPreviewLauncherApi([baseGame]);
    vi.spyOn(api.cover, "getCacheStats").mockResolvedValue({
      root: "D:\\Cache",
      directories: [],
      totalFiles: 0,
      totalBytes: 0,
      limitBytes: 1024 * 1024 * 1024
    });
    vi.spyOn(api.cover, "setCacheLimit").mockRejectedValue(new Error("permission denied"));
    setLauncherApi(api);

    render(<CacheSettingsSection />);
    const select = (await screen.findByLabelText("缓存容量上限")) as HTMLSelectElement;
    await waitFor(() => expect(select.value).toBe(String(1024 * 1024 * 1024)));

    fireEvent.change(select, { target: { value: String(256 * 1024 * 1024) } });
    await waitFor(() => expect(useUiStore.getState().errorNotices.some((n) => n.title === "保存缓存上限失败")).toBe(true));
    expect(select.value).toBe(String(1024 * 1024 * 1024));
  });

  it("Wishlist virtual game blocks absurd launch/tool download and offers bind-file action", async () => {
    const api = createPreviewLauncherApi([wishlistGame]);
    const launchSpy = vi.spyOn(api.session, "launchGame");
    const installSpy = vi.spyOn(api.integration, "installEnhancementTool");
    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);

    await launchGameWithRecovery(wishlistGame);
    expect(launchSpy).not.toHaveBeenCalled();
    expect(useUiStore.getState().errorNotices.some((n) => n.code === "WISHLIST_UNBOUND")).toBe(true);

    useUiStore.getState().dismissAllErrorNotices();
    useFilterStore.getState().setSelectedId(wishlistGame.id);
    useUiStore.getState().setIsInfoOpen(true);
    render(<DetailSheet />);
    fireEvent.click(screen.getByRole("button", { name: "一键转区" }));
    expect(installSpy).not.toHaveBeenCalled();
    expect(
      useUiStore.getState().errorNotices.some((n) => n.title.includes("想玩作品") && n.actionLabel === "选择启动文件")
    ).toBe(true);
  });

  it("App surfaces empty drop feedback, metadata queue init error, and searchDiagnostics bus events", async () => {
    const listeners = new Map<string, Array<(payload: unknown) => void>>();
    let dropHandler: ((payload: { x: number; y: number; paths: string[] }) => void) | null = null;
    const bus: LauncherEventBus = {
      on<K extends LauncherEventName>(event: K, handler: (payload: LauncherEventMap[K]) => void) {
        const list = listeners.get(event) || [];
        list.push(handler as (payload: unknown) => void);
        listeners.set(event, list);
        return () => {};
      },
      onNativeFileDrop(handler) {
        dropHandler = handler;
        return () => {};
      }
    };
    setLauncherEventBus(bus);

    const api = createPreviewLauncherApi([baseGame]);
    vi.spyOn(api.metadata, "getMetadataQueue").mockRejectedValue(new Error("queue db offline"));
    vi.spyOn(api.import, "importDroppedPaths").mockResolvedValue({
      games: [],
      scanResult: {
        rootPath: "D:\\Empty",
        scannedFiles: 12,
        skippedLinks: 0,
        skippedDirectories: 0,
        limitReached: false,
        candidates: [],
        items: []
      }
    });
    setLauncherApi(api);

    render(<App />);
    await waitFor(() => expect(useTaskStore.getState().metadataQueue.error).toContain("queue db offline"));

    act(() => {
      listeners.get("cover:searchDiagnostics")?.forEach((cb) =>
        cb({
          gameId: "g-ha",
          scope: "cover",
          totalSources: 2,
          succeededSources: 1,
          failedSources: [{ source: "IGDB", status: "auth_failed", message: "missing key" }]
        })
      );
    });
    expect(useTaskStore.getState().searchDiagnostics.cover["g-ha"].failedSources[0].source).toBe("IGDB");

    await act(async () => {
      dropHandler?.({ x: 0, y: 0, paths: ["D:\\Empty"] });
    });
    expect(await screen.findByText("拖入路径未导入新游戏")).toBeInTheDocument();

    act(() => {
      listeners.get("metadata:queueError")?.forEach((cb) => cb({ message: "后台匹配意外中断" }));
      listeners.get("backup:autoFailed")?.forEach((cb) => cb({ gameId: "g-ha", message: "目录只读" }));
      listeners.get("backup:autoSyncFailed")?.forEach((cb) => cb({ gameId: "g-ha", message: "WebDAV 401" }));
    });
    expect(useTaskStore.getState().metadataQueue.error).toContain("后台匹配意外中断");
    expect(useUiStore.getState().errorNotices.some((n) => n.id === "auto-backup-g-ha" && n.severity === "banner")).toBe(true);
    expect(useUiStore.getState().errorNotices.some((n) => n.id === "auto-sync-g-ha" && n.severity === "banner")).toBe(true);
  });

  it("Steam launch without sessionId only acknowledges the request, uac-cancelled shows toast, and cancelled-with-details surfaces running hint", async () => {
    const steamGame: Game = { ...baseGame, id: "g-steam", executablePath: "steam://rungameid/12345" };
    const api = createPreviewLauncherApi([steamGame]);
    const launchSpy = vi
      .spyOn(api.session, "launchGame")
      .mockResolvedValueOnce({ launched: true, tracked: false })
      .mockResolvedValueOnce({ launched: false, reason: "uac-cancelled" })
      .mockResolvedValueOnce({ launched: false, reason: "cancelled", details: "游戏进程已存在但窗口未响应" });
    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);

    await launchGameWithRecovery(steamGame);
    expect(useUiStore.getState().errorNotices).toHaveLength(0);
    expect(useUiStore.getState().toastNotice).toBe("已向 Steam 发送启动请求");

    await launchGameWithRecovery(steamGame);
    expect(useUiStore.getState().errorNotices).toHaveLength(0);
    expect(useUiStore.getState().toastNotice).toContain("已取消管理员权限授权");

    await launchGameWithRecovery(steamGame);
    expect(launchSpy).toHaveBeenCalledTimes(3);
    expect(useUiStore.getState().errorNotices[0]?.title).toBe("游戏正在运行或启动中");
  });

  it("Fixed-id error notice preserves new notice when onRecover catches and re-pushes same id, and auto-suggested buttons execute", async () => {
    const api = createPreviewLauncherApi([baseGame]);
    const openExtSpy = vi.spyOn(api.window, "openExternalUrl").mockResolvedValue();
    setLauncherApi(api);

    let attempt = 0;
    const retrySameId = async () => {
      attempt += 1;
      try {
        throw new Error(`第 ${attempt} 次失败`);
      } catch (err) {
        useUiStore.getState().pushErrorNotice({
          id: "fixed-notice",
          code: "magpie_exited_early",
          title: "Magpie 启动异常",
          guidance: "需要 VC++ 运行库",
          details: (err as Error).message,
          actions: [{ label: "重试启动", variant: "primary", run: retrySameId }]
        });
      }
    };

    useUiStore.getState().pushErrorNotice({
      id: "fixed-notice",
      code: "magpie_exited_early",
      title: "Magpie 启动异常",
      guidance: "需要 VC++ 运行库",
      details: "初始失败",
      actions: [{ label: "重试启动", variant: "primary", run: retrySameId }]
    });

    render(<FaultRecoveryModal />);
    fireEvent.click(screen.getByRole("button", { name: "重试启动" }));
    await waitFor(() => expect(attempt).toBe(1));
    // Notice MUST still be visible with updated details instead of evaporating!
    expect(screen.getByRole("alertdialog")).toBeInTheDocument();
    expect(useUiStore.getState().errorNotices.find((n) => n.id === "fixed-notice")?.details).toBe("第 1 次失败");

    // Auto-appended suggested action ("下载 VC++ 运行库") must actually run instead of being a dead button
    const vcBtn = screen.getByRole("button", { name: "下载 VC++ 运行库" });
    fireEvent.click(vcBtn);
    await waitFor(() => expect(openExtSpy).toHaveBeenCalledTimes(1));
  });

  it("Mounted App Esc chain protects GameEditorModal & SettingsModal dirty drafts and dismisses paged FaultRecoveryModal item", async () => {
    const api = createPreviewLauncherApi([baseGame]);
    setLauncherApi(api);
    render(<App />);
    await waitFor(() => expect(useLibraryStore.getState().hydrated).toBe(true));

    // 1. Paged FaultRecoveryModal closes currently viewed item (1/2), not the last item (2/2)
    act(() => {
      useUiStore.getState().pushErrorNotice({ id: "n1", title: "故障一", guidance: "说明一" });
      useUiStore.getState().pushErrorNotice({ id: "n2", title: "故障二", guidance: "说明二" });
    });
    expect(screen.getByText("故障二")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "上一条提示" }));
    expect(screen.getByText("故障一")).toBeInTheDocument();
    fireEvent.keyDown(window, { key: "Escape" });
    expect(useUiStore.getState().errorNotices.map((n) => n.id)).toEqual(["n2"]);
    fireEvent.keyDown(window, { key: "Escape" });
    expect(useUiStore.getState().errorNotices).toHaveLength(0);

    // 2. GameEditorModal dirty draft Esc protection inside full mounted App
    act(() => useUiStore.getState().openEditor(baseGame.id));
    const titleInput = await screen.findByLabelText("标题");
    fireEvent.change(titleInput, { target: { value: "未保存的新标题" } });
    fireEvent.keyDown(window, { key: "Escape" });
    expect(useUiStore.getState().editingGameId).toBe(baseGame.id);
    expect(screen.getByText("当前资料有未保存的修改，是否放弃？")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "放弃修改" }));
    expect(useUiStore.getState().editingGameId).toBeNull();

    // 3. SettingsModal dirty draft Esc protection inside full mounted App
    act(() => useUiStore.getState().setIsThemeOpen(true, "data"));
    const dirInput = await screen.findByLabelText("本地同步目录");
    await waitFor(() => expect(dirInput).not.toBeDisabled());
    fireEvent.change(dirInput, { target: { value: "D:\\UnsavedEscSync" } });
    fireEvent.keyDown(window, { key: "Escape" });
    expect(useUiStore.getState().isThemeOpen).toBe(true);
    expect(screen.getByText(/当前设置页有未保存的改动/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "放弃改动并继续" }));
    expect(useUiStore.getState().isThemeOpen).toBe(false);
  });

  it("DetailSheet Bangumi retry gives clear toast feedback on no_match", async () => {
    const gameNoBgm: Game = { ...baseGame, bgmRatingStatus: "network_error" };
    const api = createPreviewLauncherApi([gameNoBgm]);
    vi.spyOn(api.metadata, "lookupBangumiRating").mockResolvedValue({ ...gameNoBgm, bgmRatingStatus: "no_match" });
    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);
    useFilterStore.getState().setSelectedId(gameNoBgm.id);
    useUiStore.getState().setIsInfoOpen(true);

    render(<DetailSheet />);
    fireEvent.click(screen.getByRole("button", { name: /重新查询/ }));
    await waitFor(() => expect(useUiStore.getState().toastNotice).toContain("未在 Bangumi 匹配到该作品评分"));
  });

  it("Real entry-point E2E: EnhancementToolsSection Defender quarantine surfaces un-truncated 打开目录 button, real backend error code, and visible copy diagnostic outside details", async () => {
    const api = createPreviewLauncherApi([baseGame]);
    vi.spyOn(api.integration, "getEnhancementTools").mockResolvedValue(notInstalledTools);
    vi.spyOn(api.integration, "installEnhancementTool").mockRejectedValueOnce(
      new Error("[ERR:IO_ERROR:runtime-quarantined-or-missing] LunaTranslator.exe 被 Defender 隔离：C:\\Tools\\Luna\\LunaTranslator.exe")
    );
    const openPathSpy = vi.spyOn(api.window, "openPath").mockResolvedValue(undefined);
    setLauncherApi(api);

    render(
      <>
        <EnhancementToolsSection />
        <FaultRecoveryModal />
      </>
    );

    const installBtns = await screen.findAllByRole("button", { name: "一键安装" });
    // 3rd tool is LunaTranslator
    fireEvent.click(installBtns[2]);
    fireEvent.click(screen.getByRole("button", { name: "确认在线下载安装" }));

    const dialog = await screen.findByRole("alertdialog");
    expect(dialog).toBeInTheDocument();
    // Real backend code preserved (not overwritten with "enhancement-install-lunaTranslator")
    expect(screen.getByText("IO_ERROR")).toBeInTheDocument();
    // Copy diagnostic button is directly outside <details>
    const copyBtn = screen.getByRole("button", { name: "复制诊断信息" });
    expect(copyBtn.closest("details")).toBeNull();
    // High-specificity "打开目录" button survived priority merge and actually opens C:\Tools\Luna
    const openDirBtn = screen.getByRole("button", { name: "打开目录" });
    fireEvent.click(openDirBtn);
    await waitFor(() => expect(openPathSpy).toHaveBeenCalledWith("C:\\Tools\\Luna"));
  });

  it("Real entry-point E2E: DetailSheet Magpie VC++ early-exit surfaces un-truncated 下载 VC++ 运行库 button and opens download page", async () => {
    const api = createPreviewLauncherApi([baseGame]);
    vi.spyOn(api.integration, "getEnhancementTools").mockResolvedValue(notInstalledTools);
    vi.spyOn(api.integration, "installEnhancementTool").mockRejectedValueOnce(
      new Error("[ERR:IO_ERROR:magpie_exited_early] Magpie 启动后立即退出 (0xc0000135)")
    );
    const openExtSpy = vi.spyOn(api.window, "openExternalUrl").mockResolvedValue(undefined);
    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);
    useFilterStore.getState().setSelectedId(baseGame.id);
    useUiStore.getState().setIsInfoOpen(true);

    render(
      <>
        <DetailSheet />
        <FaultRecoveryModal />
      </>
    );

    fireEvent.click(screen.getByRole("button", { name: "一键超分" }));
    fireEvent.click(await screen.findByRole("button", { name: "没有，去下载" }));
    fireEvent.click(await screen.findByRole("button", { name: "确认在线下载安装" }));

    const vcBtn = await screen.findByRole("button", { name: "下载 VC++ 运行库" });
    fireEvent.click(vcBtn);
    await waitFor(() =>
      expect(openExtSpy).toHaveBeenCalledWith(expect.stringContaining("latest-supported-vc-redist"))
    );
  });

  it("Real entry-point E2E: CoverPickerModal avoids duplicate close button & shows single-button loading; MetadataCandidateModal retries only resolveMetadataReview", async () => {
    const api = createPreviewLauncherApi([baseGame]);
    vi.spyOn(api.cover, "findCoverCandidates").mockResolvedValue([
      {
        id: "c1",
        source: "Steam",
        title: "千恋万花",
        path: "D:\\Covers\\hero.jpg",
        width: 1920,
        height: 620,
        score: 200,
        reason: "Steam Hero"
      }
    ]);
    let resolveSecondPatch: (() => void) | null = null;
    const patchSpy = vi
      .spyOn(api.library, "patchGame")
      .mockRejectedValueOnce(new Error("[ERR:IO_ERROR] 文件被占用"))
      .mockImplementationOnce(
        () =>
          new Promise((resolve) => {
            resolveSecondPatch = () => resolve({ ...baseGame, backgroundPath: "D:\\Covers\\hero.jpg" });
          })
      );
    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);
    useUiStore.getState().openCoverPicker(baseGame.id);

    const { unmount } = render(
      <>
        <CoverPickerModal />
        <FaultRecoveryModal />
      </>
    );

    const candidateBtn = await screen.findByRole("button", { name: /Steam/ });
    fireEvent.click(candidateBtn);

    const dialog = await screen.findByRole("alertdialog");
    expect(within(dialog).queryByRole("button", { name: "换一张" })).toBeNull();
    const retryBtn = within(dialog).getByRole("button", { name: "重试应用" });
    const localBtn = within(dialog).getByRole("button", { name: "选择本地图片" });
    fireEvent.click(retryBtn);

    // Only clicked button shows "处理中…"; sibling button keeps its own label while disabled
    await waitFor(() => expect(retryBtn.textContent).toBe("处理中…"));
    expect(localBtn.textContent).toBe("选择本地图片");
    expect(localBtn).toBeDisabled();
    act(() => resolveSecondPatch?.());
    await waitFor(() => expect(patchSpy).toHaveBeenCalledTimes(2));
    unmount();

    // MetadataCandidateModal reviewMode: applyMetadataPatch succeeds once, resolveMetadataReview fails -> retry must NOT re-call applyMetadataPatch
    const reviewGame: Game = {
      ...baseGame,
      metadataReviewCandidates: [
        {
          source: "vndb",
          sourceId: "v19073",
          title: "千恋*万花",
          originalTitle: "千恋*万花",
          developer: "Yuzusoft",
          releaseDate: "2016-07-29",
          descriptionPreview: "简介预览",
          coverUrl: "",
          confidence: 0.8
        }
      ]
    };
    const api2 = createPreviewLauncherApi([reviewGame]);
    const applyPatchSpy = vi.spyOn(api2.metadata, "applyMetadataPatch").mockResolvedValue(reviewGame);
    const resolveReviewSpy = vi
      .spyOn(api2.metadata, "resolveMetadataReview")
      .mockRejectedValueOnce(new Error("queue write busy"))
      .mockResolvedValueOnce({ id: reviewGame.id, status: "completed", game: reviewGame });
    setLauncherApi(api2);
    useUiStore.getState().reset();
    await useLibraryStore.getState().hydrate(api2);
    useUiStore.getState().openMetadataPicker(reviewGame.id, true);

    render(
      <>
        <MetadataCandidateModal />
        <FaultRecoveryModal />
      </>
    );

    const reviewCandidateBtn = (await screen.findByText("千恋*万花")).closest("button")!;
    fireEvent.click(reviewCandidateBtn);
    const retrySyncBtn = await screen.findByRole("button", { name: "重试同步队列状态" });
    expect(applyPatchSpy).toHaveBeenCalledTimes(1);
    expect(resolveReviewSpy).toHaveBeenCalledTimes(1);

    fireEvent.click(retrySyncBtn);
    await waitFor(() => expect(resolveReviewSpy).toHaveBeenCalledTimes(2));
    expect(applyPatchSpy).toHaveBeenCalledTimes(1);
  });
});
