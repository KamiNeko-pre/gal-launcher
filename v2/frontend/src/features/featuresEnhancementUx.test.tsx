import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createPreviewLauncherApi, resetLauncherApi, setLauncherApi } from "../api/client";
import type { EnhancementToolStatus, Game } from "../domain/types";
import { useFilterStore } from "../stores/filterStore";
import { useLibraryStore } from "../stores/libraryStore";
import { useSessionStore } from "../stores/sessionStore";
import { useTaskStore } from "../stores/taskStore";
import { useUiStore } from "../stores/uiStore";
import { DetailSheet } from "./detail-sheet/DetailSheet";
import { GameEditorModal } from "./detail-sheet/GameEditorModal";
import { MetadataCandidateModal } from "./detail-sheet/MetadataCandidateModal";
import { launchGameWithRecovery } from "./launch/launchGameWithRecovery";
import { EnhancementToolsSection } from "./settings/EnhancementToolsSection";

function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (reason?: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

const sampleGame: Game = {
  id: "g-i3",
  title: "苍之彼方的四重奏",
  originalTitle: "蒼の彼方のフォーリズム",
  developer: "sprite",
  status: "进行中",
  executablePath: "D:\\Games\\aokana\\aokana.exe",
  workingDirectory: "D:\\Games\\aokana",
  localeEmulator: { enabled: false, executablePath: "" },
  magpieEnabled: false
};

const notInstalledTools: EnhancementToolStatus[] = [
  {
    id: "localeEmulator",
    name: "Locale Emulator",
    version: "2.5.0.1",
    sourceUrl: "https://github.com/xupefei/Locale-Emulator/releases",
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
    sourceUrl: "https://github.com/Blinue/Magpie/releases",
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
    sourceUrl: "https://github.com/HIllya51/LunaTranslator/releases",
    license: "GPL-3.0",
    executable: "LunaTranslator.exe",
    status: "not-installed",
    executablePath: null,
    reused: false
  }
];

describe("i3 one-click enhancement loops & UX fixes (B3/B7/B8)", () => {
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

  it("DetailSheet asks for existing exe path first, never downloads unasked, and asks download confirmation before installing LE/Magpie/LunaTranslator", async () => {
    const api = createPreviewLauncherApi([{ ...sampleGame }]);
    const toolsState = notInstalledTools.map((t) => ({ ...t }));
    vi.spyOn(api.integration, "getEnhancementTools").mockImplementation(async () => toolsState.map((t) => ({ ...t })));
    const pickSpy = vi.spyOn(api.import, "pickLaunchFile").mockResolvedValueOnce({
      title: "LEProc",
      executablePath: "C:\\Existing\\LE\\LEProc.exe",
      installPath: "C:\\Existing\\LE",
      workingDirectory: "C:\\Existing\\LE"
    });
    const selectExistingSpy = vi.spyOn(api.integration, "selectExistingEnhancementTool").mockResolvedValueOnce({
      ...notInstalledTools[0],
      status: "available",
      executablePath: "C:\\Existing\\LE\\LEProc.exe"
    });
    const installSpy = vi
      .spyOn(api.integration, "installEnhancementTool")
      .mockImplementationOnce(async () => {
        toolsState[1] = {
          ...toolsState[1],
          status: "available",
          executablePath: "D:\\Tools\\Magpie\\Magpie.exe"
        };
        return { ...toolsState[1] };
      })
      .mockRejectedValueOnce(new Error("镜像下载超时 1"))
      .mockRejectedValueOnce(new Error("镜像校验失败 2"))
      .mockImplementationOnce(async () => ({
        ...notInstalledTools[2],
        status: "available",
        executablePath: "D:\\Tools\\Luna\\LunaTranslator.exe"
      }));
    const lunaLaunchSpy = vi.spyOn(api.integration, "launchLunaForGame").mockResolvedValue({
      launched: true,
      executablePath: "D:\\Tools\\Luna\\LunaTranslator.exe",
      message: "已启动 LunaTranslator（独立游戏配置）"
    });
    const patchSpy = vi.spyOn(api.library, "patchGame");

    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);
    useFilterStore.getState().setSelectedId(sampleGame.id);
    useUiStore.getState().setIsInfoOpen(true);

    render(<DetailSheet />);

    // 1. Clicking 一键转区 when not installed MUST ask for existing exe first — zero download!
    fireEvent.click(screen.getByRole("button", { name: "一键转区" }));
    await waitFor(() => {
      expect(screen.getByRole("button", { name: "选择已有 LEProc.exe" })).toBeInTheDocument();
      expect(screen.getByRole("button", { name: "没有，去下载" })).toBeInTheDocument();
    });
    expect(installSpy).not.toHaveBeenCalled();

    // User binds existing LEProc.exe -> enables LE immediately without downloading
    fireEvent.click(screen.getByRole("button", { name: "选择已有 LEProc.exe" }));
    await waitFor(() => {
      expect(pickSpy).toHaveBeenCalledTimes(1);
      expect(selectExistingSpy).toHaveBeenCalledWith("localeEmulator", "C:\\Existing\\LE\\LEProc.exe");
      expect(useLibraryStore.getState().gamesById[sampleGame.id].localeEmulator).toEqual({
        enabled: true,
        executablePath: "C:\\Existing\\LE\\LEProc.exe"
      });
    });
    expect(installSpy).not.toHaveBeenCalled();
    expect(useUiStore.getState().toastNotice).toMatch(/已绑定已有 LEProc 并启用转区启动/);

    // 2. Clicking 一键超分 asks existing first -> clicking "没有，去下载" asks download confirmation -> ONLY after explicit confirm does it download!
    fireEvent.click(screen.getByRole("button", { name: "一键超分" }));
    await waitFor(() => {
      expect(screen.getByRole("button", { name: "选择已有 Magpie.exe" })).toBeInTheDocument();
    });
    expect(installSpy).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole("button", { name: "没有，去下载" }));
    expect(screen.getByRole("button", { name: "确认在线下载安装" })).toBeInTheDocument();
    expect(installSpy).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole("button", { name: "确认在线下载安装" }));
    await waitFor(() => {
      expect(installSpy).toHaveBeenCalledWith("magpie", undefined);
      expect(screen.getByRole("dialog", { name: "选择超分方案" })).toBeInTheDocument();
    });
    expect(useLibraryStore.getState().gamesById[sampleGame.id].magpieEnabled).not.toBe(true);

    // Choose "高清" preset in the standalone modal -> enables Magpie with "quality"
    fireEvent.click(screen.getByRole("radio", { name: /高清/ }));
    fireEvent.click(screen.getByRole("button", { name: "启用超分" }));
    await waitFor(() => {
      const updated = useLibraryStore.getState().gamesById[sampleGame.id];
      expect(updated.magpieEnabled).toBe(true);
      expect(updated.magpiePresetId).toBe("quality");
    });
    expect(useUiStore.getState().toastNotice).toMatch(/已下载安装并启用超分（高清）/);

    // Split button shows active preset and allows switching via caret without toggling off
    expect(screen.getByRole("button", { name: "超分 · 高清" })).toHaveAttribute("aria-pressed", "true");
    fireEvent.click(screen.getByRole("button", { name: "切换超分方案" }));
    expect(await screen.findByRole("dialog", { name: "切换超分方案" })).toBeInTheDocument();
    fireEvent.click(screen.getByRole("radio", { name: /^4K/ }));
    fireEvent.click(screen.getByRole("button", { name: "应用方案" }));
    await waitFor(() => {
      expect(useLibraryStore.getState().gamesById[sampleGame.id].magpiePresetId).toBe("fourK");
      expect(screen.getByRole("button", { name: "超分 · 4K" })).toBeInTheDocument();
    });

    // Turning Magpie off preserves chosen preset; clicking 一键超分 again directly reuses it without re-opening the modal
    fireEvent.click(screen.getByRole("button", { name: "超分 · 4K" }));
    await waitFor(() => {
      expect(useLibraryStore.getState().gamesById[sampleGame.id].magpieEnabled).toBe(false);
      expect(useLibraryStore.getState().gamesById[sampleGame.id].magpiePresetId).toBe("fourK");
    });
    fireEvent.click(screen.getByRole("button", { name: "一键超分" }));
    await waitFor(() => {
      expect(useLibraryStore.getState().gamesById[sampleGame.id].magpieEnabled).toBe(true);
      expect(useLibraryStore.getState().gamesById[sampleGame.id].magpiePresetId).toBe("fourK");
    });
    expect(screen.queryByRole("dialog", { name: "选择超分方案" })).toBeNull();

    // 3. Turn LE off, ask existing -> choose download -> simulate repeated download failure -> retry failure keeps notice visible with NEW details
    fireEvent.click(screen.getByRole("button", { name: "已启用转区" }));
    await waitFor(() => {
      expect(useLibraryStore.getState().gamesById[sampleGame.id].localeEmulator?.enabled).toBe(false);
    });
    const callsBeforeFail = patchSpy.mock.calls.length;
    fireEvent.click(screen.getByRole("button", { name: "一键转区" }));
    await waitFor(() => {
      expect(screen.getByRole("button", { name: "没有，去下载" })).toBeInTheDocument();
    });
    fireEvent.click(screen.getByRole("button", { name: "没有，去下载" }));
    fireEvent.click(screen.getByRole("button", { name: "确认在线下载安装" }));
    await waitFor(() => {
      const notice = useUiStore.getState().errorNotices.find((n) => n.diagnosticContext === "detail.install.localeEmulator");
      expect(notice).toBeDefined();
      expect(notice?.details).toContain("镜像下载超时 1");
      expect(notice?.actionLabel).toBe("重试下载安装");
      expect(notice?.secondaryLabel).toBe("前往设置/导入本地包");
    });
    expect(patchSpy.mock.calls.length).toBe(callsBeforeFail);
    expect(useLibraryStore.getState().gamesById[sampleGame.id].localeEmulator?.enabled).toBe(false);

    // Retry fails a second time -> new notice stays visible with updated details
    const firstNotice = useUiStore.getState().errorNotices.find((n) => n.diagnosticContext === "detail.install.localeEmulator")!;
    await useUiStore.getState().runRecoveryAction(firstNotice.id, "primary");
    const retryNotice = useUiStore.getState().errorNotices.find((n) => n.diagnosticContext === "detail.install.localeEmulator");
    expect(retryNotice).toBeDefined();
    expect(retryNotice?.id).not.toBe(firstNotice.id);
    expect(retryNotice?.details).toContain("镜像校验失败 2");

    await useUiStore.getState().runRecoveryAction(retryNotice!.id, "secondary");
    expect(useUiStore.getState().isThemeOpen).toBe(true);
    expect(useUiStore.getState().settingsSection).toBe("tools");

    // 4. Launch LunaTranslator with stale lunaPath + status="not-installed" -> still asks existing first, then confirms download!
    vi.spyOn(api.integration, "getTranslatorToolSettings").mockResolvedValue({
      lunaPath: "D:\\Missing\\OldLuna\\LunaTranslator.exe"
    });
    fireEvent.click(screen.getByRole("button", { name: /启动 LunaTranslator/ }));
    await waitFor(() => {
      expect(screen.getByRole("button", { name: "选择已有 LunaTranslator.exe" })).toBeInTheDocument();
    });
    expect(installSpy).not.toHaveBeenCalledWith("lunaTranslator", undefined);

    fireEvent.click(screen.getByRole("button", { name: "没有，去下载" }));
    fireEvent.click(screen.getByRole("button", { name: "确认在线下载安装" }));
    await waitFor(() => {
      expect(installSpy).toHaveBeenCalledWith("lunaTranslator", undefined);
      expect(lunaLaunchSpy).toHaveBeenCalledWith(sampleGame.id);
    });
    expect(useUiStore.getState().toastNotice).toMatch(/已下载安装并启动 LunaTranslator/);
  });

  it("DetailSheet clears stale terminal progress before starting confirmed enhancement install", async () => {
    const api = createPreviewLauncherApi([{ ...sampleGame }]);
    const pendingInstall = deferred<EnhancementToolStatus>();
    vi.spyOn(api.integration, "getEnhancementTools").mockResolvedValue(notInstalledTools);
    vi.spyOn(api.integration, "installEnhancementTool").mockImplementationOnce(() => pendingInstall.promise);
    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);
    useFilterStore.getState().setSelectedId(sampleGame.id);
    useUiStore.getState().setIsInfoOpen(true);

    // Seed previous failed terminal progress in taskStore
    useTaskStore.getState().updateEnhancementProgress({
      phase: "failed",
      toolId: "localeEmulator",
      version: "2.5.0.1",
      percent: null,
      error: "上次下载失败"
    });

    render(<DetailSheet />);
    fireEvent.click(screen.getByRole("button", { name: "一键转区" }));
    await waitFor(() => {
      expect(screen.getByRole("button", { name: "没有，去下载" })).toBeInTheDocument();
    });
    fireEvent.click(screen.getByRole("button", { name: "没有，去下载" }));
    fireEvent.click(screen.getByRole("button", { name: "确认在线下载安装" }));

    await waitFor(() => {
      expect(screen.getByRole("status")).toHaveTextContent("正在一键准备并部署工具，请稍候…");
    });
    expect(screen.queryByText(/上次下载失败/)).toBeNull();

    await act(async () => {
      pendingInstall.resolve({
        ...notInstalledTools[0],
        status: "available",
        executablePath: "D:\\Tools\\LE\\LEProc.exe"
      });
    });
  });

  it("launchGameWithRecovery asks existing LEProc.exe first, asks confirmation before download, and handles launch-without-locale", async () => {
    const gameWithLe: Game = {
      ...sampleGame,
      localeEmulator: { enabled: true, executablePath: "" }
    };
    const api = createPreviewLauncherApi([gameWithLe]);
    const launchSpy = vi
      .spyOn(api.session, "launchGame")
      .mockResolvedValueOnce({
        launched: false,
        reason: "locale-launch-unavailable",
        recovery: "select-locale-tool",
        details: "尚未安装 Locale Emulator"
      })
      .mockResolvedValueOnce({
        launched: false,
        reason: "locale-launch-unavailable",
        recovery: "select-locale-tool",
        details: "已有 LEProc 缺少运行库"
      })
      .mockResolvedValueOnce({
        launched: false,
        reason: "unsupported-architecture",
        recovery: "launch-without-locale",
        details: "64 位程序不支持通过 Locale Emulator 启动"
      })
      .mockResolvedValueOnce({
        launched: true,
        sessionId: "sess-ok",
        startedAt: "2026-12-04T12:00:00Z",
        tracked: true
      });
    const pickSpy = vi.spyOn(api.import, "pickLaunchFile").mockResolvedValueOnce({
      title: "LEProc",
      executablePath: "C:\\Existing\\LEProc.exe",
      installPath: "C:\\Existing",
      workingDirectory: "C:\\Existing"
    });
    const selectExistingSpy = vi.spyOn(api.integration, "selectExistingEnhancementTool").mockResolvedValueOnce({
      ...notInstalledTools[0],
      status: "available",
      executablePath: "C:\\Existing\\LEProc.exe"
    });
    const installSpy = vi.spyOn(api.integration, "installEnhancementTool").mockResolvedValue({
      ...notInstalledTools[0],
      status: "available",
      executablePath: "D:\\Tools\\LE\\LEProc.exe"
    });
    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);

    // Step 1: select-locale-tool asks for existing exe first (does NOT download)
    await launchGameWithRecovery(gameWithLe);
    const selectLeNotice = useUiStore.getState().errorNotices.find((n) => n.title === "未配置转区工具");
    expect(selectLeNotice?.actionLabel).toBe("选择已有 LEProc.exe");
    expect(selectLeNotice?.secondaryLabel).toBe("没有，去下载安装");

    // Primary binds existing exe and retries launch without downloading
    await useUiStore.getState().runRecoveryAction(selectLeNotice!.id, "primary");
    expect(pickSpy).toHaveBeenCalledTimes(1);
    expect(selectExistingSpy).toHaveBeenCalledWith("localeEmulator", "C:\\Existing\\LEProc.exe");
    expect(installSpy).not.toHaveBeenCalled();
    expect(launchSpy).toHaveBeenCalledTimes(2);

    // Step 2: second select-locale-tool -> user clicks "没有，去下载安装" -> shows explicit download confirmation first
    const secondLeNotice = useUiStore.getState().errorNotices.find((n) => n.title === "未配置转区工具");
    expect(secondLeNotice).toBeDefined();
    await useUiStore.getState().runRecoveryAction(secondLeNotice!.id, "secondary");
    expect(installSpy).not.toHaveBeenCalled();

    const confirmDownloadNotice = useUiStore.getState().errorNotices.find((n) => n.title === "确认下载 Locale Emulator");
    expect(confirmDownloadNotice?.actionLabel).toBe("确认下载安装并启动");
    await useUiStore.getState().runRecoveryAction(confirmDownloadNotice!.id, "primary");
    expect(installSpy).toHaveBeenCalledWith("localeEmulator");

    // Step 3: returns launch-without-locale -> disables LE and retries launch
    const withoutLeNotice = useUiStore.getState().errorNotices.find((n) => n.title === "转区工具不兼容当前游戏");
    expect(withoutLeNotice?.actionLabel).toBe("关闭转区直接启动");
    expect(withoutLeNotice?.secondaryLabel).toBe("检查配置");

    await useUiStore.getState().runRecoveryAction(withoutLeNotice!.id, "primary");
    expect(useLibraryStore.getState().gamesById[gameWithLe.id].localeEmulator?.enabled).toBe(false);
    expect(launchSpy).toHaveBeenCalledTimes(4);
    expect(useSessionStore.getState().activeSessions[gameWithLe.id]?.sessionId).toBe("sess-ok");
  });

  it("B3 MetadataCandidateModal shows clear applying banner and highlights active candidate while applyMetadataPatch is in flight", async () => {
    const api = createPreviewLauncherApi([sampleGame]);
    const pendingApply = deferred<Game>();
    vi.spyOn(api.metadata, "searchMetadataCandidates").mockResolvedValue([
      {
        source: "vndb",
        sourceId: "v12849",
        confidence: 0.96,
        title: "苍之彼方的四重奏",
        originalTitle: "蒼の彼方のフォーリズム",
        developer: "sprite",
        releaseDate: "2014-11-28",
        descriptionPreview: "简介内容",
        coverUrl: ""
      },
      {
        source: "vndb",
        sourceId: "v20000",
        confidence: 0.85,
        title: "苍之彼方的四重奏 EXTRA1",
        originalTitle: "蒼の彼方のフォーリズム EXTRA1",
        developer: "sprite",
        releaseDate: "2017-06-30",
        descriptionPreview: "外传内容",
        coverUrl: ""
      }
    ]);
    vi.spyOn(api.metadata, "applyMetadataPatch").mockImplementationOnce(() => pendingApply.promise);

    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);
    useUiStore.getState().openMetadataPicker(sampleGame.id, false);

    render(<MetadataCandidateModal />);
    const targetBtn = (await screen.findByText("苍之彼方的四重奏 EXTRA1")).closest("button")!;
    fireEvent.click(targetBtn);

    expect(screen.getByRole("status")).toHaveTextContent("正在应用《苍之彼方的四重奏 EXTRA1》的资料并下载简介与封面，请稍候…");
    expect(targetBtn).toHaveClass("is-applying");
    expect(targetBtn).toBeDisabled();
    expect(screen.getByText("正在应用并同步简介与封面…")).toBeInTheDocument();

    await act(async () => {
      pendingApply.resolve({ ...sampleGame, title: "苍之彼方的四重奏 EXTRA1" });
    });
    await waitFor(() => {
      expect(useUiStore.getState().metadataPickerGameId).toBeNull();
    });
  });

  it("B8 GameEditorModal shows .exe icon preview with graceful fallback and fills launch file + empty workingDirectory", async () => {
    const gameEmptyDir: Game = { ...sampleGame, executablePath: "D:\\Games\\old.exe", workingDirectory: "" };
    const api = createPreviewLauncherApi([gameEmptyDir]);
    const iconSpy = vi
      .spyOn(api.import, "getLaunchIconMetadata")
      .mockRejectedValueOnce(new Error("icon extract error"))
      .mockResolvedValue({
        fileName: "aokana.exe",
        exists: true,
        fileSize: 2048,
        modifiedAt: 1700000000000,
        shortcutError: null,
        iconDataUrl: "data:image/png;base64,iVBORw0KGgo=",
        iconSource: "exe",
        iconFallback: false,
        fileType: "EXE",
        targetPath: null,
        targetArguments: null,
        targetWorkingDirectory: null
      });
    const pickSpy = vi.spyOn(api.import, "pickLaunchFile").mockResolvedValue({
      title: "苍之彼方的四重奏",
      executablePath: "E:\\Gal\\Aokana\\aokana.exe",
      installPath: "E:\\Gal\\Aokana",
      workingDirectory: "E:\\Gal\\Aokana",
      launchFileType: "EXE",
      launchIconDataUrl: "data:image/png;base64,iVBORw0KGgo="
    });

    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);
    useUiStore.getState().openEditor(gameEmptyDir.id);

    const { container } = render(<GameEditorModal />);
    await waitFor(() => expect(iconSpy).toHaveBeenCalledWith("D:\\Games\\old.exe"));
    // Initial icon failure falls back gracefully without crashing
    expect(container.querySelector(".launch-file-icon.fallback")).not.toBeNull();

    fireEvent.click(screen.getByRole("button", { name: "选择文件" }));
    await waitFor(() => expect(pickSpy).toHaveBeenCalledWith("D:\\Games\\old.exe"));

    expect((screen.getByLabelText("启动文件") as HTMLInputElement).value).toBe("E:\\Gal\\Aokana\\aokana.exe");
    expect((screen.getByLabelText("工作目录") as HTMLInputElement).value).toBe("E:\\Gal\\Aokana");
    const iconImg = await screen.findByAltText("启动文件图标");
    expect(iconImg).toHaveClass("launch-file-icon");
    expect(iconImg).toHaveAttribute("src", "data:image/png;base64,iVBORw0KGgo=");
  });

  it("EnhancementToolsSection renders all 3 tool cards, maps Chinese progress phases with sourceLabel, and syncs lunaPath", async () => {
    const api = createPreviewLauncherApi([sampleGame]);
    vi.spyOn(api.integration, "getEnhancementTools").mockResolvedValue(notInstalledTools);
    vi.spyOn(api.integration, "installEnhancementTool").mockResolvedValue({
      ...notInstalledTools[2],
      status: "available",
      executablePath: "D:\\Tools\\Luna\\LunaTranslator.exe"
    });
    vi.spyOn(api.integration, "getTranslatorToolSettings")
      .mockResolvedValueOnce({ lunaPath: "" })
      .mockResolvedValueOnce({ lunaPath: "D:\\Tools\\Luna\\LunaTranslator.exe" });

    setLauncherApi(api);
    render(<EnhancementToolsSection />);

    expect(await screen.findByText(/Locale Emulator \(2\.5\.0\.1\)/)).toBeInTheDocument();
    expect(screen.getByText(/Magpie \(0\.11\.1\)/)).toBeInTheDocument();
    expect(screen.getByText(/LunaTranslator \(latest\)/)).toBeInTheDocument();
    expect(screen.getByText(/Windows Defender \/ 杀软拦截/)).toBeInTheDocument();

    // Check progress phase mappings
    act(() => {
      useTaskStore.getState().updateEnhancementProgress({
        phase: "checking",
        toolId: "lunaTranslator",
        version: "latest",
        percent: null
      });
    });
    expect(screen.getByRole("status")).toHaveTextContent("当前进度：正在检查工具环境…");

    act(() => {
      useTaskStore.getState().updateEnhancementProgress({
        phase: "downloading",
        toolId: "lunaTranslator",
        version: "latest",
        percent: 42,
        sourceLabel: "GitHub 直连"
      });
    });
    expect(screen.getByRole("status")).toHaveTextContent("当前进度：正在下载（GitHub 直连）… (42%)");

    act(() => {
      useTaskStore.getState().updateEnhancementProgress({
        phase: "verifying",
        toolId: "lunaTranslator",
        version: "latest",
        percent: 90
      });
    });
    expect(screen.getByRole("status")).toHaveTextContent("当前进度：正在校验 SHA-256… (90%)");

    act(() => {
      useTaskStore.getState().updateEnhancementProgress({
        phase: "deploying",
        toolId: "lunaTranslator",
        version: "latest",
        percent: 98
      });
    });
    expect(screen.getByRole("status")).toHaveTextContent("当前进度：正在解压部署… (98%)");

    act(() => {
      useTaskStore.getState().updateEnhancementProgress({
        phase: "using-local-archive",
        toolId: "lunaTranslator",
        version: "latest",
        percent: 50
      });
    });
    expect(screen.getByRole("status")).toHaveTextContent("当前进度：正在校验并部署本地压缩包… (50%)");

    act(() => {
      useTaskStore.getState().updateEnhancementProgress({
        phase: "cancelled",
        toolId: "lunaTranslator",
        version: "latest",
        percent: null
      });
    });
    expect(screen.getByRole("status")).toHaveTextContent("当前进度：已取消安装");

    act(() => {
      useTaskStore.getState().updateEnhancementProgress({
        phase: "failed",
        toolId: "lunaTranslator",
        version: "latest",
        percent: null,
        error: "SHA-256 mismatch"
      });
    });
    expect(screen.getByRole("status")).toHaveTextContent("当前进度：安装失败：SHA-256 mismatch");

    act(() => {
      useTaskStore.getState().updateEnhancementProgress({
        phase: "available",
        toolId: "lunaTranslator",
        version: "latest",
        percent: 100
      });
    });
    expect(screen.getByRole("status")).toHaveTextContent("当前进度：已部署就绪");

    // Trigger install on LunaTranslator card (3rd "一键安装" button): must ask confirmation first, NEVER download directly
    const installBtns = screen.getAllByRole("button", { name: "一键安装" });
    expect(installBtns).toHaveLength(3);
    fireEvent.click(installBtns[2]);

    expect(api.integration.installEnhancementTool).not.toHaveBeenCalled();
    expect(screen.getByRole("region", { name: "确认部署 LunaTranslator" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "确认在线下载安装" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "取消" })).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "确认在线下载安装" }));

    await waitFor(() => {
      expect((screen.getByLabelText("LunaTranslator 路径") as HTMLInputElement).value).toBe(
        "D:\\Tools\\Luna\\LunaTranslator.exe"
      );
    });
  });
});
