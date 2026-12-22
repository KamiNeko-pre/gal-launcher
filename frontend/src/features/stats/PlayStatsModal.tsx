import { cloneElement, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { BarChart3, CalendarDays, CalendarPlus, Clock3, Flame, Sparkles, Trophy, X } from "lucide-react";
import { ActivityCalendar, type Activity } from "react-activity-calendar";
import { getLauncherApi, normalizeApiError } from "../../api/client";
import { resolveDisplayTitle } from "../../domain/displayTitle";
import { formatExactDuration, formatPlayTime } from "../../domain/playTime";
import type { PlayStatsHeatmapDay, PlayStatsSummary, ThemeId } from "../../domain/types";
import { useFilterStore } from "../../stores/filterStore";
import { useLibraryStore } from "../../stores/libraryStore";
import { useUiStore } from "../../stores/uiStore";
import { PlayStatsCharts } from "./PlayStatsCharts";

const CALENDAR_LABELS = {
  months: ["1月", "2月", "3月", "4月", "5月", "6月", "7月", "8月", "9月", "10月", "11月", "12月"],
  weekdays: ["日", "一", "二", "三", "四", "五", "六"],
  legend: { less: "少", more: "多" }
};

const WEEKDAY_NAMES = ["周日", "周一", "周二", "周三", "周四", "周五", "周六"] as const;

const HEATMAP_THEME_PALETTES: Record<ThemeId, string[]> = {
  cinema: ["#1b2434", "#244861", "#2f7092", "#4ba0c8", "#7eb8da"],
  arcade: ["#1d2138", "#2d3b6e", "#3d5fa8", "#508be0", "#68b5ff"],
  aurora: ["#e6dfec", "#d3bdd1", "#c29bb8", "#b589a8", "#a87899"],
  atelier: ["#eadbd4", "#e3c3cb", "#d39dae", "#bf7d95", "#ab657f"],
  editorial: ["#e7dcc8", "#dfc0b0", "#cf917b", "#be6851", "#ad4534"],
  monolux: ["#e2e8e3", "#b8d5cd", "#7eb3a6", "#3d8b7d", "#0b635a"]
};

const STATUS_BAR_ORDER: readonly { key: string; label: string; toneClass: string }[] = [
  { key: "已通关", label: "已通关", toneClass: "is-done" },
  { key: "进行中", label: "进行中", toneClass: "is-active" },
  { key: "未开始", label: "未开始", toneClass: "is-idle" },
  { key: "想玩", label: "想玩", toneClass: "is-wish" },
  { key: "搁置", label: "搁置", toneClass: "is-paused" }
];

function isLightModalTheme(theme: ThemeId): boolean {
  return theme === "aurora" || theme === "atelier" || theme === "editorial" || theme === "monolux";
}

function todayLocalISO(): string {
  const now = new Date();
  return `${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, "0")}-${String(now.getDate()).padStart(2, "0")}`;
}

function formatDateWithWeekday(dateStr: string): string {
  const parsed = new Date(`${dateStr}T12:00:00`);
  if (!Number.isFinite(parsed.getTime())) return dateStr;
  return `${dateStr} ${WEEKDAY_NAMES[parsed.getDay()]}`;
}

function formatTotalHoursSummary(seconds: number): string {
  if (!seconds || seconds <= 0) return "0 小时";
  if (seconds < 3600) return `${Math.max(1, Math.round(seconds / 60))} 分钟`;
  return `${Math.floor(seconds / 3600)} 小时`;
}

function resolvePeakHourPersona(stats: PlayStatsSummary | null): { label: string; detail: string } {
  if (!stats) return { label: "暂无记录", detail: "开始游玩后生成画像" };
  let peak = typeof stats.peakHour === "number" ? stats.peakHour : -1;
  if (peak < 0 && Array.isArray(stats.hourlySeconds)) {
    let bestSecs = 0;
    for (let h = 0; h < stats.hourlySeconds.length; h += 1) {
      if ((stats.hourlySeconds[h] || 0) > bestSecs) {
        bestSecs = stats.hourlySeconds[h];
        peak = h;
      }
    }
  }
  if (peak < 0 || peak > 23) return { label: "暂无时段画像", detail: "今年尚无有效计时" };
  const hh = `${String(peak).padStart(2, "0")}:00`;
  if (peak <= 4) return { label: "深夜党", detail: `常在 ${hh} 前后推图` };
  if (peak <= 8) return { label: "清晨党", detail: `常在 ${hh} 前后推图` };
  if (peak <= 11) return { label: "上午党", detail: `常在 ${hh} 前后推图` };
  if (peak <= 17) return { label: "午后推图", detail: `常在 ${hh} 前后推图` };
  if (peak <= 21) return { label: "晚间推图", detail: `常在 ${hh} 前后推图` };
  return { label: "夜猫推图", detail: `常在 ${hh} 前后推图` };
}

function buildCalendarActivities(stats: PlayStatsSummary | null, year: number): Activity[] {
  const map = new Map<string, Activity>();
  for (const day of stats?.heatmap || []) {
    if (!day?.date) continue;
    map.set(day.date, {
      date: day.date,
      count: Math.max(0, day.count || 0),
      level: Math.max(0, Math.min(4, day.level || 0))
    });
  }
  const jan1 = `${year}-01-01`;
  const dec31 = `${year}-12-31`;
  if (!map.has(jan1)) map.set(jan1, { date: jan1, count: 0, level: 0 });
  if (!map.has(dec31)) map.set(dec31, { date: dec31, count: 0, level: 0 });
  return Array.from(map.values()).sort((a, b) => a.date.localeCompare(b.date));
}

export function PlayStatsModal() {
  const isOpen = useUiStore((s) => s.isStatsOpen);
  const activeTheme = useUiStore((s) => s.activeTheme);
  const setIsOpen = useUiStore((s) => s.setIsStatsOpen);
  const setIsInfoOpen = useUiStore((s) => s.setIsInfoOpen);
  const showToast = useUiStore((s) => s.showToast);
  const pushErrorNotice = useUiStore((s) => s.pushErrorNotice);

  const games = useLibraryStore((s) => s.games);
  const gamesById = useLibraryStore((s) => s.gamesById);
  const applyAuthoritativeGame = useLibraryStore((s) => s.applyAuthoritativeGame);
  const displayTitlePreference = useFilterStore((s) => s.displayTitlePreference);
  const setSelectedId = useFilterStore((s) => s.setSelectedId);

  const currentYear = new Date().getFullYear();
  const [year, setYear] = useState(currentYear);
  const [stats, setStats] = useState<PlayStatsSummary | null>(null);
  const [knownYears, setKnownYears] = useState<number[]>([]);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  const [hoveredDay, setHoveredDay] = useState<{ date: string; x: number; y: number; placeBelow: boolean } | null>(null);
  const [selectedDate, setSelectedDate] = useState<string | null>(null);

  const [backfillGameId, setBackfillGameId] = useState("");
  const [backfillDate, setBackfillDate] = useState(todayLocalISO);
  const [backfillMinutes, setBackfillMinutes] = useState("60");
  const [backfillNote, setBackfillNote] = useState("");
  const [backfillError, setBackfillError] = useState("");
  const [submitting, setSubmitting] = useState(false);

  const heatmapBoxRef = useRef<HTMLDivElement | null>(null);
  const statsRequestRef = useRef(0);

  const loadStats = useCallback(async (targetYear: number) => {
    const request = ++statsRequestRef.current;
    setLoading(true);
    setError("");
    setStats(null);
    setHoveredDay(null);
    setSelectedDate(null);
    try {
      const data = await getLauncherApi().session.getPlayStats(targetYear);
      if (request === statsRequestRef.current) {
        setStats(data);
        if (Array.isArray(data?.availableYears) && data.availableYears.length > 0) {
          setKnownYears((prev) => Array.from(new Set([...prev, ...data.availableYears])));
        }
      }
    } catch (err) {
      if (request === statsRequestRef.current) {
        setStats(null);
        setError(normalizeApiError(err, "读取游玩统计失败").message);
      }
    } finally {
      if (request === statsRequestRef.current) setLoading(false);
    }
  }, []);

  useEffect(() => {
    if (!isOpen) return;
    void loadStats(year);
    return () => { statsRequestRef.current++; };
  }, [isOpen, year, loadStats]);

  useEffect(() => {
    if (!isOpen) return;
    if (games.length === 0) {
      if (backfillGameId) setBackfillGameId("");
      return;
    }
    if (!backfillGameId || !games.some((g) => g.id === backfillGameId)) {
      setBackfillGameId(games[0].id);
    }
  }, [isOpen, backfillGameId, games]);

  const calendarData = useMemo(() => buildCalendarActivities(stats, year), [stats, year]);
  const dayMap = useMemo(() => {
    const map = new Map<string, PlayStatsHeatmapDay>();
    for (const day of stats?.heatmap || []) {
      if (day?.date) map.set(day.date, day);
    }
    return map;
  }, [stats?.heatmap]);

  const years = useMemo(() => {
    const set = new Set<number>([currentYear, year, ...knownYears, ...(stats?.availableYears || [])]);
    return Array.from(set).sort((a, b) => b - a);
  }, [currentYear, year, knownYears, stats?.availableYears]);

  if (!isOpen) return null;

  const isLight = isLightModalTheme(activeTheme);
  const palette = HEATMAP_THEME_PALETTES[activeTheme] || HEATMAP_THEME_PALETTES.cinema;
  const recordedSeconds = stats?.totalRecordedSeconds ?? stats?.totalSeconds ?? 0;
  const totalSessions = stats?.totalSessions ?? 0;
  const activeDays = stats?.activeDays ?? 0;
  const avgSessionSeconds =
    typeof stats?.averageSessionSeconds === "number"
      ? stats.averageSessionSeconds
      : totalSessions > 0
        ? Math.round(recordedSeconds / totalSessions)
        : 0;
  const peakPersona = resolvePeakHourPersona(stats);
  const favoriteDev = stats?.topDevelopers?.[0];

  const statusEntries = STATUS_BAR_ORDER.map((item) => ({
    ...item,
    count: stats?.statusCounts?.[item.key] || 0
  })).filter((item) => item.count > 0);
  for (const [key, count] of Object.entries(stats?.statusCounts || {})) {
    if (count > 0 && !STATUS_BAR_ORDER.some((item) => item.key === key)) {
      statusEntries.push({ key, label: key, toneClass: "is-other", count });
    }
  }
  const totalStatusGames = statusEntries.reduce((sum, item) => sum + item.count, 0);

  const hoveredInfo = hoveredDay
    ? dayMap.get(hoveredDay.date) ?? { date: hoveredDay.date, count: 0, level: 0, seconds: 0, sessions: 0 }
    : null;
  const selectedInfo = selectedDate
    ? dayMap.get(selectedDate) ?? { date: selectedDate, count: 0, level: 0, seconds: 0, sessions: 0 }
    : null;

  function handleNavigateToGame(gameId: string) {
    if (!gamesById[gameId]) return;
    setSelectedId(gameId);
    setIsOpen(false);
    setIsInfoOpen(true);
  }

  function handleBlockHover(date: string, target: EventTarget | null) {
    const box = heatmapBoxRef.current;
    let x = 16;
    let y = 16;
    let placeBelow = false;
    if (box && target instanceof Element) {
      const boxRect = box.getBoundingClientRect();
      const targetRect = target.getBoundingClientRect();
      if (boxRect.width > 0 && targetRect.width > 0) {
        const relX = targetRect.left - boxRect.left + targetRect.width / 2;
        const relTop = targetRect.top - boxRect.top;
        const relBottom = targetRect.bottom - boxRect.top;
        x = Math.min(Math.max(12, relX), Math.max(12, boxRect.width - 240));
        if (relTop < 120) {
          placeBelow = true;
          y = relBottom + 8;
        } else {
          y = Math.max(8, relTop - 8);
        }
      }
    }
    setHoveredDay({ date, x, y, placeBelow });
  }

  async function submitBackfill() {
    setBackfillError("");
    const mins = Number(backfillMinutes);
    if (!backfillGameId) {
      setBackfillError("请先选择作品");
      showToast("请先选择作品");
      return;
    }
    if (!/^\d{4}-\d{2}-\d{2}$/.test(backfillDate)) {
      setBackfillError("请选择有效日期 (YYYY-MM-DD)");
      showToast("请选择有效日期 (YYYY-MM-DD)");
      return;
    }
    if (backfillDate > todayLocalISO()) {
      setBackfillError("不能补录未来的游玩记录，请选择今天或更早的日期。");
      showToast("不能补录未来的游玩记录");
      return;
    }
    if (!Number.isFinite(mins) || mins < 1) {
      setBackfillError("补录时长至少 1 分钟");
      showToast("补录时长至少 1 分钟");
      return;
    }
    setSubmitting(true);
    try {
      const updated = await getLauncherApi().session.addManualPlaySession({
        gameId: backfillGameId,
        date: backfillDate,
        durationMinutes: Math.round(mins),
        note: backfillNote.trim() || undefined
      });
      applyAuthoritativeGame(updated);
      setBackfillNote("");
      const recordYear = Number(backfillDate.slice(0, 4));
      if (Number.isFinite(recordYear) && recordYear !== year) {
        setYear(recordYear);
      } else {
        await loadStats(year);
      }
      showToast(`已补录 ${Math.round(mins)} 分钟游玩记录`);
    } catch (err) {
      pushErrorNotice({
        title: "补录游玩记录失败",
        guidance: "请确认作品和日期有效后重试。",
        details: normalizeApiError(err).message,
        actionLabel: "重试补录",
        onRecover: () => submitBackfill()
      });
    } finally {
      setSubmitting(false);
    }
  }

  async function handleBackfillSubmit(e: React.FormEvent) {
    e.preventDefault();
    await submitBackfill();
  }

  return (
    <div
      className="modal-backdrop"
      onClick={(e) => {
        if (e.target === e.currentTarget) setIsOpen(false);
      }}
    >
      <section className="modal stats-modal" role="dialog" aria-modal="true" aria-labelledby="play-stats-title">
        <div className="modal-header">
          <div className="stats-header-title">
            <h2 id="play-stats-title">
              <BarChart3 size={18} /> Galgame 收藏馆 · 游玩档案
            </h2>
            <select aria-label="统计年份" value={year} onChange={(e) => setYear(Number(e.target.value))}>
              {years.map((y) => (
                <option key={y} value={y}>
                  {y} 年
                </option>
              ))}
            </select>
          </div>
          <button type="button" className="icon-button" aria-label="关闭游玩统计" onClick={() => setIsOpen(false)}>
            <X size={18} />
          </button>
        </div>

        {error && (
          <p className="provider-blocked" role="alert" style={{ margin: "0 20px 12px" }}>
            {error}{" "}
            <button type="button" className="text-button" onClick={() => void loadStats(year)}>
              重试
            </button>
          </p>
        )}

        {error && !stats ? (
          <div className="candidate-empty" style={{ margin: "20px", textAlign: "center" }}>
            <p>未能加载 {year} 年游玩统计，请点击上方「重试」或切换其他年份。</p>
          </div>
        ) : (
        <>
        <div className="stats-kpi-grid">
          <div className="stats-kpi-card">
            <span>
              <Clock3 size={13} /> 年度总时长
            </span>
            <strong>{formatPlayTime(recordedSeconds)}</strong>
          </div>
          <div className="stats-kpi-card">
            <span>
              <CalendarDays size={13} /> 活跃天数
            </span>
            <strong>{activeDays} 天</strong>
          </div>
          <div className="stats-kpi-card">
            <span>
              <Flame size={13} /> 最长连续天数
            </span>
            <strong>{stats?.longestStreakDays ?? 0} 天</strong>
          </div>
          <div className="stats-kpi-card">
            <span>
              <Trophy size={13} /> 游玩次数
            </span>
            <strong>{totalSessions} 次</strong>
          </div>
        </div>

        <div className="stats-persona-strip">
          <div className="stats-persona-item">
            <span className="stats-persona-label">
              <Sparkles size={13} /> 推图时段画像
            </span>
            <strong>{peakPersona.label}</strong>
            <small>{peakPersona.detail}</small>
          </div>
          <div className="stats-persona-item">
            <span className="stats-persona-label">平均单次时长</span>
            <strong>{avgSessionSeconds > 0 ? formatExactDuration(avgSessionSeconds) : "0分钟"}</strong>
            <small>{totalSessions > 0 ? `基于 ${totalSessions} 次会话` : "暂无会话记录"}</small>
          </div>
          <div className="stats-persona-item">
            <span className="stats-persona-label">最爱社团</span>
            <strong>{favoriteDev ? favoriteDev.name : "暂无"}</strong>
            <small>{favoriteDev ? `累计 ${formatPlayTime(favoriteDev.seconds)}` : "完善社团信息后展示"}</small>
          </div>
          <div className="stats-persona-item stats-persona-progress">
            <div className="stats-persona-progress-head">
              <span className="stats-persona-label">通关进度分布</span>
              <small>{totalStatusGames} 部作品</small>
            </div>
            {totalStatusGames > 0 ? (
              <>
                <div className="stats-progress-track" aria-label="通关进度比例条">
                  {statusEntries.map((item) => (
                    <span
                      key={item.key}
                      className={`stats-progress-seg ${item.toneClass}`}
                      style={{ width: `${(item.count / totalStatusGames) * 100}%` }}
                      title={`${item.label} ${item.count} 部 (${Math.round((item.count / totalStatusGames) * 100)}%)`}
                    />
                  ))}
                </div>
                <div className="stats-progress-legend">
                  {statusEntries.map((item) => (
                    <span key={item.key} className={`stats-progress-chip ${item.toneClass}`}>
                      <i />
                      {item.label} {item.count}
                    </span>
                  ))}
                </div>
              </>
            ) : (
              <small>书库暂无作品</small>
            )}
          </div>
        </div>

        <div
          ref={heatmapBoxRef}
          className="stats-heatmap-box"
          onMouseLeave={() => setHoveredDay(null)}
        >
          <div className="stats-heatmap-header">
            <strong className="stats-heatmap-summary">
              {year} 年共 {formatTotalHoursSummary(recordedSeconds)} · {totalSessions} 次游玩 · {activeDays} 个活跃日
            </strong>
            <small className="stats-panel-sub">悬停方块查看当日作品明细，点击可固定查看足迹</small>
          </div>

          <div className="stats-heatmap-scroll" onScroll={() => setHoveredDay(null)}>
            <ActivityCalendar
              data={calendarData}
              loading={loading}
              colorScheme={isLight ? "light" : "dark"}
              theme={isLight ? { light: palette } : { dark: palette }}
              labels={CALENDAR_LABELS}
              showTotalCount={false}
              showColorLegend
              blockSize={12}
              blockMargin={3}
              blockRadius={3}
              fontSize={12}
              renderBlock={(block, activity) => {
                const dayInfo = dayMap.get(activity.date);
                const hasActivity = Boolean((dayInfo?.seconds || 0) > 0 || (dayInfo?.sessions || 0) > 0 || activity.count > 0);
                const x = Number(block.props.x ?? 0);
                const y = Number(block.props.y ?? 0);
                const size = Number(block.props.width ?? 12);
                const isSelected = selectedDate === activity.date;
                const styledRect = cloneElement(block, {
                  className: `stats-heat-rect ${hasActivity ? "has-activity" : ""} ${isSelected ? "is-selected" : ""}`,
                  onMouseEnter: (e) => handleBlockHover(activity.date, e.currentTarget),
                  onFocus: (e) => handleBlockHover(activity.date, e.currentTarget),
                  onClick: () => {
                    if (!hasActivity) return;
                    setSelectedDate((cur) => (cur === activity.date ? null : activity.date));
                  }
                });

                return (
                  <g
                    className="stats-heat-cell"
                    onMouseLeave={() =>
                      setHoveredDay((cur) => (cur?.date === activity.date ? null : cur))
                    }
                  >
                    <rect
                      x={x - 1.5}
                      y={y - 1.5}
                      width={size + 3}
                      height={size + 3}
                      fill="transparent"
                      onMouseEnter={(e) => handleBlockHover(activity.date, e.currentTarget)}
                      onClick={() => {
                        if (!hasActivity) return;
                        setSelectedDate((cur) => (cur === activity.date ? null : activity.date));
                      }}
                    />
                    {styledRect}
                  </g>
                );
              }}
            />
          </div>

          {hoveredInfo && hoveredDay && (
            <div
              className={`stats-floating-tooltip ${hoveredDay.placeBelow ? "is-below" : ""}`}
              role="tooltip"
              style={{ left: hoveredDay.x, top: hoveredDay.y }}
            >
              <div className="stats-tooltip-head">
                <strong>{formatDateWithWeekday(hoveredInfo.date)}</strong>
                <span>
                  {hoveredInfo.seconds > 0
                    ? `${formatExactDuration(hoveredInfo.seconds)} · ${hoveredInfo.sessions || 0} 次游玩`
                    : "当日未游玩"}
                </span>
              </div>
              {hoveredInfo.games && hoveredInfo.games.length > 0 ? (
                <ul className="stats-tooltip-games">
                  {hoveredInfo.games.slice(0, 4).map((g) => (
                    <li key={g.gameId || g.title}>
                      <span>{g.title}</span>
                      <em>{formatExactDuration(g.seconds)}</em>
                    </li>
                  ))}
                  {hoveredInfo.games.length > 4 && (
                    <li className="stats-tooltip-more">等共 {hoveredInfo.games.length} 部作品</li>
                  )}
                </ul>
              ) : (
                hoveredInfo.sessions > 0 && (
                  <small className="stats-tooltip-fallback">当日共 {hoveredInfo.sessions} 次游玩记录</small>
                )
              )}
            </div>
          )}

          {selectedInfo && (
            <div className="stats-day-footprint" aria-label="当日游玩足迹">
              <div className="stats-day-footprint-head">
                <div>
                  <strong>当日游玩足迹 · {formatDateWithWeekday(selectedInfo.date)}</strong>
                  <span>
                    共 {formatExactDuration(selectedInfo.seconds)} · {selectedInfo.sessions || 0} 次游玩
                  </span>
                </div>
                <button type="button" className="text-button" onClick={() => setSelectedDate(null)}>
                  收起
                </button>
              </div>
              {selectedInfo.games && selectedInfo.games.length > 0 ? (
                <div className="stats-day-footprint-list">
                  {selectedInfo.games.map((g) => {
                    const exists = Boolean(g.gameId && gamesById[g.gameId]);
                    return (
                      <button
                        key={g.gameId || g.title}
                        type="button"
                        className="stats-footprint-chip"
                        disabled={!exists}
                        onClick={() => exists && handleNavigateToGame(g.gameId)}
                      >
                        <span>{g.title}</span>
                        <em>{formatExactDuration(g.seconds)}</em>
                      </button>
                    );
                  })}
                </div>
              ) : (
                <p className="sheet-hint">当日共记录 {selectedInfo.sessions} 次游玩，累计 {formatExactDuration(selectedInfo.seconds)}。</p>
              )}
            </div>
          )}
        </div>

        {stats && (
          <PlayStatsCharts
            stats={stats}
            gamesById={gamesById}
            onSelectGame={handleNavigateToGame}
          />
        )}
        </>
        )}

        <form className="stats-backfill-form" onSubmit={(e) => void handleBackfillSubmit(e)}>
          <div className="stats-backfill-head">
            <CalendarPlus size={15} />
            <strong>按日期补录游玩记录</strong>
            <small>自动计入对应日期热力图与作品总时长</small>
          </div>
          <div className="stats-backfill-fields">
            <select
              aria-label="补录作品"
              value={backfillGameId}
              onChange={(e) => setBackfillGameId(e.target.value)}
              disabled={submitting || games.length === 0}
            >
              {games.length === 0 ? (
                <option value="">暂无作品</option>
              ) : (
                games.map((g) => (
                  <option key={g.id} value={g.id}>
                    {resolveDisplayTitle(g, displayTitlePreference)}
                  </option>
                ))
              )}
            </select>
            <input
              type="date"
              aria-label="游玩日期"
              value={backfillDate}
              onChange={(e) => setBackfillDate(e.target.value)}
              disabled={submitting}
            />
            <input
              type="number"
              aria-label="时长（分钟）"
              min={1}
              max={1440}
              value={backfillMinutes}
              onChange={(e) => setBackfillMinutes(e.target.value)}
              placeholder="分钟"
              disabled={submitting}
            />
            <input
              type="text"
              aria-label="备注"
              value={backfillNote}
              onChange={(e) => setBackfillNote(e.target.value)}
              placeholder="备注（可选）"
              disabled={submitting}
            />
            <button type="submit" className="play-button" disabled={submitting || games.length === 0}>
              {submitting ? "保存中…" : "补录记录"}
            </button>
          </div>
          {backfillError && (
            <p className="provider-blocked" role="alert" style={{ marginTop: 8 }}>
              {backfillError}
            </p>
          )}
        </form>
      </section>
    </div>
  );
}
