import { useState } from "react";
import { Gamepad2 } from "lucide-react";
import { thumbMediaUrl } from "../../domain/mediaUrl";
import { isGameNsfw } from "../../domain/nsfw";
import { formatExactDuration, formatPlayTime } from "../../domain/playTime";
import type { Game, PlayStatsSummary } from "../../domain/types";

const MONTH_LABELS = ["1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11", "12"];

function hoursTick(seconds: number): string {
  if (!seconds) return "0h";
  const h = seconds / 3600;
  return h < 1 ? `${Math.max(1, Math.round(seconds / 60))}m` : `${h.toFixed(h < 10 ? 1 : 0)}h`;
}

export function PlayStatsCharts({
  stats,
  gamesById,
  onSelectGame
}: {
  stats: PlayStatsSummary;
  gamesById: Record<string, Game>;
  onSelectGame: (gameId: string) => void;
}) {
  const [hoveredMonth, setHoveredMonth] = useState<number | null>(null);
  const [hoveredHour, setHoveredHour] = useState<number | null>(null);
  const [brokenThumbs, setBrokenThumbs] = useState<Set<string>>(new Set());

  const monthly = stats.monthlySeconds?.length === 12 ? stats.monthlySeconds : new Array<number>(12).fill(0);
  const monthlySessions = stats.monthlySessions?.length === 12 ? stats.monthlySessions : null;
  const hourly = stats.hourlySeconds?.length === 24 ? stats.hourlySeconds : new Array<number>(24).fill(0);
  const hourlySessions = stats.hourlySessions?.length === 24 ? stats.hourlySessions : null;

  const maxMonthRaw = Math.max(0, ...monthly);
  const maxMonth = Math.max(1, maxMonthRaw);
  const maxHourRaw = Math.max(0, ...hourly);
  const maxHour = Math.max(1, maxHourRaw);
  const maxTopGame = Math.max(1, ...(stats.topGames || []).map((g) => g.seconds || 0));

  const hoveredMonthSecs = hoveredMonth !== null ? monthly[hoveredMonth] || 0 : 0;
  const hoveredMonthCount = hoveredMonth !== null && monthlySessions ? monthlySessions[hoveredMonth] || 0 : null;
  const hoveredHourSecs = hoveredHour !== null ? hourly[hoveredHour] || 0 : 0;
  const hoveredHourCount = hoveredHour !== null && hourlySessions ? hourlySessions[hoveredHour] || 0 : null;

  return (
    <div className="stats-charts-grid">
      <section className="stats-panel stats-chart-panel">
        <div className="stats-panel-head">
          <h4>月度趋势</h4>
          {hoveredMonth !== null ? (
            <div className="stats-chart-tooltip" role="tooltip">
              <strong>{hoveredMonth + 1} 月</strong>
              <span>{formatExactDuration(hoveredMonthSecs)}</span>
              {hoveredMonthCount !== null && <small>{hoveredMonthCount} 次游玩</small>}
            </div>
          ) : (
            <small className="stats-panel-sub">悬停任意月份列查看详情</small>
          )}
        </div>
        <svg
          viewBox="0 0 380 112"
          className="stats-svg-chart"
          role="img"
          aria-label="月度游玩趋势柱状图"
          onMouseLeave={() => setHoveredMonth(null)}
        >
          {[
            { y: 14, label: hoursTick(maxMonthRaw) },
            { y: 49, label: maxMonthRaw > 0 ? hoursTick(Math.round(maxMonthRaw / 2)) : "" },
            { y: 84, label: "0h" }
          ].map((line, i) => (
            <g key={i}>
              <line x1={32} y1={line.y} x2={374} y2={line.y} className="stats-grid-line" />
              {line.label && (
                <text x={28} y={line.y + 3} textAnchor="end" className="stats-axis-tick">
                  {line.label}
                </text>
              )}
            </g>
          ))}
          {monthly.map((secs, idx) => {
            const barH = secs > 0 ? Math.max(4, Math.round((secs / maxMonth) * 70)) : 2;
            const colWidth = 28;
            const colX = 36 + idx * 28;
            const barX = colX + 5;
            const barY = 84 - barH;
            const isHovered = hoveredMonth === idx;
            const sessLabel = monthlySessions ? ` · ${monthlySessions[idx] || 0} 次游玩` : "";
            return (
              <g
                key={idx}
                className={`stats-bar-col ${isHovered ? "is-hovered" : ""}`}
                onMouseEnter={() => setHoveredMonth(idx)}
                onMouseLeave={() => setHoveredMonth((cur) => (cur === idx ? null : cur))}
              >
                <title>{`${idx + 1}月：${formatExactDuration(secs)}${sessLabel}`}</title>
                <rect x={colX} y={0} width={colWidth} height={112} fill="transparent" />
                <rect
                  x={barX}
                  y={barY}
                  width={18}
                  height={barH}
                  rx={4}
                  className={`stats-bar ${secs > 0 ? "active" : ""} ${isHovered ? "is-hovered" : ""}`}
                />
                <text x={colX + colWidth / 2} y={102} textAnchor="middle" className={`stats-axis-label ${isHovered ? "is-hovered" : ""}`}>
                  {MONTH_LABELS[idx]}
                </text>
              </g>
            );
          })}
        </svg>
      </section>

      <section className="stats-panel stats-chart-panel">
        <div className="stats-panel-head">
          <h4>24 小时时段分布</h4>
          {hoveredHour !== null ? (
            <div className="stats-chart-tooltip" role="tooltip">
              <strong>{`${String(hoveredHour).padStart(2, "0")}:00–${String(hoveredHour).padStart(2, "0")}:59`}</strong>
              <span>{formatExactDuration(hoveredHourSecs)}</span>
              {hoveredHourCount !== null && <small>{hoveredHourCount} 次游玩</small>}
            </div>
          ) : (
            <small className="stats-panel-sub">悬停任意时段列查看分布</small>
          )}
        </div>
        <svg
          viewBox="0 0 380 112"
          className="stats-svg-chart"
          role="img"
          aria-label="24小时游玩时段柱状图"
          onMouseLeave={() => setHoveredHour(null)}
        >
          {[
            { y: 14, label: hoursTick(maxHourRaw) },
            { y: 49, label: maxHourRaw > 0 ? hoursTick(Math.round(maxHourRaw / 2)) : "" },
            { y: 84, label: "0h" }
          ].map((line, i) => (
            <g key={i}>
              <line x1={32} y1={line.y} x2={374} y2={line.y} className="stats-grid-line" />
              {line.label && (
                <text x={28} y={line.y + 3} textAnchor="end" className="stats-axis-tick">
                  {line.label}
                </text>
              )}
            </g>
          ))}
          {hourly.map((secs, hour) => {
            const barH = secs > 0 ? Math.max(4, Math.round((secs / maxHour) * 70)) : 2;
            const colWidth = 14.2;
            const colX = 34 + hour * colWidth;
            const barX = colX + 2.1;
            const barY = 84 - barH;
            const isHovered = hoveredHour === hour;
            const sessLabel = hourlySessions ? ` · ${hourlySessions[hour] || 0} 次游玩` : "";
            return (
              <g
                key={hour}
                className={`stats-bar-col ${isHovered ? "is-hovered" : ""}`}
                onMouseEnter={() => setHoveredHour(hour)}
                onMouseLeave={() => setHoveredHour((cur) => (cur === hour ? null : cur))}
              >
                <title>{`${String(hour).padStart(2, "0")}:00 时段：${formatExactDuration(secs)}${sessLabel}`}</title>
                <rect x={colX} y={0} width={colWidth} height={112} fill="transparent" />
                <rect
                  x={barX}
                  y={barY}
                  width={10}
                  height={barH}
                  rx={3}
                  className={`stats-bar ${secs > 0 ? "active" : ""} ${isHovered ? "is-hovered" : ""}`}
                />
                {(hour % 6 === 0 || hour === 23) && (
                  <text x={colX + colWidth / 2} y={102} textAnchor="middle" className={`stats-axis-label ${isHovered ? "is-hovered" : ""}`}>
                    {String(hour).padStart(2, "0")}
                  </text>
                )}
              </g>
            );
          })}
        </svg>
      </section>

      <section className="stats-panel">
        <div className="stats-panel-head">
          <h4>Top 作品榜</h4>
          <small className="stats-panel-sub">点击直达作品详情</small>
        </div>
        {stats.topGames.length > 0 ? (
          <ul className="stats-top-games">
            {stats.topGames.slice(0, 6).map((item, idx) => {
              const linkedGame = item.id ? gamesById[item.id] : undefined;
              const rawCover = item.coverPath || linkedGame?.coverPath || "";
              const thumbSrc = rawCover && !brokenThumbs.has(rawCover) ? thumbMediaUrl(rawCover) : "";
              const pct = Math.max(6, Math.round(((item.seconds || 0) / maxTopGame) * 100));
              const canOpen = Boolean(item.id && linkedGame);
              return (
                <li key={item.id || item.name} className={`stats-top-game-row rank-${idx + 1}`}>
                  <button
                    type="button"
                    className="stats-top-game-btn"
                    data-nsfw={isGameNsfw(linkedGame) ? "true" : undefined}
                    data-manual-nsfw={linkedGame?.nsfw === true ? "true" : undefined}
                    disabled={!canOpen}
                    onClick={() => {
                      if (item.id && canOpen) onSelectGame(item.id);
                    }}
                  >
                    <span className={`stats-rank-badge rank-${idx + 1}`}>{idx + 1}</span>
                    <span className="stats-top-thumb">
                      {thumbSrc ? (
                        <img
                          src={thumbSrc}
                          alt={`${item.name} 封面`}
                          loading="lazy"
                          onError={() => setBrokenThumbs((cur) => new Set(cur).add(rawCover))}
                        />
                      ) : (
                        <Gamepad2 size={15} aria-hidden="true" />
                      )}
                    </span>
                    <span className="stats-top-main">
                      <span className="stats-top-title-row">
                        <strong title={item.name}>{item.name}</strong>
                        <em>{formatPlayTime(item.seconds)}</em>
                      </span>
                      <span className="stats-top-progress">
                        <span style={{ width: `${pct}%` }} />
                      </span>
                      {typeof item.sessionCount === "number" && item.sessionCount > 0 && (
                        <small>{item.sessionCount} 次游玩</small>
                      )}
                    </span>
                  </button>
                </li>
              );
            })}
          </ul>
        ) : (
          <p className="sheet-hint">该年份暂无游玩记录</p>
        )}
      </section>

      <section className="stats-panel">
        <div className="stats-panel-head">
          <h4>Top 社团与题材</h4>
          <small className="stats-panel-sub">按年度时长累计</small>
        </div>
        <div className="stats-sublists">
          {stats.topDevelopers.slice(0, 5).map((dev) => (
            <span key={dev.name} className="stats-pill">
              {dev.name} · {formatPlayTime(dev.seconds)}
            </span>
          ))}
          {stats.topTags.slice(0, 8).map((tag) => (
            <span key={tag.name} className="stats-pill tag">
              #{tag.name} · {formatPlayTime(tag.seconds)}
            </span>
          ))}
          {stats.topDevelopers.length === 0 && stats.topTags.length === 0 && (
            <p className="sheet-hint">暂无社团与题材分布</p>
          )}
        </div>
      </section>
    </div>
  );
}
