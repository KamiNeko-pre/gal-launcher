import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import App from "../App";
import { createPreviewLauncherApi, resetLauncherApi, setLauncherApi } from "../api/client";
import type { CoverCandidate, Game, PlayStatsSummary } from "../domain/types";
import { useFilterStore } from "../stores/filterStore";
import { useLibraryStore } from "../stores/libraryStore";
import { useSessionStore } from "../stores/sessionStore";
import { useTaskStore } from "../stores/taskStore";
import { useUiStore } from "../stores/uiStore";
import { CoverPickerModal } from "./cover-picker/CoverPickerModal";
import { DiscoverModal } from "./discover/DiscoverModal";
import { ProviderSettingsSection } from "./settings/ProviderSettingsSection";
import { PlayStatsModal } from "./stats/PlayStatsModal";

const sampleGame: Game = {
  id: "g1",
  title: "雪之恋",
  originalTitle: "雪の恋",
  developer: "Studio A",
  status: "进行中",
  coverPath: "D:\\Covers\\yuki.jpg",
  tags: ["纯爱"],
  executablePath: "D:\\Games\\snow\\game.exe",
  totalPlaySeconds: 15900,
  sessions: [
    {
      sessionId: "s1",
      startedAt: "2026-06-14T20:00:00Z",
      endedAt: "2026-06-14T22:15:00Z",
      durationSeconds: 8100
    }
  ]
};

describe("UX & P0 Bugfix Regressions", () => {
  beforeEach(() => {
    useLibraryStore.getState().reset();
    useFilterStore.getState().reset();
    useSessionStore.getState().reset();
    useTaskStore.getState().reset();
    useUiStore.getState().reset();
    resetLauncherApi();
  });

  afterEach(() => {
    vi.useRealTimers();
    resetLauncherApi();
  });

  it("Toast auto-dismisses after 3s, pauses on hover, resumes on mouseLeave, resets on consecutive toasts, and does not overlap recovery notices", async () => {
    const api = createPreviewLauncherApi([sampleGame]);
    setLauncherApi(api);
    render(<App />);
    await waitFor(() => expect(useLibraryStore.getState().hydrated).toBe(true));

    vi.useFakeTimers();

    act(() => {
      useUiStore.getState().showToast("已关闭超分");
    });
    const toastBtn = screen.getByTitle(/点击关闭提示/);
    expect(toastBtn).toHaveTextContent("已关闭超分");

    // Still visible just before 3s
    act(() => {
      vi.advanceTimersByTime(2500);
    });
    expect(screen.getByText("已关闭超分")).toBeInTheDocument();

    // Hover pauses timer
    fireEvent.mouseEnter(toastBtn);
    act(() => {
      vi.advanceTimersByTime(5000);
    });
    expect(screen.getByText("已关闭超分")).toBeInTheDocument();

    // MouseLeave resumes remaining timer and dismisses
    fireEvent.mouseLeave(toastBtn);
    act(() => {
      vi.advanceTimersByTime(1000);
    });
    expect(screen.queryByText("已关闭超分")).toBeNull();
    expect(useUiStore.getState().toastNotice).toBe("");

    // Consecutive toast resets 3s timer cleanly
    act(() => {
      useUiStore.getState().showToast("第一条提示");
    });
    act(() => {
      vi.advanceTimersByTime(2000);
      useUiStore.getState().showToast("第二条提示");
    });
    act(() => {
      vi.advanceTimersByTime(1500);
    });
    expect(screen.getByText("第二条提示")).toBeInTheDocument();
    act(() => {
      vi.advanceTimersByTime(1500);
    });
    expect(screen.queryByText("第二条提示")).toBeNull();

    // Simultaneous recovery notice & toast live in shared non-overlapping stack
    act(() => {
      useUiStore.getState().pushErrorNotice({
        id: "err-1",
        severity: "banner",
        title: "测试告警",
        guidance: "请重试"
      });
      useUiStore.getState().showToast("共存提示");
    });
    const stack = document.querySelector(".floating-feedback-stack");
    expect(stack).not.toBeNull();
    expect(stack?.querySelector(".recovery-notices")).not.toBeNull();
    expect(stack?.querySelector(".toast")).not.toBeNull();
  });

  it("PlayStatsModal fixes minute-vs-session unit bug, shows rich tooltips on heatmap/monthly/24h charts, day footprint, and top game thumbnails", async () => {
    const api = createPreviewLauncherApi([sampleGame]);
    const mockStats: PlayStatsSummary = {
      year: 2026,
      availableYears: [2026],
      totalSeconds: 2035980, // 33933 minutes -> 565 hours
      totalRecordedSeconds: 2035980,
      totalSessions: 138,
      activeDays: 68,
      longestStreakDays: 12,
      averageSessionSeconds: 14753,
      peakHour: 22,
      heatmap: [
        {
          date: "2026-06-14",
          count: 265,
          level: 4,
          seconds: 15900,
          sessions: 2,
          games: [{ gameId: "g1", title: "雪之恋", seconds: 15900 }]
        }
      ],
      monthlySeconds: [0, 0, 0, 0, 0, 15900, 0, 0, 0, 0, 0, 0],
      monthlySessions: [0, 0, 0, 0, 0, 2, 0, 0, 0, 0, 0, 0],
      hourlySeconds: new Array<number>(24).fill(0).map((_, h) => (h === 22 ? 15900 : 0)),
      hourlySessions: new Array<number>(24).fill(0).map((_, h) => (h === 22 ? 2 : 0)),
      statusCounts: { 进行中: 1 },
      topGames: [{ id: "g1", name: "雪之恋", seconds: 15900, sessionCount: 2, coverPath: "D:\\Covers\\yuki.jpg" }],
      topDevelopers: [{ name: "Studio A", seconds: 15900, gameCount: 1 }],
      topTags: [{ name: "纯爱", seconds: 15900, gameCount: 1 }]
    };

    vi.spyOn(api.session, "getPlayStats").mockResolvedValue(mockStats);
    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);
    useUiStore.getState().setIsStatsOpen(true);

    const { container } = render(<PlayStatsModal />);

    expect(await screen.findByText(/2026 年共 565 小时 · 138 次游玩 · 68 个活跃日/)).toBeInTheDocument();
    expect(screen.queryByText(/33933 次/)).toBeNull();
    expect(screen.getByText("夜猫推图")).toBeInTheDocument();

    // Heatmap block hover tooltip (flips below when near top of outer box & ignores inner scrollLeft offset) & click footprint
    const heatmapBox = container.querySelector(".stats-heatmap-box") as HTMLElement;
    const heatmapScroll = container.querySelector(".stats-heatmap-scroll") as HTMLElement;
    expect(heatmapBox).not.toBeNull();
    expect(heatmapScroll).not.toBeNull();
    heatmapBox.getBoundingClientRect = () =>
      ({ left: 100, top: 200, right: 900, bottom: 420, width: 800, height: 220, x: 100, y: 200, toJSON: () => ({}) } as DOMRect);

    const targetBlock = container.querySelector('[data-date="2026-06-14"]') as Element;
    expect(targetBlock).not.toBeNull();
    targetBlock.getBoundingClientRect = () =>
      ({ left: 420, top: 245, right: 432, bottom: 257, width: 12, height: 12, x: 420, y: 245, toJSON: () => ({}) } as DOMRect);
    fireEvent.mouseEnter(targetBlock);
    const heatmapTooltip = screen.getByRole("tooltip");
    expect(heatmapTooltip).toHaveClass("is-below");
    expect(heatmapTooltip.style.left).toBe("326px");
    expect(heatmapTooltip.style.top).toBe("65px");
    expect(heatmapTooltip).toHaveTextContent("2026-06-14 周日");
    expect(heatmapTooltip).toHaveTextContent("4小时25分");
    expect(heatmapTooltip).toHaveTextContent("2 次游玩");
    expect(heatmapTooltip).toHaveTextContent("雪之恋");

    // Lower-row block places tooltip above
    targetBlock.getBoundingClientRect = () =>
      ({ left: 860, top: 360, right: 872, bottom: 372, width: 12, height: 12, x: 860, y: 360, toJSON: () => ({}) } as DOMRect);
    fireEvent.mouseEnter(targetBlock);
    expect(screen.getByRole("tooltip")).not.toHaveClass("is-below");
    expect(screen.getByRole("tooltip").style.left).toBe("560px"); // clamped to box width - 240
    expect(screen.getByRole("tooltip").style.top).toBe("152px");

    fireEvent.click(targetBlock);
    const footprint = screen.getByLabelText("当日游玩足迹");
    expect(footprint).toHaveTextContent("2026-06-14 周日");
    expect(footprint).toHaveTextContent("雪之恋");

    // Monthly & 24h hover columns (including zero-hour columns)
    const monthChart = screen.getByLabelText("月度游玩趋势柱状图");
    const monthCols = monthChart.querySelectorAll(".stats-bar-col");
    expect(monthCols).toHaveLength(12);
    fireEvent.mouseEnter(monthCols[5]); // June
    expect(screen.getByText("6 月")).toBeInTheDocument();
    expect(screen.getAllByText("4小时25分").length).toBeGreaterThanOrEqual(2);

    const hourChart = screen.getByLabelText("24小时游玩时段柱状图");
    const hourCols = hourChart.querySelectorAll(".stats-bar-col");
    expect(hourCols).toHaveLength(24);
    fireEvent.mouseEnter(hourCols[22]); // 22:00
    expect(screen.getByText("22:00–22:59")).toBeInTheDocument();

    // Top game shows cover image and navigates to DetailSheet on click
    const coverImg = screen.getByAltText("雪之恋 封面");
    expect(coverImg).toBeInTheDocument();
    fireEvent.click(coverImg.closest("button")!);
    expect(useFilterStore.getState().selectedId).toBe("g1");
    expect(useUiStore.getState().isStatsOpen).toBe(false);
    expect(useUiStore.getState().isInfoOpen).toBe(true);
  });

  it("DiscoverModal never mislabels non-Chinese items as 官中 in top mode and renders clean tags", async () => {
    const api = createPreviewLauncherApi([sampleGame]);
    vi.spyOn(api.metadata, "fetchDiscoverFeed").mockResolvedValue({
      source: "bangumi",
      mode: "top",
      page: 1,
      hasMore: false,
      cached: false,
      fetchedAt: "2026-12-03T00:00:00Z",
      items: [
        {
          source: "bangumi",
          sourceId: "b1",
          title: "白色相簿2",
          originalTitle: "WHITE ALBUM 2",
          developer: "Leaf",
          releaseDate: "2010-03-26",
          rating: 9.1,
          ratingCount: 3200,
          tags: ["GAL", "恋爱"],
          hasChinese: false,
          officialUrl: "https://bgm.tv/subject/1"
        },
        {
          source: "bangumi",
          sourceId: "b2",
          title: "ATRI",
          originalTitle: "ATRI -My Dear Moments-",
          developer: "Frontwing",
          releaseDate: "2020-06-19",
          rating: 8.5,
          tags: ["官中", "催泪"],
          hasChinese: true,
          officialUrl: "https://bgm.tv/subject/2"
        }
      ]
    });
    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);
    useUiStore.getState().setIsDiscoverOpen(true);

    render(<DiscoverModal />);

    expect(await screen.findByText("白色相簿2")).toBeInTheDocument();
    expect(screen.getByText("ATRI")).toBeInTheDocument();
    // "官中" appears once on the mode filter button and once on ATRI's badge (NOT on 白色相簿2)
    expect(screen.getAllByText("官中")).toHaveLength(2);
    expect(screen.getByText("★ 9.1 (3200)")).toBeInTheDocument();
    expect(screen.getByText("GAL")).toBeInTheDocument();
    expect(screen.getByText("催泪")).toBeInTheDocument();
  });

  it("CoverPickerModal allows clicking candidates without waiting for img onLoad and keeps modal open on stop-waiting", async () => {
    const api = createPreviewLauncherApi([sampleGame]);
    const cancelSpy = vi.spyOn(api.cover, "cancelCoverSearch").mockResolvedValue();
    let resolveSearch!: (v: CoverCandidate[]) => void;
    vi.spyOn(api.cover, "findCoverCandidates").mockImplementationOnce(
      () =>
        new Promise<CoverCandidate[]>((res) => {
          resolveSearch = res;
        })
    );
    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);
    useUiStore.getState().openCoverPicker("g1");

    render(<CoverPickerModal />);

    // Stop waiting keeps CoverPickerModal open with clear guidance and aborts backend search
    fireEvent.click(screen.getByRole("button", { name: "停止等待" }));
    expect(cancelSpy).toHaveBeenCalledTimes(1);
    expect(screen.getByText(/已停止等待网络搜图/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /换关键词/ })).toBeInTheDocument();

    // Late resolution must be ignored
    await act(async () => {
      resolveSearch([{ id: "late", title: "Late", source: "Steam", path: "D:\\late.jpg", width: 1280, height: 720, score: 1, reason: "late" }]);
    });
    expect(screen.queryByText("late")).toBeNull();

    // Re-search returns candidate -> clickable immediately without firing img onLoad
    vi.spyOn(api.cover, "findCoverCandidates").mockResolvedValueOnce([
      { id: "c-fast", title: "Fast", source: "Steam", path: "D:\\fast.jpg", width: 1280, height: 720, score: 1, reason: "清晰横图" }
    ]);
    fireEvent.click(screen.getByRole("button", { name: /重新搜索/ }));
    const candidateText = await screen.findByText("清晰横图");
    const cardBtn = candidateText.closest("button");
    expect(cardBtn).not.toBeNull();
    expect(cardBtn).not.toBeDisabled();
  });

  it("CoverPickerModal displays ratio badges and saves per-game cover-fit focal coordinates", async () => {
    const gameWithBanner = {
      ...sampleGame,
      id: "g-focal",
      backgroundPath: "D:\\banner.png"
    };
    const api = createPreviewLauncherApi([gameWithBanner]);
    const patchSpy = vi.spyOn(api.library, "patchGame");
    vi.spyOn(api.cover, "findCoverCandidates").mockResolvedValue([
      { id: "c-std", title: "Std", source: "月幕主图", path: "D:\\std.jpg", width: 1280, height: 720, score: 220, reason: "标准" },
      { id: "c-wide", title: "Wide", source: "SteamGridDB", path: "D:\\wide.png", width: 3840, height: 1240, score: 150, reason: "超宽" }
    ]);
    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);
    useUiStore.getState().openCoverPicker("g-focal");

    render(<CoverPickerModal />);
    expect(await screen.findByText("标准横图")).toBeInTheDocument();
    expect(screen.getByText("超宽条幅")).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: /铺满画框/ }));
    fireEvent.click(screen.getByRole("button", { name: "偏右" }));
    fireEvent.click(screen.getByRole("button", { name: "保存构图" }));

    await waitFor(() =>
      expect(patchSpy).toHaveBeenCalledWith(
        "g-focal",
        expect.objectContaining({
          mode: "manual",
          heroFit: "cover",
          heroFocalX: 80,
          heroFocalY: 50
        })
      )
    );
  });

  it("ProviderSettingsSection saves cover gateway URL/token and displays live gateway health capabilities", async () => {
    const api = createPreviewLauncherApi([sampleGame]);
    const setSpy = vi.spyOn(api.window, "setProviderSettings");
    const probeSpy = vi.spyOn(api.cover, "testCoverGateway").mockResolvedValue({
      ok: true,
      url: "https://cover.example.com",
      version: "2.1.0",
      latencyMs: 38,
      capabilities: { steamGridDB: true, igdb: true, cngal: true },
      cachedEntries: 15,
      cachedAssets: 60,
      message: "连接正常"
    });
    setLauncherApi(api);

    render(<ProviderSettingsSection />);
    expect(await screen.findByText("CnGal 资料站")).toBeInTheDocument();
    expect(screen.getByText("IGDB")).toBeInTheDocument();

    fireEvent.change(screen.getByLabelText("搜图聚合网关地址"), {
      target: { value: "https://cover.example.com/" }
    });
    fireEvent.change(screen.getByLabelText("网关访问令牌"), {
      target: { value: "tok-123" }
    });
    fireEvent.click(screen.getByRole("button", { name: "保存网关" }));
    await waitFor(() =>
      expect(setSpy).toHaveBeenCalledWith(
        expect.objectContaining({
          coverGatewayUrl: "https://cover.example.com",
          coverGatewayToken: "tok-123"
        })
      )
    );

    fireEvent.click(screen.getByRole("button", { name: "测试网关连接" }));
    expect(probeSpy).toHaveBeenCalledWith("https://cover.example.com", "tok-123");
    expect(await screen.findByText(/缓存 15 条 \/ 60 图/)).toBeInTheDocument();
    expect(screen.getByText(/steamGridDB \/ igdb \/ cngal/)).toBeInTheDocument();
  });

  it("bounds stats-backfill grid tracks with minmax(0, ...) and styles modal selects to prevent long-title horizontal overflow", () => {
    const stylesCss = readFileSync(resolve(__dirname, "../themes/styles/styles.css"), "utf8");
    expect(stylesCss).toContain("container: stats-backfill / inline-size;");
    expect(stylesCss).toContain("grid-template-columns: minmax(0, 1fr);");
    expect(stylesCss).toContain(".stats-backfill-fields > :is(select, input)");
    expect(stylesCss).toContain("@container stats-backfill (inline-size < 680px)");
    expect(stylesCss).toContain("grid-template-columns: repeat(3, minmax(0, 1fr)) minmax(0, 1.6fr);");
    expect(stylesCss).toMatch(/\.modal select \{[\s\S]*?border-radius:\s*10px;/);
  });
});
