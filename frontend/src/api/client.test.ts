import { afterEach, describe, expect, it, vi } from "vitest";
import {
  ApiError,
  createWailsLauncherApi,
  getLauncherApi,
  isWailsRuntimeAvailable,
  normalizeApiError,
  resetLauncherApi,
  setLauncherApi
} from "./client";
import { createWailsEventBus } from "./events";

describe("api/client & api/events", () => {
  afterEach(() => {
    resetLauncherApi();
  });

  it("auto-detects Wails window.go bindings and invokes typed service methods", async () => {
    const patchGame = vi.fn().mockResolvedValue({ id: "g1", title: "Patched" });
    const goRoot = {
      app: {
        LibraryService: {
          PatchGame: patchGame
        }
      }
    };
    expect(isWailsRuntimeAvailable({ go: goRoot })).toBe(true);

    const api = createWailsLauncherApi(goRoot);
    const updated = await api.library.patchGame("g1", { title: "Patched" });
    expect(updated.title).toBe("Patched");
    expect(patchGame).toHaveBeenCalledWith("g1", { title: "Patched" });
  });

  it("normalizes errors, parses structured tags, and redacts sensitive tokens without silent swallowing", async () => {
    const err = normalizeApiError(
      new Error("Error: [ERR:RATE_LIMIT:network] request https://user:secret@example.com/a?token=abc123 failed Bearer xyz999 sk-abcdefghijklmnop1234")
    );
    expect(err).toBeInstanceOf(ApiError);
    expect(err.code).toBe("RATE_LIMIT");
    expect(err.kind).toBe("network");
    expect(err.message).not.toContain("secret");
    expect(err.message).not.toContain("abc123");
    expect(err.message).not.toContain("xyz999");
    expect(err.message).not.toContain("sk-abcdefghijklmnop1234");
    expect(err.message).not.toContain("[ERR:");

    const api = createWailsLauncherApi({});
    await expect(api.library.loadLibraryDocument()).rejects.toThrow(/BINDING_MISSING|未绑定/);
  });

  it("supports dependency injection via setLauncherApi", async () => {
    const mockApi = createWailsLauncherApi({
      app: {
        WindowService: {
          IsFullscreen: async () => true
        }
      }
    });
    setLauncherApi(mockApi);
    expect(await getLauncherApi().window.isFullscreen()).toBe(true);
  });

  it("subscribes and unsubscribes Wails runtime events and native file drops", () => {
    const listeners = new Map<string, (...args: unknown[]) => void>();
    const dropHandlers: Array<(x: number, y: number, paths: string[]) => void> = [];
    const onFileDropOff = vi.fn();

    const bus = createWailsEventBus({
      EventsOn(name, cb) {
        listeners.set(name, cb);
        return () => listeners.delete(name);
      },
      OnFileDrop(cb) {
        dropHandlers.push(cb);
      },
      OnFileDropOff: onFileDropOff
    });

    const obs = vi.fn();
    const drop = vi.fn();
    const coverDiag = vi.fn();
    const metaDiag = vi.fn();
    const unsubObs = bus.on("session:observed", obs);
    const unsubCoverDiag = bus.on("cover:searchDiagnostics", coverDiag);
    const unsubMetaDiag = bus.on("metadata:searchDiagnostics", metaDiag);
    const unsubDrop = bus.onNativeFileDrop(drop);

    listeners.get("session:observed")?.({
      gameId: "g1",
      sessionId: "s1",
      seconds: 42,
      observedAt: "2026-10-01T00:00:00Z",
      state: "running"
    });
    expect(obs).toHaveBeenCalledWith(expect.objectContaining({ gameId: "g1", seconds: 42 }));

    listeners.get("cover:searchDiagnostics")?.({
      gameId: "g1",
      scope: "cover",
      totalSources: 3,
      succeededSources: 1,
      failedSources: [{ source: "SteamGridDB", status: "timeout", message: "请求超时" }]
    });
    listeners.get("metadata:searchDiagnostics")?.({
      gameId: "g1",
      scope: "metadata",
      totalSources: 2,
      succeededSources: 0,
      failedSources: [{ source: "VNDB", status: "rate_limited", message: "429" }]
    });
    expect(coverDiag).toHaveBeenCalledWith(expect.objectContaining({ gameId: "g1", scope: "cover" }));
    expect(metaDiag).toHaveBeenCalledWith(expect.objectContaining({ gameId: "g1", scope: "metadata" }));

    dropHandlers[0]?.(10, 20, ["D:\\Games\\game.exe"]);
    expect(drop).toHaveBeenCalledWith({ x: 10, y: 20, paths: ["D:\\Games\\game.exe"] });

    unsubObs();
    unsubCoverDiag();
    unsubMetaDiag();
    unsubDrop();
    expect(listeners.has("session:observed")).toBe(false);
    expect(onFileDropOff).toHaveBeenCalledTimes(1);
  });

  it("maps Wave 2 Wails service methods across backup, import, session, metadata, and integration", async () => {
    const archiveGame = vi.fn().mockResolvedValue({ game: { id: "g1", archived: true }, movedToRecycleBin: false });
    const scanLocalSteamGames = vi.fn().mockResolvedValue({ source: "local", games: [] });
    const getPlayStats = vi.fn().mockResolvedValue({ year: 2026, totalSeconds: 0 });
    const fetchDiscoverFeed = vi.fn().mockResolvedValue({ source: "vndb", items: [] });
    const launchLunaForGame = vi.fn().mockResolvedValue({ launched: true });

    const api = createWailsLauncherApi({
      app: {
        BackupService: { ArchiveGame: archiveGame },
        ImportService: { ScanLocalSteamGames: scanLocalSteamGames },
        SessionService: { GetPlayStats: getPlayStats },
        MetadataService: { FetchDiscoverFeed: fetchDiscoverFeed },
        IntegrationService: { LaunchLunaForGame: launchLunaForGame }
      }
    });

    await api.backup.archiveGame({ gameId: "g1", pinSave: true });
    await api.import.scanLocalSteamGames();
    await api.session.getPlayStats(2026);
    await api.metadata.fetchDiscoverFeed({ source: "vndb", mode: "recent" });
    await api.integration.launchLunaForGame("g1");

    expect(archiveGame).toHaveBeenCalledWith({ gameId: "g1", pinSave: true });
    expect(scanLocalSteamGames).toHaveBeenCalledTimes(1);
    expect(getPlayStats).toHaveBeenCalledWith(2026);
    expect(fetchDiscoverFeed).toHaveBeenCalledWith({ source: "vndb", mode: "recent" });
    expect(launchLunaForGame).toHaveBeenCalledWith("g1");

    // openExternalUrl rejects non-http(s) URLs, uses runtime.BrowserOpenURL when present, and falls back to window.open
    await expect(api.window.openExternalUrl("javascript:alert(1)")).rejects.toThrow(/INVALID_URL|http\/https/);
    const browserOpen = vi.fn();
    const origRuntime = (window as unknown as { runtime?: unknown }).runtime;
    const origOpen = window.open;
    (window as unknown as { runtime?: { BrowserOpenURL?: (u: string) => void } }).runtime = { BrowserOpenURL: browserOpen };
    try {
      await api.window.openExternalUrl("https://vndb.org/v1");
      expect(browserOpen).toHaveBeenCalledWith("https://vndb.org/v1");

      delete (window as unknown as { runtime?: unknown }).runtime;
      const winOpen = vi.fn();
      window.open = winOpen as unknown as typeof window.open;
      await api.window.openExternalUrl("https://bgm.tv/subject/1");
      expect(winOpen).toHaveBeenCalledWith("https://bgm.tv/subject/1", "_blank", "noopener,noreferrer");
    } finally {
      if (origRuntime === undefined) delete (window as unknown as { runtime?: unknown }).runtime;
      else (window as unknown as { runtime?: unknown }).runtime = origRuntime;
      window.open = origOpen;
    }
  });
});
