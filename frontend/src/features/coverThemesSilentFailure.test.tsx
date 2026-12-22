import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { ApiError, resetLauncherApi, setLauncherApi } from "../api/client";
import { setLauncherEventBus } from "../api/events";
import { createPreviewLauncherApi } from "../api/previewClient";
import { isSupportedImagePath, pickSupportedImagePath } from "../domain/imageDrop";
import type { AppReleaseInfo, Game, PlayStatsSummary, ThemeId } from "../domain/types";
import { useFilterStore } from "../stores/filterStore";
import { useLibraryStore } from "../stores/libraryStore";
import { useSessionStore } from "../stores/sessionStore";
import { useTaskStore } from "../stores/taskStore";
import { useUiStore } from "../stores/uiStore";
import { ThemeHost } from "../themes/ThemeHost";
import { CoverPickerModal } from "./cover-picker/CoverPickerModal";
import { HeroFramingPanel } from "./cover-picker/HeroFramingPanel";
import { DiscoverExtensionsPanel } from "./discover/DiscoverExtensionsPanel";
import { DiscoverModal } from "./discover/DiscoverModal";
import { launchGameWithRecovery } from "./launch/launchGameWithRecovery";
import { CacheSettingsSection } from "./settings/CacheSettingsSection";
import { CloudSyncSettingsSection } from "./settings/CloudSyncSettingsSection";
import { PlayStatsModal } from "./stats/PlayStatsModal";
import { UpdateModal } from "./updater/UpdateModal";

function makeTestEventBus() {
  const handlers = new Map<string, Set<(payload: unknown) => void>>();
  return {
    bus: {
      on: (name: string, fn: (payload: unknown) => void) => {
        if (!handlers.has(name)) handlers.set(name, new Set());
        handlers.get(name)!.add(fn);
        return () => handlers.get(name)?.delete(fn);
      },
      off: (name: string, fn: (payload: unknown) => void) => {
        handlers.get(name)?.delete(fn);
      },
      emit: (name: string, payload: unknown) => {
        handlers.get(name)?.forEach((fn) => fn(payload));
      }
    } as never,
    emit: (name: string, payload: unknown) => {
      handlers.get(name)?.forEach((fn) => fn(payload));
    }
  };
}

const baseGame: Game = {
  id: "g1",
  title: "星空列车",
  originalTitle: "Hoshizora",
  developer: "Shiravune",
  executablePath: "D:\\Games\\train\\train.exe",
  coverPath: "D:\\Games\\train\\cover.jpg",
  backgroundPath: "D:\\Games\\train\\hero.jpg",
  status: "进行中",
  totalPlaySeconds: 3600,
  playCount: 2
};

const mockRelease: AppReleaseInfo = {
  currentVersion: "2.0.0",
  latestVersion: "2.0.1",
  tagName: "v2.0.1",
  name: "v2.0.1 - 维护更新",
  releaseUrl: "https://github.com/KamiNeko-pre/gal-launcher/releases/tag/v2.0.1",
  assetName: "Gal-Launcher.zip",
  downloadUrl: "https://example.com/Gal-Launcher.zip",
  updateAvailable: true,
  checkedAt: "2026-12-22T00:00:00Z",
  canAutoReplace: true
};

describe("cover/themes/modals silent-failure fixes (i4)", () => {
  beforeEach(() => {
    useLibraryStore.getState().reset();
    useFilterStore.getState().reset();
    useSessionStore.getState().reset();
    useTaskStore.getState().reset();
    useUiStore.getState().reset();
    setLauncherEventBus(makeTestEventBus().bus);
    resetLauncherApi();
  });

  afterEach(() => {
    vi.restoreAllMocks();
    resetLauncherApi();
  });

  it("validates image drop paths across all supported extensions including avif/ico/gif", () => {
    for (const ext of ["png", "jpg", "jpeg", "webp", "bmp", "gif", "avif", "ico", "AVIF"]) {
      expect(isSupportedImagePath(`D:\\art\\sample.${ext}`)).toBe(true);
    }
    expect(isSupportedImagePath("D:\\art\\readme.txt")).toBe(false);
    expect(isSupportedImagePath("D:\\art\\setup.exe")).toBe(false);
    expect(pickSupportedImagePath(["D:\\a.txt", "D:\\b.avif", "D:\\c.png"])).toBe("D:\\b.avif");
    expect(pickSupportedImagePath(["D:\\a.txt", "D:\\b.pdf"])).toBeNull();
  });

  it("CoverPickerModal opens data settings on total failure and handles Wails native image drop", async () => {
    const api = createPreviewLauncherApi([baseGame]);
    vi.spyOn(api.cover, "findCoverCandidates").mockRejectedValue(
      new ApiError("网络不可用", { code: "NETWORK" })
    );
    const patchSpy = vi.spyOn(api.library, "patchGame").mockResolvedValue({
      ...baseGame,
      backgroundPath: "D:\\drop\\hero.avif"
    });
    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);
    useUiStore.getState().openCoverPicker("g1");

    render(<CoverPickerModal />);

    const settingsBtn = await screen.findByRole("button", { name: "检查图源与代理设置" });

    // Non-image native drop surfaces explicit warning
    act(() => {
      window.dispatchEvent(
        new CustomEvent("gal:native-image-drop", {
          detail: { target: "cover-picker", paths: ["D:\\notes.txt"] }
        })
      );
    });
    expect(await screen.findByText(/未识别到可用图片/)).toBeInTheDocument();

    // Unrelated native drop target is ignored
    act(() => {
      window.dispatchEvent(
        new CustomEvent("gal:native-image-drop", {
          detail: { target: "other-modal", paths: ["D:\\other.png"] }
        })
      );
    });
    expect(patchSpy).not.toHaveBeenCalled();

    // Supported .avif native drop applies image
    act(() => {
      window.dispatchEvent(
        new CustomEvent("gal:native-image-drop", {
          detail: { target: "cover-picker", paths: ["D:\\drop\\hero.avif"] }
        })
      );
    });
    await waitFor(() => {
      expect(patchSpy).toHaveBeenCalledWith(
        "g1",
        expect.objectContaining({ backgroundPath: "D:\\drop\\hero.avif" })
      );
    });

    // Re-open and click settings recovery button
    useUiStore.getState().openCoverPicker("g1");
    const reopenBtn = await screen.findByRole("button", { name: "检查图源与代理设置" });
    expect(reopenBtn).toBeTruthy();
    fireEvent.click(settingsBtn === reopenBtn ? settingsBtn : reopenBtn);
    expect(useUiStore.getState().isCoverPickerOpen).toBe(false);
    expect(useUiStore.getState().isThemeOpen).toBe(true);
    expect(useUiStore.getState().settingsSection).toBe("data");
  });

  it("HeroFramingPanel rolls back fitMode on save failure and shows broken-preview placeholder", async () => {
    const coverModeGame: Game = { ...baseGame, heroFit: "cover", heroFocalX: 30, heroFocalY: 40 };
    const api = createPreviewLauncherApi([coverModeGame]);
    vi.spyOn(api.library, "patchGame").mockRejectedValueOnce(new Error("write denied"));
    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);

    const { rerender } = render(<HeroFramingPanel game={useLibraryStore.getState().gamesById.g1} />);

    // Preview img error displays placeholder
    const img = screen.getByAltText("当前主图构图预览");
    fireEvent.error(img);
    expect(await screen.findByText("预览图加载失败")).toBeInTheDocument();

    // Switching to contain fails -> fitMode rolls back to cover (aria-pressed="true")
    fireEvent.click(screen.getByRole("button", { name: "完整展示" }));
    await waitFor(() => {
      expect(useUiStore.getState().errorNotices.some((n) => n.title === "保存主图构图失败")).toBe(true);
    });
    expect(screen.getByRole("button", { name: "铺满画框" })).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByRole("button", { name: "完整展示" })).toHaveAttribute("aria-pressed", "false");

    // Changing backgroundPath resets preview failure state
    rerender(<HeroFramingPanel game={{ ...coverModeGame, backgroundPath: "D:\\Games\\train\\hero-v2.jpg" }} />);
    expect(screen.getByAltText("当前主图构图预览")).toBeInTheDocument();
  });

  it.each<ThemeId>(["cinema", "editorial", "arcade", "atelier", "monolux", "aurora"])(
    "Theme %s falls back from broken backgroundPath to coverPath, shows recovery when both fail, and resets on path change",
    async (themeId) => {
      const api = createPreviewLauncherApi([baseGame]);
      setLauncherApi(api);
      await useLibraryStore.getState().hydrate(api);
      useUiStore.getState().setActiveTheme(themeId);
      useFilterStore.getState().setSelectedId("g1");

      const { container } = render(<ThemeHost />);

      const getHeroImg = () => {
        if (themeId === "cinema") return container.querySelector<HTMLImageElement>('img[data-hero-probe="true"]');
        if (themeId === "editorial") return container.querySelector<HTMLImageElement>(".plate-img");
        if (themeId === "arcade") return container.querySelector<HTMLImageElement>(".poster img");
        if (themeId === "atelier") return container.querySelector<HTMLImageElement>(".hero-polaroid .ph-img");
        if (themeId === "monolux") return container.querySelector<HTMLImageElement>(".frame.focus .art-img");
        return container.querySelector<HTMLImageElement>(".cover-art-img");
      };

      const firstImg = await waitFor(
        () => {
          const el = getHeroImg();
          expect(el).toBeTruthy();
          return el!;
        },
        { timeout: 4000 }
      );
      expect(firstImg.getAttribute("src")).toContain("hero.jpg");

      // Step 1: backgroundPath fails -> automatically falls back to coverPath
      fireEvent.error(firstImg);
      await waitFor(() => {
        const fallbackImg = getHeroImg();
        expect(fallbackImg?.getAttribute("src")).toContain("cover.jpg");
      });

      // Step 2: coverPath also fails -> shows clean fallback + "换图" recovery button
      fireEvent.error(getHeroImg()!);
      expect(await screen.findByText("图片加载失败")).toBeInTheDocument();
      const recoverBtn = screen.getByRole("button", { name: "换图" });
      fireEvent.click(recoverBtn);
      expect(useUiStore.getState().isCoverPickerOpen).toBe(true);
      expect(useUiStore.getState().coverPickerGameId).toBe("g1");

      // Step 3: updating backgroundPath resets failure state synchronously
      act(() => {
        useLibraryStore.getState().applyAuthoritativeGame({
          ...baseGame,
          backgroundPath: "D:\\Games\\train\\hero-fixed.jpg"
        });
      });
      await waitFor(() => {
        expect(getHeroImg()?.getAttribute("src")).toContain("hero-fixed.jpg");
      });
      expect(screen.queryByText("图片加载失败")).toBeNull();
    }
  );

  it("Cinema shelf thumbnail falls back from coverPath to backgroundPath and renders non-button failure placeholder", async () => {
    const api = createPreviewLauncherApi([baseGame]);
    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);
    useUiStore.getState().setActiveTheme("cinema");
    useFilterStore.getState().setSelectedId("g1");

    const { container } = render(<ThemeHost />);
    const thumb = await waitFor(() => {
      const el = container.querySelector<HTMLImageElement>(".shelf-cover img");
      expect(el).toBeTruthy();
      return el!;
    });
    expect(thumb.getAttribute("src")).toContain("cover.jpg");

    fireEvent.error(thumb);
    await waitFor(() => {
      expect(container.querySelector(".shelf-cover img")?.getAttribute("src")).toContain("hero.jpg");
    });

    fireEvent.error(container.querySelector(".shelf-cover img")!);
    expect(await screen.findByText("加载失败")).toBeInTheDocument();
    expect(container.querySelector(".shelf-card button")).toBeNull();
  });

  it("CacheSettingsSection surfaces skipped clean reasons, over-target limits, and failed remote archives as modals", async () => {
    const api = createPreviewLauncherApi([
      { ...baseGame, coverPath: "https://example.com/c.jpg" }
    ]);
    const cleanSpy = vi.spyOn(api.cover, "cleanCache").mockResolvedValueOnce({
      limitBytes: 256 * 1024 * 1024,
      beforeBytes: 400 * 1024 * 1024,
      afterBytes: 300 * 1024 * 1024,
      deleted: ["a.tmp"],
      skipped: ["locked.tmp"],
      skipReasons: [{ path: "locked.tmp", reason: "文件被占用" }]
    });
    vi.spyOn(api.cover, "setCacheLimit").mockResolvedValueOnce({
      root: "D:\\cache",
      directories: [],
      totalFiles: 3,
      totalBytes: 512 * 1024 * 1024,
      limitBytes: 256 * 1024 * 1024
    });
    vi.spyOn(api.cover, "archiveRemoteCovers").mockResolvedValueOnce({
      archived: 1,
      failed: 1,
      updatedGames: 1,
      failures: [
        {
          gameId: "g1",
          gameTitle: "星空列车",
          field: "cover",
          url: "https://example.com/c.jpg",
          reason: "HTTP 403"
        }
      ]
    });
    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);

    render(<CacheSettingsSection />);
    await screen.findByText("存储与缓存");

    // CleanCache with skipReasons pushes modal notice
    fireEvent.click(screen.getByRole("button", { name: "清理到上限" }));
    await waitFor(() => {
      const notice = useUiStore.getState().errorNotices.find((n) => n.title.includes("缓存清理部分跳过"));
      expect(notice?.severity).toBe("modal");
      expect(notice?.details).toContain("locked.tmp：文件被占用");
    });
    useUiStore.getState().dismissAllErrorNotices();

    // SetCacheLimit leaving cache above target pushes modal notice
    fireEvent.change(screen.getByLabelText("缓存容量上限"), {
      target: { value: String(256 * 1024 * 1024) }
    });
    await waitFor(() => {
      const notice = useUiStore.getState().errorNotices.find((n) => n.title.includes("清理未完全达标"));
      expect(notice?.severity).toBe("modal");
    });
    useUiStore.getState().dismissAllErrorNotices();

    // ArchiveRemoteCovers with failures pushes modal notice listing game/reason
    fireEvent.click(screen.getByRole("button", { name: "归档外链封面到本地" }));
    await waitFor(() => {
      const notice = useUiStore.getState().errorNotices.find((n) => n.id === "archive-remote-partial");
      expect(notice?.severity).toBe("modal");
      expect(notice?.details).toContain("星空列车");
      expect(notice?.details).toContain("HTTP 403");
    });
    useUiStore.getState().dismissAllErrorNotices();

    // Counterexample: clean success shows toast only, no modal
    cleanSpy.mockResolvedValueOnce({
      limitBytes: 256 * 1024 * 1024,
      beforeBytes: 200 * 1024 * 1024,
      afterBytes: 100 * 1024 * 1024,
      deleted: ["old.tmp"],
      skipped: []
    });
    fireEvent.click(screen.getByRole("button", { name: "清理到上限" }));
    await waitFor(() => {
      expect(useUiStore.getState().toastNotice).toBe("已清理 1 个缓存文件");
    });
    expect(useUiStore.getState().errorNotices).toHaveLength(0);
  });

  it("DiscoverModal clears stale items on tab failure and DiscoverExtensionsPanel surfaces loadError with retry", async () => {
    const api = createPreviewLauncherApi([baseGame]);
    const feedSpy = vi.spyOn(api.metadata, "fetchDiscoverFeed").mockResolvedValueOnce({
      source: "ymgal",
      mode: "recent",
      page: 1,
      hasMore: false,
      cached: false,
      fetchedAt: "2026-12-22T00:00:00Z",
      items: [
        {
          source: "ymgal",
          sourceId: "y1",
          title: "旧来源作品A",
          officialUrl: "https://ymgal.games/ga1"
        }
      ]
    });

    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);
    useUiStore.getState().setIsDiscoverOpen(true);

    const modalView = render(<DiscoverModal />);
    expect(await screen.findByText("旧来源作品A")).toBeInTheDocument();
    expect(screen.queryByText("站外快捷跳转书签")).toBeNull();
    expect(screen.queryByText("扩展搜索源（JSON）")).toBeNull();

    // Switch tab to VNDB and fail -> old ymgal items MUST be cleared immediately
    feedSpy.mockRejectedValueOnce(new Error("VNDB timeout"));
    fireEvent.click(screen.getByRole("tab", { name: "VNDB" }));
    expect(await screen.findByText(/VNDB timeout/)).toBeInTheDocument();
    expect(screen.queryByText("旧来源作品A")).toBeNull();
    expect(screen.queryByText("暂无匹配的官方条目")).toBeNull();
    expect(screen.getByRole("button", { name: "重试" })).toBeInTheDocument();
    modalView.unmount();

    // Standalone DiscoverExtensionsPanel still surfaces loadError with retry button
    const onRetryLoad = vi.fn();
    render(
      <DiscoverExtensionsPanel
        selectedGame={baseGame}
        bookmarks={[]}
        extensions={[]}
        loadError="ext store unreadable"
        onRetryLoad={onRetryLoad}
        onBookmarksChange={() => {}}
        onExtensionsChange={() => {}}
      />
    );
    expect(screen.getByText(/加载书签与扩展列表失败：ext store unreadable/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "重新加载" }));
    expect(onRetryLoad).toHaveBeenCalledTimes(1);
  });

  it("PlayStatsModal clears stale year stats on switch failure while keeping year options selectable", async () => {
    const api = createPreviewLauncherApi([baseGame]);
    const stats2026: PlayStatsSummary = {
      year: 2026,
      availableYears: [2026, 2025],
      totalSeconds: 18000,
      totalSessions: 5,
      activeDays: 3,
      longestStreakDays: 2,
      heatmap: [],
      monthlySeconds: Array(12).fill(0),
      hourlySeconds: Array(24).fill(0),
      statusCounts: { 进行中: 1 },
      topGames: [],
      topDevelopers: [],
      topTags: []
    };
    const statsSpy = vi.spyOn(api.session, "getPlayStats")
      .mockResolvedValueOnce(stats2026)
      .mockRejectedValueOnce(new Error("2025 db error"));

    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);
    useUiStore.getState().setIsStatsOpen(true);

    render(<PlayStatsModal />);
    expect(await screen.findByText(/2026 年共 5 小时/)).toBeInTheDocument();

    fireEvent.change(screen.getByLabelText("统计年份"), { target: { value: "2025" } });
    expect(await screen.findByText(/2025 db error/)).toBeInTheDocument();
    expect(screen.queryByText(/5 小时/)).toBeNull();
    expect(screen.queryByText(/5 次游玩/)).toBeNull();
    expect(screen.getByRole("option", { name: "2026 年" })).toBeInTheDocument();
    expect(statsSpy).toHaveBeenCalledWith(2025);
  });

  it("CloudSyncSettingsSection locks form on initial load failure and unlocks after retry succeeds", async () => {
    const api = createPreviewLauncherApi([]);
    const getSpy = vi.spyOn(api.backup, "getCloudSyncSettings")
      .mockRejectedValueOnce(new Error("keychain locked"))
      .mockResolvedValueOnce({
        enabled: true,
        provider: "webdav",
        webdavUrl: "https://dav.example.com/gal/",
        webdavUsername: "alice",
        hasPassword: true,
        autoBackupOnExit: true,
        maxBackupsPerGame: 8
      });
    setLauncherApi(api);

    render(<CloudSyncSettingsSection />);
    expect(await screen.findByText(/keychain locked/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "保存云同步设置" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "测试连接" })).toBeDisabled();
    expect(screen.getByLabelText("本地同步目录")).toBeDisabled();

    fireEvent.click(screen.getByRole("button", { name: "重试加载" }));
    await waitFor(() => {
      expect(getSpy).toHaveBeenCalledTimes(2);
      expect(screen.getByRole("button", { name: "保存云同步设置" })).not.toBeDisabled();
      expect(screen.getByLabelText("WebDAV 网址")).toHaveValue("https://dav.example.com/gal/");
    });
  });

  it("UpdateModal notifies on background download failure and rolls back ignore/cancel failures", async () => {
    const baseApi = createPreviewLauncherApi([]);
    let rejectDownload!: (err: Error) => void;
    const downloadUpdate = vi.fn().mockImplementation(
      () =>
        new Promise((_resolve, reject) => {
          rejectDownload = reject;
        })
    );
    const cancelUpdateDownload = vi.fn().mockRejectedValueOnce(new Error("cancel ipc failed"));
    const setMachinePreferences = vi.fn().mockRejectedValueOnce(new Error("prefs readonly"));

    setLauncherApi({
      ...baseApi,
      window: {
        ...baseApi.window,
        downloadUpdate,
        cancelUpdateDownload,
        setMachinePreferences
      }
    });

    useUiStore.getState().setLatestRelease(mockRelease);
    useUiStore.getState().setIsUpdateModalOpen(true);

    render(<UpdateModal />);

    // 1. ignoreVersion failure rolls back state and pushes modal error notice
    fireEvent.click(screen.getByRole("button", { name: "忽略此版本" }));
    await waitFor(() => {
      expect(useUiStore.getState().errorNotices.some((n) => n.id === "update-ignore-failed")).toBe(true);
    });
    expect(useUiStore.getState().updateSettings.ignoredVersion).toBeUndefined();
    expect(useUiStore.getState().updatePillDismissed).toBe(false);
    expect(useUiStore.getState().isUpdateModalOpen).toBe(true);
    useUiStore.getState().dismissAllErrorNotices();

    // 2. Start download, cancel fails -> error notice pushed; then close modal and fail download -> error notice with actions pushed
    fireEvent.click(screen.getByRole("button", { name: /立即下载并更新/ }));
    await waitFor(() => {
      expect(screen.getByRole("button", { name: "取消下载" })).toBeInTheDocument();
    });
    fireEvent.click(screen.getByRole("button", { name: "取消下载" }));
    await waitFor(() => {
      expect(useUiStore.getState().errorNotices.some((n) => n.id === "update-cancel-failed")).toBe(true);
    });
    useUiStore.getState().dismissAllErrorNotices();

    act(() => {
      useUiStore.getState().setIsUpdateModalOpen(false);
      rejectDownload(new Error("mirror timeout"));
    });
    await waitFor(() => {
      const notice = useUiStore.getState().errorNotices.find((n) => n.id === "update-download-failed");
      expect(notice?.severity).toBe("modal");
      expect(notice?.actions?.map((a) => a.label)).toEqual(["重试下载", "打开更新弹窗"]);
    });
  });

  it("launchGameWithRecovery pushes persistent banner notice with tool-settings action on integrationWarning", async () => {
    const api = createPreviewLauncherApi([baseGame]);
    const launchSpy = vi.spyOn(api.session, "launchGame")
      .mockResolvedValueOnce({
        launched: true,
        sessionId: "sess-1",
        startedAt: "2026-12-22T00:00:00Z",
        tracked: true,
        integrationWarning: "Magpie 自动启动失败：未找到可执行文件"
      })
      .mockResolvedValueOnce({
        launched: true,
        sessionId: "sess-2",
        startedAt: "2026-12-22T00:01:00Z",
        tracked: true
      });

    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);

    await launchGameWithRecovery(baseGame);
    const notice = useUiStore.getState().errorNotices.find(
      (n) => n.id === "launch-integration-warning-g1"
    );
    expect(notice?.severity).toBe("banner");
    expect(notice?.guidance).toContain("Magpie 自动启动失败");
    expect(notice?.actions?.[0]?.label).toBe("前往工具设置");

    await useUiStore.getState().runRecoveryAction(notice!.id, 0);
    expect(useUiStore.getState().isThemeOpen).toBe(true);
    expect(useUiStore.getState().settingsSection).toBe("tools");

    // Counterexample: clean launch without integrationWarning produces no error notice
    useUiStore.getState().dismissAllErrorNotices();
    await launchGameWithRecovery(baseGame);
    expect(launchSpy).toHaveBeenCalledTimes(2);
    expect(useUiStore.getState().errorNotices).toHaveLength(0);
  });
});
