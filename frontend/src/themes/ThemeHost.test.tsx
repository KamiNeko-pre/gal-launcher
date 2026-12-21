import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import App from "../App";
import { createPreviewLauncherApi, resetLauncherApi, setLauncherApi } from "../api/client";
import { COLLECTION_REORDER_TYPE } from "../domain/dragProtocol";
import type { Game, ThemeId } from "../domain/types";
import { useFilterStore } from "../stores/filterStore";
import { useLibraryStore } from "../stores/libraryStore";
import { useSessionStore } from "../stores/sessionStore";
import { useTaskStore } from "../stores/taskStore";
import { useUiStore } from "../stores/uiStore";
import { ThemeHost } from "./ThemeHost";
import { themePresets } from "./themeRegistry";

const sampleGames: Game[] = [
  {
    id: "g1",
    title: "命运石之门",
    originalTitle: "STEINS;GATE",
    localizedTitles: { zh: "命运石之门", ja: "STEINS;GATE", en: "Steins;Gate" },
    developer: "5pb.",
    status: "进行中",
    tags: ["科幻", "悬疑"],
    bookshelfIds: ["s1"],
    coverPath: "D:\\Games\\sg\\cover.jpg",
    backgroundPath: "D:\\Games\\sg\\hero.jpg",
    playCount: 4,
    totalPlaySeconds: 7200,
    lastPlayedAt: "2026-10-05T10:00:00Z"
  },
  {
    // Intentionally omit optional fields: tags, bookshelfIds, status, description, playCount
    id: "g2",
    title: "缺失字段测试作品"
  }
];

describe("ThemeHost & 6-theme frozen skin layer", () => {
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

  it("bundles local theme webfonts without external Google Fonts requests or broken CJK overrides", () => {
    const registrySource = readFileSync(resolve(__dirname, "themeRegistry.ts"), "utf8");
    expect(registrySource).not.toContain("fonts.googleapis.com");
    expect(registrySource).not.toContain("fontHref");
    expect(themePresets).toHaveLength(6);
    expect(new Set(themePresets.map((t) => t.fontStack)).size).toBe(6);

    const stylesCss = readFileSync(resolve(__dirname, "styles", "styles.css"), "utf8");
    const atelierCss = readFileSync(resolve(__dirname, "styles", "atelier.css"), "utf8");
    const editorialCss = readFileSync(resolve(__dirname, "styles", "editorial.css"), "utf8");
    const auroraCss = readFileSync(resolve(__dirname, "styles", "aurora.css"), "utf8");
    const monoluxCss = readFileSync(resolve(__dirname, "styles", "monolux.css"), "utf8");
    const arcadeCss = readFileSync(resolve(__dirname, "styles", "arcade.css"), "utf8");

    for (const css of [stylesCss, atelierCss, editorialCss, auroraCss, monoluxCss, arcadeCss]) {
      expect(css).not.toContain("Noto Serif SC");
      expect(css).not.toContain("Source Han Serif SC");
    }

    expect(stylesCss).toContain('@import "@fontsource/inter/');
    expect(stylesCss).toContain('@import "@fontsource/cinzel/');
    expect(atelierCss).toContain('@import "@fontsource/caveat/');
    expect(atelierCss).toContain('@import "@fontsource/dm-mono/');
    expect(atelierCss).toContain('@import "@fontsource/shippori-mincho/');
    expect(atelierCss).toContain("font-synthesis:style");
    expect(atelierCss).not.toContain("Georgia,");
    expect(atelierCss).toContain('"STKaiti","KaiTi","Shippori Mincho","STSong",serif');
    expect(atelierCss).toContain('"STSong","SimSun","Shippori Mincho",serif');
    expect(atelierCss).toContain("line-height: 1.24;");
    expect(atelierCss).toContain("padding-bottom: 0.08em;");
    expect(editorialCss).toContain('font-family:"STZhongsong","STSong","SimSun","Fraunces",serif;font-weight:400');
    expect(auroraCss).toContain('font-family:"STSong","SimSun","Instrument Serif",serif;font-weight:400');
    expect(monoluxCss).toContain('font-family:"STZhongsong","STSong","SimSun","Cormorant Garamond",serif');
    expect(arcadeCss).toContain('[data-theme="arcade"] .game-info h1{font-family:"Microsoft YaHei UI","Microsoft YaHei","Space Grotesk",sans-serif');
    expect(editorialCss).toContain('@import "@fontsource/fraunces/');
    expect(editorialCss).toContain('@import "@fontsource/inter-tight/');
    expect(editorialCss).toContain('@import "@fontsource/jetbrains-mono/');
    expect(auroraCss).toContain('@import "@fontsource/instrument-serif/');
    expect(auroraCss).toContain('@import "@fontsource/manrope/');
    expect(monoluxCss).toContain('@import "@fontsource/cormorant-garamond/');
    expect(monoluxCss).toContain('@import "@fontsource/manrope/');
    expect(arcadeCss).toContain('@import "@fontsource/press-start-2p/');
    expect(arcadeCss).toContain('@import "@fontsource/vt323/');
    expect(arcadeCss).toContain('@import "@fontsource/space-grotesk/');
  });

  it.each<ThemeId>(["cinema", "editorial", "arcade", "atelier", "monolux", "aurora"])(
    "renders theme %s cleanly even when optional game fields are missing",
    async (themeId) => {
      const api = createPreviewLauncherApi(sampleGames);
      setLauncherApi(api);
      await useLibraryStore.getState().hydrate(api);
      useUiStore.getState().setActiveTheme(themeId);
      useFilterStore.getState().setSelectedId("g2");

      render(<ThemeHost />);

      await waitFor(() => {
        expect(screen.getAllByText("缺失字段测试作品").length).toBeGreaterThan(0);
      });
      expect(document.documentElement.dataset.theme).toBe(themeId);
    }
  );

  it("uses /media/thumb for cards, /media/hero for selected artwork, and disables native img drag", async () => {
    const api = createPreviewLauncherApi(sampleGames);
    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);
    useUiStore.getState().setActiveTheme("cinema");
    useFilterStore.getState().setSelectedId("g1");

    const { container } = render(<ThemeHost />);

    await waitFor(() => {
      expect(container.querySelector(".shelf-cover img")).toBeTruthy();
    });

    const shelfImg = container.querySelector<HTMLImageElement>(".shelf-cover img");
    expect(shelfImg?.getAttribute("src")).toContain("/media/thumb");
    expect(shelfImg?.getAttribute("src")).toContain("w=480");
    expect(shelfImg?.getAttribute("draggable")).toBe("false");

    const backdrop = container.querySelector<HTMLElement>(".backdrop");
    expect(backdrop?.style.backgroundImage).toContain("/media/hero");
    expect(backdrop?.style.backgroundImage).toContain("w=1600");
  });

  it("isolates internal reorder drag from external OS file drops and shares sort order between collection & home", async () => {
    const api = createPreviewLauncherApi(sampleGames);
    const setPrefSpy = vi.spyOn(api.library, "setCollectionPreference");
    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);
    useUiStore.getState().setActiveTheme("cinema");
    useFilterStore.getState().setViewMode("collection");

    const { container } = render(<ThemeHost />);

    await waitFor(() => {
      expect(container.querySelectorAll(".collection-poster-card")).toHaveLength(2);
    });

    const cardsBefore = Array.from(container.querySelectorAll<HTMLElement>(".collection-poster-card")).map(
      (el) => el.dataset.gameId
    );
    expect(cardsBefore).toEqual(["g1", "g2"]);

    // Internal reorder drag carrying both Files and COLLECTION_REORDER_TYPE must NOT show global-drop-hint
    const appShell = container.querySelector<HTMLElement>(".app-shell")!;
    fireEvent.dragEnter(appShell, {
      dataTransfer: { types: ["Files", COLLECTION_REORDER_TYPE] }
    });
    expect(container.querySelector(".global-drop-hint")).toBeNull();

    // External OS file drop carrying only Files MUST show global-drop-hint
    fireEvent.dragEnter(appShell, {
      dataTransfer: { types: ["Files"] }
    });
    expect(container.querySelector(".global-drop-hint")).toBeInTheDocument();

    // Drag g1 onto g2 to reorder
    const g1Card = container.querySelector<HTMLElement>('[data-game-id="g1"]')!;
    const g2Card = container.querySelector<HTMLElement>('[data-game-id="g2"]')!;
    const payload = new Map<string, string>();
    const dt = {
      effectAllowed: "move",
      dropEffect: "move",
      types: [COLLECTION_REORDER_TYPE, "text/plain"],
      setData: (k: string, v: string) => payload.set(k, v),
      getData: (k: string) => payload.get(k) || ""
    };

    fireEvent.dragStart(g1Card, { dataTransfer: dt });
    fireEvent.dragOver(g2Card, { dataTransfer: dt });
    fireEvent.drop(g2Card, { dataTransfer: dt });

    await waitFor(() => {
      expect(setPrefSpy).toHaveBeenCalledWith("all", {
        sort: "manual",
        direction: "desc",
        gameOrderIds: ["g2", "g1"]
      });
    });

    // Switch back to home view: home shelf inherits the exact same manual order!
    act(() => {
      useFilterStore.getState().setViewMode("library");
    });
    await waitFor(() => {
      const homeCards = Array.from(container.querySelectorAll<HTMLElement>(".shelf-card")).map(
        (el) => el.dataset.gameId
      );
      expect(homeCards).toEqual(["g2", "g1"]);
    });
  });

  it("preserves hidden games when switching to manual sort while a search filter is active", async () => {
    const threeGames: Game[] = [
      { id: "g1", title: "Alpha", lastPlayedAt: "2026-10-03T00:00:00Z" },
      { id: "g2", title: "Beta", lastPlayedAt: "2026-10-02T00:00:00Z" },
      { id: "g3", title: "Gamma", lastPlayedAt: "2026-10-01T00:00:00Z" }
    ];
    const api = createPreviewLauncherApi(threeGames);
    const setPrefSpy = vi.spyOn(api.library, "setCollectionPreference");
    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);
    useUiStore.getState().setActiveTheme("cinema");
    useFilterStore.getState().setViewMode("collection");
    useFilterStore.getState().setQuery("Beta");

    render(<ThemeHost />);

    const sortSelect = await screen.findByLabelText("书架排序");
    fireEvent.change(sortSelect, { target: { value: "manual" } });

    await waitFor(() => {
      expect(setPrefSpy).toHaveBeenCalledWith("all", {
        sort: "manual",
        direction: "desc",
        gameOrderIds: ["g1", "g2", "g3"]
      });
    });
  });

  it("renders App end-to-end and surfaces blocked library error and recovery failures without unhandled rejections", async () => {
    const api = createPreviewLauncherApi([]);
    vi.spyOn(api.library, "loadLibraryDocument").mockResolvedValue({
      version: 3,
      state: "blocked",
      kind: "corrupt",
      message: "invalid sqlite header",
      path: "D:\\library.db",
      games: [],
      bookshelves: []
    });
    vi.spyOn(api.backup, "importPortableLibrary").mockRejectedValue(new Error("corrupt backup zip"));
    setLauncherApi(api);

    const unhandled: unknown[] = [];
    const onUnhandled = (event: PromiseRejectionEvent) => {
      unhandled.push(event.reason);
    };
    window.addEventListener("unhandledrejection", onUnhandled);

    try {
      render(<App />);

      await waitFor(() => {
        expect(screen.getByRole("alertdialog")).toBeInTheDocument();
      });
      expect(screen.getByText("游戏库无法读取")).toBeInTheDocument();
      expect(screen.getByText(/D:\\library\.db/)).toBeInTheDocument();

      fireEvent.click(screen.getByRole("button", { name: "从备份恢复" }));
      await waitFor(() => {
        expect(screen.getByText("从备份恢复失败")).toBeInTheDocument();
      });

      vi.spyOn(api.library, "loadLibraryDocument").mockRejectedValueOnce(new Error("still unreadable"));
      fireEvent.click(screen.getByRole("button", { name: "重新读取游戏库" }));
      await waitFor(() => {
        expect(screen.getByText("重新读取游戏库失败")).toBeInTheDocument();
      });

      expect(unhandled).toHaveLength(0);
    } finally {
      window.removeEventListener("unhandledrejection", onUnhandled);
    }
  });

  it.each<ThemeId>(["cinema", "editorial", "arcade", "atelier", "monolux", "aurora"])(
    "renders shared ThemeFilterControls in collection mode and omits primary backup buttons for %s",
    async (themeId) => {
      const twoGames: Game[] = [
        { id: "g1", title: "進行中作品", status: "进行中", lastPlayedAt: "2026-10-05T10:00:00Z" },
        { id: "g2", title: "已通關作品", status: "已通关", lastPlayedAt: "2026-10-01T10:00:00Z" }
      ];
      const api = createPreviewLauncherApi(twoGames);
      setLauncherApi(api);
      await useLibraryStore.getState().hydrate(api);
      useUiStore.getState().setActiveTheme(themeId);
      useFilterStore.getState().setViewMode("collection");

      const { container } = render(<ThemeHost />);

      const statusSelect = await screen.findByLabelText("状态筛选");
      expect(screen.getByLabelText("书架排序")).toBeInTheDocument();
      const dirBtn = screen.getByLabelText("切换排序方向");
      expect(dirBtn).toBeInTheDocument();
      expect(dirBtn.querySelector("span")).toBeNull();
      expect(screen.queryByRole("button", { name: "导出备份" })).toBeNull();
      expect(screen.queryByRole("button", { name: "恢复备份" })).toBeNull();

      fireEvent.change(statusSelect, { target: { value: "已通关" } });
      await waitFor(() => {
        const grid = container.querySelector<HTMLElement>("[data-game-grid]")!;
        expect(within(grid).queryByText("進行中作品")).toBeNull();
        expect(within(grid).getByText("已通關作品")).toBeInTheDocument();
      });
    }
  );

  it("renders real completeness bar in Aurora and real playtime/completeness + clock in Arcade", async () => {
    const richGame: Game = {
      id: "g1",
      title: "完整度测试",
      coverPath: "D:\\c.jpg",
      backgroundPath: "D:\\bg.jpg",
      description: "这是一段超过二十四个字符的完整作品简介内容用于测试",
      bgmScore: 8.8,
      executablePath: "D:\\game.exe",
      playCount: 5,
      totalPlaySeconds: 3600,
      status: "进行中"
    };
    const api = createPreviewLauncherApi([richGame]);
    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);
    useFilterStore.getState().setSelectedId("g1");

    useUiStore.getState().setActiveTheme("aurora");
    const auroraView = render(<ThemeHost />);
    expect(await auroraView.findByText(/完整度 100%/)).toBeInTheDocument();
    auroraView.unmount();

    useUiStore.getState().setActiveTheme("arcade");
    const arcadeView = render(<ThemeHost />);
    expect(await arcadeView.findByText("进行中 · 100%")).toBeInTheDocument();
    const clockEl = arcadeView.container.querySelector(".clock");
    expect(clockEl?.textContent).toMatch(/^\d{2}:\d{2}$/);
  });

  it.each<ThemeId>(["cinema", "editorial", "arcade", "atelier", "monolux", "aurora"])(
    "omits home-screen popular tag strips in %s even when games have tags",
    async (themeId) => {
      const api = createPreviewLauncherApi(sampleGames);
      setLauncherApi(api);
      await useLibraryStore.getState().hydrate(api);
      useUiStore.getState().setActiveTheme(themeId);
      useFilterStore.getState().setSelectedId("g1");

      const { container } = render(<ThemeHost />);
      await waitFor(() => {
        expect(screen.getAllByText("命运石之门").length).toBeGreaterThan(0);
      });

      expect(container.querySelector(".tagstrip")).toBeNull();
      expect(container.querySelector(".tagline")).toBeNull();
      expect(container.querySelector(".tag-row")).toBeNull();
      expect(container.querySelector(".topics")).toBeNull();
      expect(container.querySelector(".ch-l.tag")).toBeNull();
      expect(screen.queryByText("tags ♪")).toBeNull();
    }
  );

  it.each<readonly [ThemeId, string, string]>([
    ["atelier", ".hero-polaroid .ph", ".hero-polaroid .ph-img"],
    ["aurora", ".cover-main", ".cover-art-img"],
    ["monolux", ".frame.focus .art", ".frame.focus .art-img"],
    ["editorial", ".plate", ".plate-img"],
    ["arcade", ".poster", ".poster img"]
  ])(
    "adapts %s hero frame aspect ratio to natural image dimensions without cropping",
    async (themeId, frameSelector, imgSelector) => {
      const api = createPreviewLauncherApi(sampleGames);
      setLauncherApi(api);
      await useLibraryStore.getState().hydrate(api);
      useUiStore.getState().setActiveTheme(themeId);
      useFilterStore.getState().setSelectedId("g1");

      const { container } = render(<ThemeHost />);
      const img = await waitFor(() => {
        const el = container.querySelector<HTMLImageElement>(imgSelector);
        expect(el).toBeTruthy();
        return el!;
      });

      expect(img.getAttribute("draggable")).toBe("false");
      Object.defineProperty(img, "naturalWidth", { configurable: true, value: 800 });
      Object.defineProperty(img, "naturalHeight", { configurable: true, value: 600 });
      fireEvent.load(img);

      const frame = container.querySelector<HTMLElement>(frameSelector)!;
      await waitFor(() => {
        expect(frame.style.getPropertyValue("--hero-ratio")).toBe("1.3333");
      });
    }
  );

  it("applies per-game heroFit cover and focal coordinates across framed themes and Cinema", async () => {
    const coverGame: Game = {
      id: "g-banner",
      title: "Banner Test",
      backgroundPath: "D:\\banner.png",
      heroFit: "cover",
      heroFocalX: 80,
      heroFocalY: 22
    };
    const api = createPreviewLauncherApi([coverGame]);
    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);
    useFilterStore.getState().setSelectedId("g-banner");

    useUiStore.getState().setActiveTheme("atelier");
    const atelierView = render(<ThemeHost />);
    const img = await waitFor(() => {
      const el = atelierView.container.querySelector<HTMLImageElement>(".hero-polaroid .ph-img");
      expect(el).toBeTruthy();
      return el!;
    });
    const frame = atelierView.container.querySelector<HTMLElement>(".hero-polaroid .ph")!;
    expect(frame.style.getPropertyValue("--hero-ratio")).toBe("1.7778");
    expect(img.style.objectFit).toBe("cover");
    expect(img.style.objectPosition).toBe("80% 22%");
    atelierView.unmount();

    useUiStore.getState().setActiveTheme("cinema");
    const cinemaView = render(<ThemeHost />);
    await waitFor(() => {
      const backdrop = cinemaView.container.querySelector<HTMLElement>(".backdrop");
      expect(backdrop?.style.backgroundPosition).toBe("80% 22%");
    });
  });
});
