import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { resetLauncherApi, setLauncherApi } from "../../api/client";
import { createPreviewLauncherApi } from "../../api/previewClient";
import type { AppReleaseInfo } from "../../domain/types";
import { useSessionStore } from "../../stores/sessionStore";
import { useUiStore } from "../../stores/uiStore";
import { UpdateSettingsSection } from "../settings/UpdateSettingsSection";
import { UpdateModal } from "./UpdateModal";

const mockRelease: AppReleaseInfo = {
  currentVersion: "2.0.0",
  latestVersion: "2.0.1",
  tagName: "v2.0.1",
  name: "v2.0.1 - 体验优化",
  publishedAt: "2026-12-22T00:00:00Z",
  notes: "- 修复若干显示问题\n- 增强国内镜像速度",
  releaseUrl: "https://github.com/KamiNeko-pre/gal-launcher/releases/tag/v2.0.1",
  assetName: "Gal-Launcher-2.0.1-win-x64.zip",
  downloadUrl: "https://github.com/KamiNeko-pre/gal-launcher/releases/download/v2.0.1/Gal-Launcher-2.0.1-win-x64.zip",
  sha256: "abcdef",
  size: 10 * 1024 * 1024,
  updateAvailable: true,
  checkedSource: "国内镜像 ghfast.top",
  checkedAt: "2026-12-22T00:00:00Z",
  canAutoReplace: true
};

describe("in-app updater UI", () => {
  beforeEach(() => {
    useUiStore.getState().reset();
    useSessionStore.getState().reset();
  });

  afterEach(() => {
    resetLauncherApi();
  });

  it("shows floating update pill, opens modal, downloads, and restarts to apply", async () => {
    const baseApi = createPreviewLauncherApi([]);
    const downloadUpdate = vi.fn().mockResolvedValue({
      version: "2.0.1",
      tagName: "v2.0.1",
      archivePath: "C:\\updates\\Gal-Launcher-2.0.1-win-x64.zip",
      stagedExePath: "C:\\updates\\Gal-Launcher.exe",
      downloadDir: "C:\\updates",
      sha256: "abcdef",
      sourceLabel: "国内镜像 ghfast.top",
      canAutoReplace: true
    });
    const applyUpdateAndRestart = vi.fn().mockResolvedValue({
      applied: true,
      restarting: true,
      message: "更新已完成，正在重新启动…"
    });
    setLauncherApi({
      ...baseApi,
      window: {
        ...baseApi.window,
        downloadUpdate,
        applyUpdateAndRestart
      }
    });

    useUiStore.getState().setLatestRelease(mockRelease);
    render(<UpdateModal />);

    fireEvent.click(screen.getByText(/发现新版本 v2\.0\.1/));
    expect(screen.getByText("v2.0.1 - 体验优化")).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: /立即下载并更新/ }));
    await waitFor(() => {
      expect(downloadUpdate).toHaveBeenCalledWith(mockRelease);
      expect(screen.getByRole("button", { name: /立即重启并更新/ })).toBeTruthy();
    });

    fireEvent.click(screen.getByRole("button", { name: /立即重启并更新/ }));
    await waitFor(() => {
      expect(applyUpdateAndRestart).toHaveBeenCalledWith("C:\\updates\\Gal-Launcher.exe");
    });
  });

  it("triggers manual update check from settings and opens update modal when newer version exists", async () => {
    const baseApi = createPreviewLauncherApi([]);
    const checkForUpdates = vi.fn().mockResolvedValue(mockRelease);
    setLauncherApi({
      ...baseApi,
      window: {
        ...baseApi.window,
        checkForUpdates
      }
    });

    render(
      <>
        <UpdateSettingsSection />
        <UpdateModal />
      </>
    );

    fireEvent.click(screen.getByRole("button", { name: /检查更新/ }));
    await waitFor(() => {
      expect(checkForUpdates).toHaveBeenCalledWith(true);
      expect(screen.getByText("v2.0.1 - 体验优化")).toBeTruthy();
    });
  });
});
