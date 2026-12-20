import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import App from "../App";
import { ApiError, createPreviewLauncherApi, resetLauncherApi, setLauncherApi } from "../api/client";
import type { CoverCandidate, Game, MetadataCandidate } from "../domain/types";
import { useFilterStore } from "../stores/filterStore";
import { useLibraryStore } from "../stores/libraryStore";
import { useSessionStore } from "../stores/sessionStore";
import { useTaskStore } from "../stores/taskStore";
import { useUiStore } from "../stores/uiStore";
import { BulkImportManager } from "./bulk-import/BulkImportModal";
import { CoverPickerModal } from "./cover-picker/CoverPickerModal";
import { GameEditorModal } from "./detail-sheet/GameEditorModal";
import { MetadataCandidateModal } from "./detail-sheet/MetadataCandidateModal";
import { launchGameWithRecovery } from "./launch/launchGameWithRecovery";
import { CacheSettingsSection } from "./settings/CacheSettingsSection";
import { EnhancementToolsSection } from "./settings/EnhancementToolsSection";
import { ProviderSettingsSection } from "./settings/ProviderSettingsSection";
import { runPortableImportWithFeedback } from "./trash-backup/TrashModal";

function deferred<T>() {
  let resolve!: (v: T) => void;
  let reject!: (e: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

const g1: Game = {
  id: "g1",
  title: "作品一",
  originalTitle: "First",
  executablePath: "D:\\Games\\g1\\g1.exe",
  workingDirectory: "D:\\Games\\g1",
  localeEmulator: { enabled: false, executablePath: "" }
};
const g2: Game = { id: "g2", title: "作品二", originalTitle: "Second" };

describe("i5 adversarial regressions (Probes 1-10)", () => {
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

  it("Probe 1 & 2: discards stale CoverPicker and MetadataCandidate responses after switch or cancel", async () => {
    const api = createPreviewLauncherApi([g1, g2]);
    const cov1 = deferred<CoverCandidate[]>();
    const cov2 = deferred<CoverCandidate[]>();
    const meta1 = deferred<MetadataCandidate[]>();
    const meta2 = deferred<MetadataCandidate[]>();

    vi.spyOn(api.cover, "findCoverCandidates")
      .mockImplementationOnce(() => cov1.promise)
      .mockImplementationOnce(() => cov2.promise);
    vi.spyOn(api.metadata, "searchMetadataCandidates")
      .mockImplementationOnce(() => meta1.promise)
      .mockImplementationOnce(() => meta2.promise);

    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);
    useUiStore.getState().openCoverPicker("g1");
    useUiStore.getState().openMetadataPicker("g1", false);

    render(
      <>
        <CoverPickerModal />
        <MetadataCandidateModal />
      </>
    );

    // Switch both modals to g2 before g1 resolves
    act(() => {
      useUiStore.getState().openCoverPicker("g2");
      useUiStore.getState().openMetadataPicker("g2", false);
    });

    await act(async () => {
      cov2.resolve([{ id: "c2", title: "G2", source: "Steam", path: "D:\\c2.jpg", width: 1200, height: 675, score: 1, reason: "ok" }]);
      meta2.resolve([{ source: "vndb", sourceId: "v2", confidence: 0.95, title: "G2 Meta", originalTitle: "G2", developer: "Dev2", releaseDate: "2025", descriptionPreview: "p2", coverUrl: "" }]);
    });
    expect(await screen.findByText("G2 Meta")).toBeInTheDocument();

    // Now stale g1 resolves -> must NOT overwrite g2!
    await act(async () => {
      cov1.resolve([{ id: "c1", title: "G1 STALE", source: "VNDB封面", path: "D:\\c1.jpg", width: 800, height: 600, score: 0.5, reason: "stale" }]);
      meta1.resolve([{ source: "vndb", sourceId: "v1", confidence: 0.5, title: "G1 STALE META", originalTitle: "G1", developer: "Dev1", releaseDate: "2020", descriptionPreview: "p1", coverUrl: "" }]);
    });

    expect(screen.queryByText("G1 STALE META")).toBeNull();
    expect(screen.queryByText("stale")).toBeNull();
    expect(screen.getByText("G2 Meta")).toBeInTheDocument();
  });

  it("Probe 3 & 4: merges concurrent localeEmulator sub-fields, exposes preferProviderName, and preserves ISO metadata", async () => {
    const api = createPreviewLauncherApi([g1]);
    const patchSpy = vi.spyOn(api.library, "patchGame");
    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);
    useUiStore.getState().openEditor("g1");

    const { unmount } = render(<GameEditorModal />);

    // Toggle only localeEmulator.enabled & preferProviderName
    fireEvent.click(screen.getByLabelText("使用 Locale Emulator 转区启动"));
    fireEvent.click(screen.getByLabelText(/优先显示资料源标题/));

    // Concurrent store update sets localeEmulator.executablePath
    await act(async () => {
      useLibraryStore.getState().applyAuthoritativeGame({
        ...useLibraryStore.getState().gamesById["g1"],
        localeEmulator: { enabled: false, executablePath: "D:\\Tools\\LEProc.exe" }
      });
    });

    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: "保存" }));
    });
    expect(patchSpy).toHaveBeenCalledWith("g1", {
      mode: "manual",
      preferProviderName: true,
      localeEmulator: { enabled: true, executablePath: "D:\\Tools\\LEProc.exe" }
    });
    unmount();

    // Probe 4: ISO commit preserves isoPath, isoInternalPath, isoVolume*, isoPurpose & CANCELLED scan stays clean
    vi.spyOn(api.import, "pickIsoFile").mockResolvedValue("D:\\ISOs\\game.iso");
    vi.spyOn(api.integration, "mountIso").mockResolvedValue({
      leaseId: "lease-1",
      imagePath: "D:\\ISOs\\game.iso",
      mountedByUs: true,
      volumes: [{ index: 0, driveLetter: "G", label: "GAME_DISC", fileSystem: "UDF", rootPath: "G:\\" }],
      entries: [{ volumeIndex: 0, name: "setup.exe", relativePath: "setup.exe", isDirectory: false, extension: ".exe" }],
      listingTruncated: false,
      warnings: [],
      purpose: "installer",
      shouldRecordPlayTime: false
    });
    const importSpy = vi.spyOn(api.import, "importGames").mockResolvedValue([{ id: "g-iso", title: "game" }]);
    vi.spyOn(api.import, "pickFolder").mockResolvedValue("D:\\Games");
    vi.spyOn(api.import, "scanLaunchCandidates").mockRejectedValue(new ApiError("scan cancelled", { code: "CANCELLED" }));

    render(<BulkImportManager />);
    await act(async () => {
      useUiStore.getState().setIsImportMenuOpen(true);
    });
    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: /导入 ISO 镜像/ }));
    });
    await screen.findByText("检查 ISO 镜像");
    fireEvent.change(screen.getByLabelText("镜像内启动文件"), { target: { value: "0:setup.exe" } });
    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: "保存镜像记录" }));
    });
    expect(importSpy).toHaveBeenCalledWith([
      expect.objectContaining({
        isoPath: "D:\\ISOs\\game.iso",
        isoInternalPath: "setup.exe",
        isoVolumeIndex: 0,
        isoVolumeLabel: "GAME_DISC",
        isoVolumeFileSystem: "UDF",
        isoPurpose: "installer"
      })
    ]);

    await act(async () => {
      useUiStore.getState().setIsImportMenuOpen(true);
    });
    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: /批量导入文件夹/ }));
    });
    expect(useTaskStore.getState().bulkScan.error).toBeNull();
  });

  it("Probe 5, 6, 7, 8, 9 & 10: covers suggestedWorkDir fix, bare HTML5 drop guard, provider save race, trash recovery, settings retry, and image drop", async () => {
    const api = createPreviewLauncherApi([g1]);
    const launchSpy = vi
      .spyOn(api.session, "launchGame")
      .mockResolvedValueOnce({
        launched: false,
        reason: "missing-working-directory",
        suggestedWorkingDirectory: "D:\\Games\\g1\\bin"
      })
      .mockResolvedValueOnce({ launched: true, sessionId: "s2", startedAt: "2026-10-01T00:00:00Z", tracked: true });
    const dropSpy = vi.spyOn(api.import, "importDroppedPaths");
    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);

    // Probe 5: one-click suggestedWorkingDirectory patch + relaunch
    await launchGameWithRecovery(g1);
    const notice = useUiStore.getState().errorNotices.find((n) => n.id === "launch-workdir-g1")!;
    expect(notice.actionLabel).toBe("使用建议目录并启动");
    await useUiStore.getState().runRecoveryAction(notice.id, "primary");
    expect(useLibraryStore.getState().gamesById["g1"].workingDirectory).toBe("D:\\Games\\g1\\bin");
    expect(launchSpy).toHaveBeenCalledTimes(2);

    // Probe 6: HTML5 File drop without .path does NOT invoke importDroppedPaths
    const appView = render(<App />);
    await waitFor(() => expect(useLibraryStore.getState().hydrated).toBe(true));
    const bareFile = new File(["x"], "game.exe");
    fireEvent.drop(appView.container.querySelector(".app-shell")!, {
      dataTransfer: { types: ["Files"], files: [bareFile] }
    });
    expect(dropSpy).not.toHaveBeenCalled();
    appView.unmount();

    // Probe 7: ProviderSettingsSection ignores stale save response
    const save1 = deferred<{ ok: boolean; settings: { disabled: string[]; priority: Record<string, number>; capabilityOff: Record<string, never[]> } }>();
    const save2 = deferred<{ ok: boolean; settings: { disabled: string[]; priority: Record<string, number>; capabilityOff: Record<string, never[]> } }>();
    vi.spyOn(api.window, "setProviderSettings")
      .mockImplementationOnce(() => save1.promise)
      .mockImplementationOnce(() => save2.promise);

    const provView = render(<ProviderSettingsSection />);
    const cbs = provView.getAllByRole("checkbox");
    await waitFor(() => expect(cbs[0]).not.toBeDisabled());
    fireEvent.click(cbs[0]); // disables vndb (save1)
    fireEvent.click(cbs[0]); // re-enables vndb (save2)
    await act(async () => {
      save2.resolve({ ok: true, settings: { disabled: [], priority: {}, capabilityOff: {} } });
    });
    await act(async () => {
      save1.resolve({ ok: true, settings: { disabled: ["vndb"], priority: {}, capabilityOff: {} } });
    });
    expect(cbs[0]).toBeChecked();
    provView.unmount();

    // Probe 8: portable import missing assets attaches recovery action opening CoverPicker
    vi.spyOn(api.backup, "importPortableLibrary").mockResolvedValue({
      snapshot: { version: 3, games: [g1], bookshelves: [] },
      restored: 1,
      missing: ["D:\\missing\\cover.jpg"],
      missingGameIds: ["g1"]
    });
    await runPortableImportWithFeedback();
    const missingNotice = useUiStore.getState().errorNotices.find((n) => n.title.includes("部分图片文件缺失"))!;
    expect(missingNotice.actionLabel).toBe("补充缺失封面");
    await useUiStore.getState().runRecoveryAction(missingNotice.id, "primary");
    expect(useUiStore.getState().isCoverPickerOpen).toBe(true);
    expect(useUiStore.getState().coverPickerGameId).toBe("g1");

    // Probe 9: CacheSettingsSection & EnhancementToolsSection surface load errors + retry
    vi.spyOn(api.cover, "getCacheStats").mockRejectedValueOnce(new Error("cache db locked"));
    vi.spyOn(api.integration, "getEnhancementTools").mockRejectedValueOnce(new Error("tools probe failed"));
    const settingsErrView = render(
      <>
        <CacheSettingsSection />
        <EnhancementToolsSection />
      </>
    );
    expect(await settingsErrView.findByText(/cache db locked/)).toBeInTheDocument();
    expect(await settingsErrView.findByText(/tools probe failed/)).toBeInTheDocument();
    settingsErrView.unmount();

    // Probe 10: GameEditorModal .asset-drop-zone accepts dropped image and stops propagation
    useUiStore.getState().openEditor("g1");
    const edView = render(<GameEditorModal />);
    await waitFor(() => expect(edView.getByLabelText("拖入图片替换封面")).toBeInTheDocument());
    const droppedImg = Object.assign(new File(["img"], "new-cover.png", { type: "image/png" }), {
      path: "D:\\Images\\new-cover.png"
    });
    const zone = edView.getByLabelText("拖入图片替换封面");
    await act(async () => {
      fireEvent.drop(zone, {
        dataTransfer: { types: ["Files"], files: [droppedImg], getData: () => "" }
      });
    });
    expect(dropSpy).not.toHaveBeenCalled();
    await act(async () => {
      fireEvent.click(edView.getByRole("button", { name: "保存" }));
    });
    expect(useLibraryStore.getState().gamesById["g1"].coverPath).toBe("D:\\Images\\new-cover.png");
  });
});
