import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import App from "../App";
import { ApiError, createPreviewLauncherApi, resetLauncherApi, setLauncherApi } from "../api/client";
import { createWailsEventBus, resetLauncherEventBus, setLauncherEventBus } from "../api/events";
import type { Game } from "../domain/types";
import { useFilterStore } from "../stores/filterStore";
import { useLibraryStore } from "../stores/libraryStore";
import { useSessionStore } from "../stores/sessionStore";
import { useTaskStore } from "../stores/taskStore";
import { useUiStore } from "../stores/uiStore";
import { MetadataQueueBanner } from "./bulk-import/MetadataQueueBanner";
import { BulkImportManager } from "./bulk-import/BulkImportModal";
import { ArchiveGamePanel } from "./detail-sheet/ArchiveGamePanel";
import { runPortableImportWithFeedback } from "./trash-backup/TrashModal";

describe("P1/P2 fixes and legacy v3 upgrade UI regressions", () => {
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

  it("P1-1: runPortableImportWithFeedback surfaces running-session block and preRestoreBackupPath on success", async () => {
    const api = createPreviewLauncherApi([
      {
        id: "g-live",
        title: "Timing Game",
        status: "进行中",
        tags: [],
        installPath: "D:\\Games\\Timing",
        executablePath: "D:\\Games\\Timing\\game.exe"
      }
    ]);
    const importSpy = vi
      .spyOn(api.backup, "importPortableLibrary")
      .mockRejectedValueOnce(new ApiError("作品「Timing Game」当前正在计时，请先结束游玩", { code: "GAME_RUNNING" }));
    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);

    const blockedRes = await runPortableImportWithFeedback();
    expect(blockedRes).toBeNull();
    expect(importSpy).toHaveBeenCalledTimes(1);
    expect(useUiStore.getState().errorNotices.some((n) => n.title.includes("正在计时"))).toBe(true);

    // Next attempt after stopping game -> restore runs and shows pre-restore snapshot path in toast.
    useUiStore.getState().reset();
    importSpy.mockResolvedValueOnce({
      snapshot: { version: 3, games: [], bookshelves: [] },
      restored: 2,
      missing: [],
      preRestoreBackupPath: "D:\\userdata\\library\\backups\\library-pre-restore.db"
    });
    const okRes = await runPortableImportWithFeedback();
    expect(okRes?.preRestoreBackupPath).toContain("library-pre-restore.db");
    expect(useUiStore.getState().toastNotice).toContain("library-pre-restore.db");
  });

  it("P1-2: ArchiveGamePanel disables recycle-bin option when sibling shares installPath while preserving archive-only flow", async () => {
    const sharedA: Game = {
      id: "g-a",
      title: "同目录作品 A",
      status: "未开始",
      tags: [],
      installPath: "D:\\Games\\SharedDir",
      executablePath: "D:\\Games\\SharedDir\\a.cmd",
      workingDirectory: "D:\\Games\\SharedDir"
    };
    const sharedB: Game = {
      id: "g-b",
      title: "同目录作品 B",
      status: "未开始",
      tags: [],
      installPath: "D:\\Games\\SharedDir",
      executablePath: "D:\\Games\\SharedDir\\b.cmd",
      workingDirectory: "D:\\Games\\SharedDir"
    };
    const api = createPreviewLauncherApi([sharedA, sharedB]);
    const archiveSpy = vi.spyOn(api.backup, "archiveGame").mockResolvedValueOnce({
      game: { ...sharedA, archived: true, executablePath: "", installPath: "" },
      movedToRecycleBin: false
    });
    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);

    render(
      <ArchiveGamePanel
        game={sharedA}
        backups={[]}
        busy={false}
        onBusyChange={() => {}}
        onBackupCreated={() => {}}
      />
    );
    fireEvent.click(screen.getByRole("button", { name: /封存作品/ }));
    expect(screen.getByRole("alert")).toHaveTextContent("同目录作品 B");
    const recycleCheckbox = screen.getByLabelText(/移入 Windows 回收站/) as HTMLInputElement;
    expect(recycleCheckbox).toBeDisabled();
    expect(recycleCheckbox.checked).toBe(false);

    fireEvent.click(screen.getByRole("button", { name: "确认封存" }));
    await waitFor(() =>
      expect(archiveSpy).toHaveBeenCalledWith(
        expect.objectContaining({
          gameId: "g-a",
          moveFilesToRecycleBin: false
        })
      )
    );
  });

  it("P2-4: App updates library title immediately when metadata:progress carries completed game", async () => {
    const initialGame: Game = {
      id: "g-meta",
      title: "folder_raw_name",
      status: "未开始",
      tags: [],
      installPath: "D:\\Games\\folder_raw_name",
      executablePath: "D:\\Games\\folder_raw_name\\game.exe"
    };
    const api = createPreviewLauncherApi([initialGame]);
    setLauncherApi(api);

    const listeners = new Map<string, (payload: unknown) => void>();
    setLauncherEventBus(
      createWailsEventBus({
        EventsOn(eventName, cb) {
          listeners.set(eventName, cb);
          return () => {
            listeners.delete(eventName);
          };
        }
      })
    );

    render(<App />);
    await waitFor(() => expect(useLibraryStore.getState().gamesById["g-meta"]?.title).toBe("folder_raw_name"));

    await act(async () => {
      listeners.get("metadata:progress")?.({
        total: 1,
        processed: 1,
        autoCompleted: 1,
        review: 0,
        unmatched: 0,
        failed: 0,
        remaining: 0,
        pending: 0,
        processing: 0,
        cancelled: false,
        task: { id: "t-1", gameId: "g-meta", status: "auto-completed" },
        game: { ...initialGame, title: "魔法使之夜", developer: "TYPE-MOON" }
      });
    });

    expect(useLibraryStore.getState().gamesById["g-meta"]?.title).toBe("魔法使之夜");
    expect(useLibraryStore.getState().gamesById["g-meta"]?.developer).toBe("TYPE-MOON");
  });

  it("P2-5: cancelled metadata queue stops active indicator, exposes close (x) in both expanded & collapsed views, and stays closed on late completions", async () => {
    const api = createPreviewLauncherApi([]);
    const resumeSpy = vi.spyOn(api.metadata, "resumeMetadataQueue").mockResolvedValue({
      total: 3,
      processed: 1,
      autoCompleted: 1,
      review: 0,
      unmatched: 0,
      failed: 0,
      remaining: 2,
      pending: 2,
      processing: 0,
      cancelled: false
    });
    setLauncherApi(api);

    useTaskStore.getState().updateMetadataProgress({
      total: 3,
      processed: 1,
      autoCompleted: 1,
      review: 0,
      unmatched: 0,
      failed: 0,
      remaining: 2,
      pending: 2,
      processing: 0,
      cancelled: true
    });
    expect(useTaskStore.getState().metadataQueue.active).toBe(false);

    render(<MetadataQueueBanner />);
    expect(screen.queryByText(/正在匹配资料/)).not.toBeInTheDocument();
    expect(screen.getByText(/已取消匹配/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /继续匹配 \(2\)/ })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "关闭资料队列提示" })).toBeInTheDocument();

    // Collapsing still preserves the close (x) button!
    fireEvent.click(screen.getByRole("button", { name: "收起资料队列" }));
    expect(screen.getByRole("button", { name: "关闭资料队列提示" })).toBeInTheDocument();

    // Closing dismisses the banner and a late in-flight completion with cancelled=true does NOT pop it back open.
    fireEvent.click(screen.getByRole("button", { name: "关闭资料队列提示" }));
    expect(screen.queryByRole("status", { name: "后台资料刮削队列" })).not.toBeInTheDocument();

    await act(async () => {
      useTaskStore.getState().updateMetadataProgress({
        total: 3,
        processed: 2,
        autoCompleted: 2,
        review: 0,
        unmatched: 0,
        failed: 0,
        remaining: 1,
        pending: 1,
        processing: 0,
        cancelled: true
      });
    });
    expect(screen.queryByRole("status", { name: "后台资料刮削队列" })).not.toBeInTheDocument();
    expect(resumeSpy).not.toHaveBeenCalled();
  });

  it("Upgrade UI: App offers one-click legacy v3 migration on empty library and Settings exposes migration in data tab", async () => {
    const api = createPreviewLauncherApi([]);
    vi.spyOn(api.backup, "detectLegacyV3Library").mockResolvedValue({
      found: true,
      userDataDir: "C:\\Users\\test\\AppData\\Roaming\\gal-launcher",
      gamesFilePath: "C:\\Users\\test\\AppData\\Roaming\\gal-launcher\\library\\games.json",
      gameCount: 12,
      bookshelfCount: 2,
      sessionCount: 5
    });
    const migratedGame: Game = {
      id: "legacy-g1",
      title: "CLANNAD",
      status: "已通关",
      tags: []
    };
    const importLegacySpy = vi.spyOn(api.backup, "importLegacyV3Library").mockResolvedValue({
      version: 3,
      games: [migratedGame],
      bookshelves: [],
      recoveredSessions: []
    });
    vi.spyOn(api.library, "loadLibraryDocument")
      .mockResolvedValueOnce({
        version: 3,
        games: [],
        bookshelves: [],
        recoveredSessions: []
      })
      .mockResolvedValue({
        version: 3,
        games: [migratedGame],
        bookshelves: [],
        recoveredSessions: []
      });
    setLauncherApi(api);

    render(<App />);
    expect(await screen.findByText(/检测到旧版 Gal Launcher 书库/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "一键迁移旧版书库" }));
    await waitFor(() =>
      expect(importLegacySpy).toHaveBeenCalledWith("C:\\Users\\test\\AppData\\Roaming\\gal-launcher\\library\\games.json")
    );

    // Settings "数据与备份" tab (already rendered inside App) exposes legacy migration actions cleanly.
    await act(async () => {
      useUiStore.getState().setIsThemeOpen(true, "data");
    });
    expect(await screen.findByText("旧版书库迁移 (v0.x)")).toBeInTheDocument();
    expect(await screen.findByRole("button", { name: /一键迁移旧版 \(12\)/ })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "选择旧版 games.json" })).toBeInTheDocument();
  });

  it("Magpie scaling: App displays error banner on post-launch scaling failure (without blocking interactive tool install status)", async () => {
    const api = createPreviewLauncherApi([]);
    setLauncherApi(api);
    const listeners = new Map<string, (payload: unknown) => void>();
    setLauncherEventBus(
      createWailsEventBus({
        EventsOn(eventName, cb) {
          listeners.set(eventName, cb);
          return () => {
            listeners.delete(eventName);
          };
        }
      })
    );

    render(<App />);
    await waitFor(() => expect(useLibraryStore.getState().hydrated).toBe(true));

    // Interactive install error (carries version) must NOT trigger post-launch Magpie scaling banner
    await act(async () => {
      listeners.get("enhancement:progress")?.({
        phase: "failed",
        toolId: "magpie",
        version: "0.12.1",
        percent: null,
        error: "download failed"
      });
    });
    expect(useUiStore.getState().errorNotices.some((n) => n.id.startsWith("magpie-scaling-"))).toBe(false);

    // Scaling failure belongs to the exact session, independently of installation progress.
    await act(async () => {
      listeners.get("session:scalingFailed")?.({
        gameId: "g1",
        sessionId: "session-1",
        code: "scaling_failed",
        message: "Windows 拒绝将游戏窗口切到前台；为避免把 Magpie 热键发给其他窗口，本次没有触发超分"
      });
    });
    expect(
      useUiStore.getState().errorNotices.some(
        (n) => n.id === "magpie-scaling-session-1" && n.actionLabel === "只重试超分"
      )
    ).toBe(true);
  });

  it("BulkImport: BulkImportManager surfaces '提高上限重新扫描' alongside partial candidates when limitReached=true", async () => {
    const api = createPreviewLauncherApi([]);
    vi.spyOn(api.import, "pickFolder").mockResolvedValue("D:\\GalCollection");
    const scanSpy = vi
      .spyOn(api.import, "scanLaunchCandidates")
      .mockResolvedValueOnce({
        rootPath: "D:\\GalCollection",
        gameFolderCount: 2,
        scannedFiles: 120,
        needsReviewCount: 1,
        limitReached: true,
        timeLimitReached: false,
        cancelled: false,
        skippedLinks: 0,
        skippedDirectories: 0,
        candidates: [
          {
            title: "魔女的夜宴",
            executablePath: "D:\\GalCollection\\魔女的夜宴\\StartGame.exe",
            installPath: "D:\\GalCollection\\魔女的夜宴",
            workingDirectory: "D:\\GalCollection\\魔女的夜宴",
            relativePath: "魔女的夜宴\\StartGame.exe",
            recommended: true,
            needsReview: false,
            selectionReason: "文件名符合常见游戏启动项命名"
          }
        ],
        items: [
          {
            path: "D:\\GalCollection\\九层深水区",
            relativePath: "九层深水区",
            scanRootPath: "D:\\GalCollection",
            status: "incomplete",
            candidatePaths: [],
            isoPaths: [],
            scanOptions: { maxDepth: 8, maxFiles: 6000, maxGameFolders: 2000, maxDurationMs: 120000 },
            issues: [{ path: "D:\\GalCollection\\九层深水区\\L8", code: "depth-limit", reason: "已达到目录扫描深度上限 8" }]
          }
        ]
      })
      .mockResolvedValueOnce({
        rootPath: "D:\\GalCollection",
        gameFolderCount: 2,
        scannedFiles: 125,
        needsReviewCount: 0,
        limitReached: false,
        timeLimitReached: false,
        cancelled: false,
        skippedLinks: 0,
        skippedDirectories: 0,
        candidates: [
          {
            title: "DeepGame",
            executablePath: "D:\\GalCollection\\九层深水区\\L1\\L2\\L3\\L4\\L5\\L6\\L7\\L8\\L9\\DeepGame\\deep.exe",
            installPath: "D:\\GalCollection\\九层深水区\\L1\\L2\\L3\\L4\\L5\\L6\\L7\\L8\\L9\\DeepGame",
            workingDirectory: "D:\\GalCollection\\九层深水区\\L1\\L2\\L3\\L4\\L5\\L6\\L7\\L8\\L9\\DeepGame",
            relativePath: "九层深水区\\L1\\L2\\L3\\L4\\L5\\L6\\L7\\L8\\L9\\DeepGame\\deep.exe",
            recommended: true,
            needsReview: false,
            selectionReason: "目录内唯一有效游戏启动程序"
          }
        ],
        items: []
      });
    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);
    useUiStore.getState().setIsImportMenuOpen(true);

    render(<BulkImportManager />);
    fireEvent.click(screen.getByRole("button", { name: /批量导入文件夹/ }));

    expect(await screen.findByText(/部分深层或超限子目录已达默认扫描上限/)).toBeInTheDocument();
    const rescanBtn = screen.getByRole("button", { name: "提高上限重新扫描" });
    fireEvent.click(rescanBtn);

    await waitFor(() => expect(scanSpy).toHaveBeenCalledTimes(2));
    expect(scanSpy.mock.calls[1][0]).toBe("D:\\GalCollection");
    expect(scanSpy.mock.calls[1][1]?.maxDepth).toBeGreaterThanOrEqual(16);
    expect(await screen.findByText("DeepGame")).toBeInTheDocument();
  });

  it("BulkImport retries the exact roots supplied by the picker, including semicolons within paths", async () => {
    const api = createPreviewLauncherApi([]);
    const rootPaths = ["D:\\test; folders", "E:\\library"];
    const result = { rootPaths, rootPath: rootPaths.join("; "), candidates: [], items: [],
      scannedFiles: 0, skippedLinks: 0, skippedDirectories: 0, limitReached: true,
      cancelled: false, timeLimitReached: false, needsReviewCount: 0 };
    const scan = vi.spyOn(api.import, "scanLaunchRoots").mockResolvedValue(result);
    const single = vi.spyOn(api.import, "scanLaunchCandidates");
    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);
    useTaskStore.getState().finishBulkScan(result);
    render(<BulkImportManager />);
    fireEvent.click(await screen.findByRole("button", { name: "放宽深度重新扫描" }));
    await waitFor(() => expect(scan).toHaveBeenCalledWith(rootPaths, expect.objectContaining({ maxDepth: expect.any(Number) })));
    expect(single).not.toHaveBeenCalled();
  });
});
