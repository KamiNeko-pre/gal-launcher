package app

import (
	"sort"
	"strings"
	"time"

	"gal-launcher-v2/internal/domain"
)

// GetPlayStats aggregates play_sessions for the specified local calendar year.
// It strictly excludes playTimeAdjustmentSeconds and steamPlaySeconds from daily heatmaps
// and time charts so manual offsets or Steam syncs never create false single-day spikes.
func (s *SessionService) GetPlayStats(year int) (domain.PlayStatsSummary, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return domain.PlayStatsSummary{}, bErr
	}
	games, err := repo.ListGames(s.c.Context())
	if err != nil {
		return domain.PlayStatsSummary{}, err
	}

	nowLocal := time.Now().In(time.Local)
	if year <= 0 {
		year = nowLocal.Year()
	}

	yearSet := map[int]bool{
		nowLocal.Year(): true,
		year:            true,
	}
	statusCounts := make(map[string]int)
	daySeconds := make(map[string]int64)
	daySessions := make(map[string]int)
	type dayGameAgg struct {
		seconds  int64
		sessions int
	}
	dayGames := make(map[string]map[string]*dayGameAgg)
	gameSeconds := make(map[string]int64)
	gameSessions := make(map[string]int)
	devSeconds := make(map[string]int64)
	devGames := make(map[string]map[string]bool)
	tagSeconds := make(map[string]int64)
	tagGames := make(map[string]map[string]bool)

	summary := domain.PlayStatsSummary{
		Year:          year,
		PeakHour:      -1,
		StatusCounts:  statusCounts,
		TopGames:      []domain.PlayStatsTopItem{},
		TopDevelopers: []domain.PlayStatsTopItem{},
		TopTags:       []domain.PlayStatsTopItem{},
	}

	var startedSessionSeconds int64
	gameByID := make(map[string]domain.Game, len(games))
	for _, g := range games {
		gameByID[g.ID] = g
		statusKey := string(g.Status)
		if statusKey == "" {
			statusKey = string(domain.StatusNotStarted)
		}
		statusCounts[statusKey]++

		for _, sess := range g.Sessions {
			if sess.DurationSeconds <= 0 {
				continue
			}
			t, ok := parseSessionTimestamp(sess.StartedAt)
			if !ok {
				continue
			}
			var dur int64
			forStatsDays(sess, t, year, yearSet, func(at time.Time, sec int64, started, clockKnown bool) {
				key := at.Format("2006-01-02")
				if dayGames[key] == nil {
					dayGames[key] = make(map[string]*dayGameAgg)
				}
				agg := dayGames[key][g.ID]
				if agg == nil {
					agg = &dayGameAgg{}
					dayGames[key][g.ID] = agg
				}
				dur += sec
				daySeconds[key] += sec
				agg.seconds += sec
				month := int(at.Month()) - 1
				summary.MonthlySeconds[month] += sec
				if started {
					daySessions[key]++
					agg.sessions++
					summary.MonthlySessions[month]++
					summary.TotalSessions++
					gameSessions[g.ID]++
					startedSessionSeconds += sess.DurationSeconds
					if clockKnown {
						summary.HourlySessions[at.Hour()]++
					}
				}
				if clockKnown {
					distributeHourlySeconds(&summary.HourlySeconds, at, sec)
				}
			})
			if dur == 0 {
				continue
			}
			summary.TotalSeconds += dur
			gameSeconds[g.ID] += dur

			dev := strings.TrimSpace(g.Developer)
			if dev != "" {
				devSeconds[dev] += dur
				if devGames[dev] == nil {
					devGames[dev] = make(map[string]bool)
				}
				devGames[dev][g.ID] = true
			}
			for _, tag := range g.Tags {
				cleanTag := strings.TrimSpace(tag)
				if cleanTag == "" {
					continue
				}
				tagSeconds[cleanTag] += dur
				if tagGames[cleanTag] == nil {
					tagGames[cleanTag] = make(map[string]bool)
				}
				tagGames[cleanTag][g.ID] = true
			}
		}
	}

	availableYears := make([]int, 0, len(yearSet))
	for y := range yearSet {
		availableYears = append(availableYears, y)
	}
	sort.Sort(sort.Reverse(sort.IntSlice(availableYears)))
	summary.AvailableYears = availableYears

	// Build full calendar year heatmap so react-activity-calendar always renders Jan 1 .. Dec 31.
	startDate := time.Date(year, time.January, 1, 0, 0, 0, 0, time.Local)
	endDate := time.Date(year, time.December, 31, 0, 0, 0, 0, time.Local)
	heatmap := make([]domain.PlayStatsHeatmapDay, 0, 366)
	currentStreak := 0
	for d := startDate; !d.After(endDate); d = d.AddDate(0, 0, 1) {
		key := d.Format("2006-01-02")
		secs := daySeconds[key]
		sessCount := daySessions[key]
		if secs > 0 {
			summary.ActiveDays++
			currentStreak++
			if currentStreak > summary.LongestStreakDays {
				summary.LongestStreakDays = currentStreak
			}
		} else {
			currentStreak = 0
		}
		mins := int((secs + 59) / 60)
		var gamesForDay []domain.HeatmapDayGame
		if byGame := dayGames[key]; len(byGame) > 0 {
			gamesForDay = make([]domain.HeatmapDayGame, 0, len(byGame))
			for gid, agg := range byGame {
				g := gameByID[gid]
				title := strings.TrimSpace(g.Title)
				if title == "" {
					title = strings.TrimSpace(g.OriginalTitle)
				}
				if title == "" {
					title = gid
				}
				gamesForDay = append(gamesForDay, domain.HeatmapDayGame{
					GameID:   gid,
					Title:    title,
					Seconds:  agg.seconds,
					Sessions: agg.sessions,
				})
			}
			sort.Slice(gamesForDay, func(i, j int) bool {
				if gamesForDay[i].Seconds != gamesForDay[j].Seconds {
					return gamesForDay[i].Seconds > gamesForDay[j].Seconds
				}
				return strings.ToLower(gamesForDay[i].Title) < strings.ToLower(gamesForDay[j].Title)
			})
		}
		heatmap = append(heatmap, domain.PlayStatsHeatmapDay{
			Date:     key,
			Count:    mins,
			Level:    heatmapLevel(secs),
			Seconds:  secs,
			Sessions: sessCount,
			Games:    gamesForDay,
		})
	}
	summary.Heatmap = heatmap
	summary.TotalRecordedSeconds = summary.TotalSeconds
	if summary.TotalSessions > 0 {
		summary.AverageSessionSeconds = startedSessionSeconds / int64(summary.TotalSessions)
	}
	bestHourSecs := int64(0)
	bestHourSessions := 0
	for h := 0; h < 24; h++ {
		hs := summary.HourlySeconds[h]
		hc := summary.HourlySessions[h]
		if hs > bestHourSecs || (hs == bestHourSecs && hs > 0 && hc > bestHourSessions) {
			bestHourSecs = hs
			bestHourSessions = hc
			summary.PeakHour = h
		}
	}
	if summary.PeakHour == -1 && summary.TotalSessions > 0 {
		bestSess := 0
		for h := 0; h < 24; h++ {
			if summary.HourlySessions[h] > bestSess {
				bestSess = summary.HourlySessions[h]
				summary.PeakHour = h
			}
		}
	}

	for gid, secs := range gameSeconds {
		g := gameByID[gid]
		summary.TopGames = append(summary.TopGames, domain.PlayStatsTopItem{
			ID:           gid,
			Name:         g.Title,
			Seconds:      secs,
			SessionCount: gameSessions[gid],
			CoverPath:    g.CoverPath,
		})
	}
	sortTopItems(summary.TopGames, 10)
	if len(summary.TopGames) > 10 {
		summary.TopGames = summary.TopGames[:10]
	}

	for dev, secs := range devSeconds {
		summary.TopDevelopers = append(summary.TopDevelopers, domain.PlayStatsTopItem{
			Name:      dev,
			Seconds:   secs,
			GameCount: len(devGames[dev]),
		})
	}
	sortTopItems(summary.TopDevelopers, 10)
	if len(summary.TopDevelopers) > 10 {
		summary.TopDevelopers = summary.TopDevelopers[:10]
	}

	for tag, secs := range tagSeconds {
		summary.TopTags = append(summary.TopTags, domain.PlayStatsTopItem{
			Name:      tag,
			Seconds:   secs,
			GameCount: len(tagGames[tag]),
		})
	}
	sortTopItems(summary.TopTags, 10)
	if len(summary.TopTags) > 10 {
		summary.TopTags = summary.TopTags[:10]
	}

	return summary, nil
}

// AddManualPlaySession inserts a backfilled play session for req.Date (YYYY-MM-DD local)
// and atomically increments TotalPlaySeconds, PlayCount, and Sessions.
func (s *SessionService) AddManualPlaySession(req domain.AddManualSessionRequest) (domain.Game, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return domain.Game{}, bErr
	}
	if strings.TrimSpace(req.GameID) == "" {
		return domain.Game{}, domain.NewError(domain.ErrValidation, "请选择要补录的游戏")
	}
	if req.DurationMinutes <= 0 || req.DurationMinutes > 24*60*30 {
		return domain.Game{}, domain.NewError(domain.ErrValidation, "补录时长需在 1 分钟至 43200 分钟之间")
	}
	dateStr := strings.TrimSpace(req.Date)
	parsedDate, err := time.ParseInLocation("2006-01-02", dateStr, time.Local)
	if err != nil {
		return domain.Game{}, domain.NewError(domain.ErrValidation, "日期格式必须为 YYYY-MM-DD")
	}

	// Anchor at 12:00 local time so local-date aggregation always matches req.Date.
	startLocal := time.Date(parsedDate.Year(), parsedDate.Month(), parsedDate.Day(), 12, 0, 0, 0, time.Local)
	endLocal := startLocal.Add(time.Duration(req.DurationMinutes) * time.Minute)
	sess := domain.PlaySession{
		SessionID:       "manual-" + newUUID(),
		StartedAt:       startLocal.Format(time.RFC3339Nano),
		EndedAt:         endLocal.Format(time.RFC3339Nano),
		DurationSeconds: req.DurationMinutes * 60,
		Note:            strings.TrimSpace(req.Note),
	}
	return repo.AddManualPlaySession(s.c.Context(), req.GameID, sess)
}

func parseSessionTimestamp(raw string) (time.Time, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if t, err := time.Parse(layout, trimmed); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// forStatsDays allocates confirmed seconds to local dates. A continuation has
// time on both dates but only one launch. Date-only or interrupted records have
// no trustworthy time of day: keep their billed seconds on the recorded date.
func forStatsDays(sess domain.PlaySession, rawStart time.Time, year int, years map[int]bool, visit func(time.Time, int64, bool, bool)) {
	start := rawStart.In(time.Local).Truncate(time.Second)
	manual := strings.HasPrefix(sess.SessionID, "manual-")
	if manual {
		// The original offset preserves the day typed before a time-zone change.
		start = time.Date(rawStart.Year(), rawStart.Month(), rawStart.Day(), 12, 0, 0, 0, time.Local)
	}
	years[start.Year()] = true
	ended, hasEnd := parseSessionTimestamp(sess.EndedAt)
	wall := ended.Unix() - start.Unix()
	dur := sess.DurationSeconds
	// The timer rounds monotonic seconds, while RFC3339 stores wall time.
	// Frozen/unobserved gaps cannot be located retrospectively in that span.
	if manual || !hasEnd || wall < 0 || wall < dur-1 || wall-1 > dur {
		if start.Year() == year {
			visit(start, dur, true, false)
		}
		return
	}
	end := time.Unix(start.Unix()+dur, 0).In(time.Local)
	// End is exclusive: a session ending exactly at Jan 1 creates no new year.
	for y := start.Year()+1; y <= end.Add(-time.Second).Year(); y++ {
		years[y] = true
	}
	lo := time.Date(year, time.January, 1, 0, 0, 0, 0, time.Local)
	hi := lo.AddDate(1, 0, 0)
	cur := start
	if cur.Before(lo) {
		cur = lo
	}
	if end.After(hi) {
		end = hi
	}
	for cur.Before(end) {
		// A civil day need not have 24 hours (DST). On zones that skip
		// midnight time.Date can normalize back onto the preceding evening.
		next := time.Date(cur.Year(), cur.Month(), cur.Day()+1, 0, 0, 0, 0, time.Local)
		for !next.After(cur) || next.YearDay() == cur.YearDay() && next.Year() == cur.Year() {
			next = next.Add(time.Hour)
		}
		if next.After(end) {
			next = end
		}
		visit(cur, next.Unix()-cur.Unix(), cur.Equal(start), true)
		cur = next
	}
}

func distributeHourlySeconds(hourly *[24]int64, startLocal time.Time, dur int64) {
	if dur <= 0 {
		return
	}
	cur, rem := startLocal, dur
	for rem > 0 {
		h := cur.Hour()
		secsLeftInHour := int64(3600 - cur.Minute()*60 - cur.Second())
		// Some regions change offset mid-hour or repeat the same clock hour.
		if _, boundary := cur.ZoneBounds(); !boundary.IsZero() {
			if delta := boundary.Unix() - cur.Unix(); delta > 0 && delta < secsLeftInHour {
				secsLeftInHour = delta
			}
		}
		take := rem
		if take > secsLeftInHour {
			take = secsLeftInHour
		}
		hourly[h] += take
		rem -= take
		cur = cur.Add(time.Duration(take) * time.Second)
	}
}

func heatmapLevel(secs int64) int {
	switch {
	case secs <= 0:
		return 0
	case secs <= 30*60:
		return 1
	case secs <= 90*60:
		return 2
	case secs <= 240*60:
		return 3
	default:
		return 4
	}
}

func sortTopItems(items []domain.PlayStatsTopItem, _ int) {
	sort.Slice(items, func(i, j int) bool {
		if items[i].Seconds != items[j].Seconds {
			return items[i].Seconds > items[j].Seconds
		}
		return strings.ToLower(items[i].Name) < strings.ToLower(items[j].Name)
	})
}
