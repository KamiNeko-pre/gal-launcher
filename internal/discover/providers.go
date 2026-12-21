package discover

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/metadata"
)

const (
	defaultVNDBBaseURL    = "https://api.vndb.org"
	defaultPageSize       = 20
	vndbDiscoverFields    = "id,title,alttitle,titles.title,titles.latin,titles.lang,titles.main,description,image.url,released,developers.name,rating,votecount,languages,extlinks.url,extlinks.label,extlinks.name"
)

type vndbDiscoverRequest struct {
	Filters any    `json:"filters"`
	Fields  string `json:"fields"`
	Sort    string `json:"sort,omitempty"`
	Reverse bool   `json:"reverse,omitempty"`
	Results int    `json:"results"`
	Page    int    `json:"page"`
}

type vndbDiscoverVN struct {
	ID          string                   `json:"id"`
	Title       string                   `json:"title"`
	AltTitle    string                   `json:"alttitle"`
	Titles      []metadata.VNDBTitle     `json:"titles"`
	Description string                   `json:"description"`
	Image       *metadata.VNDBImage      `json:"image"`
	Released    string                   `json:"released"`
	Developers  []metadata.VNDBDeveloper `json:"developers"`
	Rating      float64                  `json:"rating"`
	VoteCount   int                      `json:"votecount"`
	Languages   []string                 `json:"languages"`
	ExtLinks    []metadata.VNDBExtLink   `json:"extlinks"`
}

type vndbDiscoverResponse struct {
	Results []vndbDiscoverVN `json:"results"`
	More    bool             `json:"more"`
}

func (s *Service) fetchVNDB(ctx context.Context, req FeedRequest) ([]Item, bool, error) {
	if s.Net == nil {
		return nil, false, domain.NewError(domain.ErrNetwork, "网络客户端未配置")
	}
	base := strings.TrimRight(strings.TrimSpace(s.VNDBBaseURL), "/")
	if base == "" {
		base = defaultVNDBBaseURL
	}

	today := s.now().UTC().Format("2006-01-02")
	var filters any
	var sortField string
	reverse := true

	langFilter := []any{"or", []string{"lang", "=", "zh-Hans"}, []string{"lang", "=", "zh-Hant"}}
	if req.Query != "" {
		if req.Mode == ModeChinese {
			filters = []any{"and", []string{"search", "=", req.Query}, langFilter}
		} else {
			filters = []string{"search", "=", req.Query}
		}
		sortField = "searchrank"
		reverse = false
		if req.Mode == ModeTop {
			sortField = "rating"
			reverse = true
		} else if req.Mode == ModeRecent {
			sortField = "released"
			reverse = true
		}
	} else {
		switch req.Mode {
		case ModeTop:
			filters = []any{"votecount", ">=", 10}
			sortField = "rating"
		case ModeChinese:
			filters = langFilter
			sortField = "rating"
		default: // recent
			filters = []any{"and", []string{"released", "<=", today}, []string{"released", ">=", "2000-01-01"}}
			sortField = "released"
		}
	}

	body := vndbDiscoverRequest{
		Filters: filters,
		Fields:  vndbDiscoverFields,
		Sort:    sortField,
		Reverse: reverse,
		Results: defaultPageSize,
		Page:    req.Page,
	}

	var resp vndbDiscoverResponse
	out := s.Net.RequestJSON(ctx, http.MethodPost, base+"/kana/vn", body, domain.NetRequestOptions{TimeoutMs: 8000}, &resp)
	if !out.OK() {
		return nil, false, domain.WrapError(domain.ErrNetwork, "discover-vndb", "VNDB 发现页加载失败", base, out.Err)
	}

	items := make([]Item, 0, len(resp.Results))
	for _, vn := range resp.Results {
		items = append(items, mapVNDBItem(vn))
	}
	return items, resp.More, nil
}

func mapVNDBItem(vn vndbDiscoverVN) Item {
	title, orig := pickVNDBTitles(vn)
	devs := make([]string, 0, len(vn.Developers))
	for _, d := range vn.Developers {
		if n := metadata.CleanText(d.Name); n != "" {
			devs = append(devs, n)
		}
	}
	hasZh := false
	for _, lang := range vn.Languages {
		l := strings.ToLower(strings.TrimSpace(lang))
		if l == "zh-hans" || l == "zh-hant" || l == "zh" {
			hasZh = true
			break
		}
	}
	officialURL := fmt.Sprintf("https://vndb.org/%s", url.PathEscape(vn.ID))
	links := []OfficialLink{{Label: "VNDB", URL: officialURL, Kind: "vndb"}}
	seenLink := map[string]bool{officialURL: true}
	for _, ext := range vn.ExtLinks {
		if safeURL, kind, ok := ClassifyOfficialURL(ext.URL); ok && (kind == "steam" || kind == "dlsite") {
			if !seenLink[safeURL] {
				seenLink[safeURL] = true
				label := "Steam"
				if kind == "dlsite" {
					label = "DLsite"
				}
				links = append(links, OfficialLink{Label: label, URL: safeURL, Kind: kind})
			}
		}
	}
	coverURL := ""
	if vn.Image != nil {
		coverURL = metadata.CleanText(vn.Image.URL)
	}
	return Item{
		Source:        SourceVNDB,
		SourceID:      vn.ID,
		Title:         title,
		OriginalTitle: orig,
		Developer:     strings.Join(devs, ", "),
		ReleaseDate:   metadata.CleanText(vn.Released),
		CoverURL:      coverURL,
		Description:   metadata.CleanText(metadata.StripMarkup(vn.Description)),
		Rating:        vn.Rating / 10.0,
		RatingCount:   vn.VoteCount,
		HasChinese:    hasZh,
		OfficialURL:   officialURL,
		OfficialLinks: links,
	}
}

func pickVNDBTitles(vn vndbDiscoverVN) (title, orig string) {
	var zhHans, zhHant, ja, en string
	for _, t := range vn.Titles {
		val := metadata.CleanText(t.Title)
		if val == "" {
			continue
		}
		switch strings.ToLower(t.Lang) {
		case "zh-hans", "zh":
			if zhHans == "" || t.Main {
				zhHans = val
			}
		case "zh-hant":
			if zhHant == "" || t.Main {
				zhHant = val
			}
		case "ja":
			if ja == "" || t.Main {
				ja = val
			}
		case "en":
			if en == "" || t.Main {
				en = val
			}
		}
	}
	orig = metadata.CleanText(vn.AltTitle)
	if orig == "" {
		orig = ja
	}
	if orig == "" {
		orig = metadata.CleanText(vn.Title)
	}
	for _, cand := range []string{zhHans, zhHant, metadata.CleanText(vn.Title), en, orig} {
		if cand != "" {
			title = cand
			break
		}
	}
	return title, orig
}

func (s *Service) fetchYmGal(ctx context.Context, req FeedRequest) ([]Item, bool, error) {
	if s.YmGal == nil || s.YmGal.Client == nil {
		return nil, false, domain.NewError(domain.ErrNetwork, "月幕 Galgame 客户端未配置")
	}

	tok, err := s.ymgalToken(ctx)
	if err != nil {
		return nil, false, err
	}

	base := strings.TrimRight(strings.TrimSpace(s.YmGal.BaseURL), "/")
	if base == "" {
		base = "https://www.ymgal.games"
	}

	type ymgalSearchResponse struct {
		Success bool   `json:"success"`
		Code    int    `json:"code"`
		Msg     string `json:"msg"`
		Data    struct {
			Result  []metadata.YmGalSearchItem `json:"result"`
			HasNext bool                       `json:"hasNext"`
			Total   int                        `json:"total"`
		} `json:"data"`
	}

	fetchPage := func(pageNum int) (ymgalSearchResponse, error) {
		params := url.Values{}
		params.Set("mode", "list")
		// YmGal /open/archive/search-game requires keyword parameter (may be empty)
		// and rejects unknown sort parameters with code 614.
		params.Set("keyword", req.Query)
		params.Set("pageNum", strconv.Itoa(pageNum))
		params.Set("pageSize", strconv.Itoa(defaultPageSize))
		if req.Mode == ModeChinese {
			params.Set("haveChinese", "true")
		}

		reqURL := fmt.Sprintf("%s/open/archive/search-game?%s", base, params.Encode())
		var resp ymgalSearchResponse
		out := s.YmGal.Client.RequestJSON(ctx, http.MethodGet, reqURL, nil, domain.NetRequestOptions{
			TimeoutMs: 10000,
			Headers: map[string]string{
				"Authorization": "Bearer " + tok,
				"Accept":        "application/json",
				"version":       "1",
			},
		}, &resp)
		if !out.OK() {
			return ymgalSearchResponse{}, domain.WrapError(domain.ErrNetwork, "discover-ymgal", "月幕 Galgame 发现页加载失败", base, out.Err)
		}
		if !resp.Success {
			msg := strings.TrimSpace(resp.Msg)
			if msg == "" {
				msg = fmt.Sprintf("YmGal API code %d", resp.Code)
			}
			return ymgalSearchResponse{}, domain.NewError(domain.ErrNetwork, "月幕 Galgame 发现页加载失败: "+msg)
		}
		return resp, nil
	}

	startPage := req.Page
	batches := 1
	if req.Mode == ModeChinese && req.Query == "" {
		// Scan 2 non-overlapping upstream pages per UI page so filtering by
		// haveChinese=true yields a well-populated grid without duplicates.
		startPage = (req.Page-1)*2 + 1
		batches = 2
	}

	type rawEntry struct {
		raw  metadata.YmGalSearchItem
		item Item
	}
	seenIDs := make(map[string]struct{})
	entries := make([]rawEntry, 0, defaultPageSize)
	hasMore := false

	for b := 0; b < batches; b++ {
		resp, err := fetchPage(startPage + b)
		if err != nil {
			if b > 0 && len(entries) > 0 {
				break
			}
			return nil, false, err
		}
		for _, r := range resp.Data.Result {
			mapped := mapYmGalItem(r)
			if req.Mode == ModeChinese && !mapped.HasChinese {
				continue
			}
			if _, dup := seenIDs[mapped.SourceID]; dup {
				continue
			}
			seenIDs[mapped.SourceID] = struct{}{}
			entries = append(entries, rawEntry{raw: r, item: mapped})
		}
		hasMore = resp.Data.HasNext || len(resp.Data.Result) >= defaultPageSize
		if !resp.Data.HasNext || len(resp.Data.Result) < defaultPageSize {
			hasMore = false
			break
		}
	}

	if req.Query == "" {
		today := s.now().UTC().Format("2006-01-02")
		switch req.Mode {
		case ModeTop:
			sort.SliceStable(entries, func(i, j int) bool {
				if entries[i].item.Rating != entries[j].item.Rating {
					return entries[i].item.Rating > entries[j].item.Rating
				}
				if entries[i].raw.Weights != entries[j].raw.Weights {
					return entries[i].raw.Weights > entries[j].raw.Weights
				}
				if entries[i].item.HasChinese != entries[j].item.HasChinese {
					return entries[i].item.HasChinese
				}
				return entries[i].raw.ReleaseDate > entries[j].raw.ReleaseDate
			})
		case ModeRecent:
			sort.SliceStable(entries, func(i, j int) bool {
				di := strings.TrimSpace(entries[i].item.ReleaseDate)
				dj := strings.TrimSpace(entries[j].item.ReleaseDate)
				ri := di != "" && di <= today
				rj := dj != "" && dj <= today
				if ri != rj {
					return ri
				}
				return di > dj
			})
		}
	}

	items := make([]Item, len(entries))
	for i, e := range entries {
		items[i] = e.item
	}
	return items, hasMore, nil
}

func (s *Service) ymgalToken(ctx context.Context) (string, error) {
	s.ymTokMu.Lock()
	if s.ymToken != "" && s.now().Before(s.ymTokenUntil) {
		tok := s.ymToken
		s.ymTokMu.Unlock()
		return tok, nil
	}
	s.ymTokMu.Unlock()

	base := strings.TrimRight(strings.TrimSpace(s.YmGal.BaseURL), "/")
	if base == "" {
		base = "https://www.ymgal.games"
	}
	cid := strings.TrimSpace(s.YmGal.ClientID)
	if cid == "" {
		cid = "ymgal"
	}
	csec := strings.TrimSpace(s.YmGal.ClientSecret)
	if csec == "" {
		csec = "luna0327"
	}
	tokURL := fmt.Sprintf("%s/oauth/token?grant_type=client_credentials&client_id=%s&client_secret=%s&scope=public",
		base, url.QueryEscape(cid), url.QueryEscape(csec))
	var resp struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	out := s.YmGal.Client.RequestJSON(ctx, http.MethodGet, tokURL, nil, domain.NetRequestOptions{TimeoutMs: 7000}, &resp)
	if !out.OK() || strings.TrimSpace(resp.AccessToken) == "" {
		return "", domain.WrapError(domain.ErrNetwork, "discover-ymgal-auth", "月幕 OAuth 鉴权失败", base, out.Err)
	}
	ttl := resp.ExpiresIn
	if ttl <= 120 {
		ttl = 1800
	} else {
		ttl -= 60
	}
	s.ymTokMu.Lock()
	s.ymToken = resp.AccessToken
	s.ymTokenUntil = s.now().Add(timeDurationSeconds(ttl))
	s.ymTokMu.Unlock()
	return resp.AccessToken, nil
}

func mapYmGalItem(r metadata.YmGalSearchItem) Item {
	idStr := strconv.FormatInt(r.ID, 10)
	title := strings.TrimSpace(r.ChineseName)
	if title == "" {
		title = strings.TrimSpace(r.Name)
	}
	hasZh := false
	if r.HaveChinese != nil {
		hasZh = *r.HaveChinese
	} else {
		hasZh = strings.TrimSpace(r.ChineseName) != ""
	}
	rating := 0.0
	if s := strings.TrimSpace(r.Score); s != "" && s != "0" {
		if v, err := strconv.ParseFloat(s, 64); err == nil && v > 0 {
			rating = v
		}
	}
	officialURL := fmt.Sprintf("https://www.ymgal.games/GA%s", idStr)
	return Item{
		Source:        SourceYmGal,
		SourceID:      idStr,
		Title:         title,
		OriginalTitle: strings.TrimSpace(r.Name),
		Developer:     strings.TrimSpace(r.OrgName),
		ReleaseDate:   strings.TrimSpace(r.ReleaseDate),
		CoverURL:      strings.TrimSpace(r.MainImg),
		Rating:        rating,
		HasChinese:    hasZh,
		OfficialURL:   officialURL,
		OfficialLinks: []OfficialLink{{Label: "月幕 Galgame", URL: officialURL, Kind: "ymgal"}},
	}
}

func (s *Service) fetchBangumi(ctx context.Context, req FeedRequest) ([]Item, bool, error) {
	if s.Bangumi == nil || s.Bangumi.Client == nil {
		return nil, false, domain.NewError(domain.ErrNetwork, "Bangumi 客户端未配置")
	}
	apiBase := strings.TrimRight(strings.TrimSpace(s.Bangumi.APIBaseURL), "/")
	if apiBase == "" {
		apiBase = "https://api.bgm.tv"
	}
	offset := (req.Page - 1) * defaultPageSize

	type bangumiSearchResp struct {
		Data  []metadata.BangumiSubject `json:"data"`
		Total int                       `json:"total"`
	}

	buildFilter := func(useMetaTag bool) map[string]any {
		filter := map[string]any{
			"type": []int{4},
			"nsfw": true,
		}
		if useMetaTag {
			filter["meta_tags"] = []string{"Galgame"}
		} else {
			filter["tag"] = []string{"Galgame"}
		}
		switch req.Mode {
		case ModeChinese:
			if useMetaTag {
				filter["tag"] = []string{"官中"}
			} else {
				filter["tag"] = []string{"Galgame", "官中"}
			}
		case ModeTop:
			if req.Query == "" {
				filter["rank"] = []string{">0"}
			}
		default: // recent
			if req.Query == "" {
				now := s.now().UTC()
				from := now.AddDate(-1, -6, 0).Format("2006-01-02")
				to := now.Format("2006-01-02")
				filter["air_date"] = []string{">=" + from, "<=" + to}
			}
		}
		return filter
	}

	sortOrder := "heat"
	if req.Query != "" {
		sortOrder = "match"
		if req.Mode == ModeTop {
			sortOrder = "rank"
		} else if req.Mode == ModeRecent {
			sortOrder = "heat"
		}
	} else if req.Mode == ModeTop {
		sortOrder = "rank"
	}

	runSearch := func(useMetaTag bool) (bangumiSearchResp, error) {
		body := map[string]any{
			"keyword": req.Query,
			"filter":  buildFilter(useMetaTag),
			"sort":    sortOrder,
		}
		var resp bangumiSearchResp
		reqURL := fmt.Sprintf("%s/v0/search/subjects?limit=%d&offset=%d", apiBase, defaultPageSize, offset)
		out := s.Bangumi.Client.RequestJSON(ctx, http.MethodPost, reqURL, body, domain.NetRequestOptions{TimeoutMs: 12000}, &resp)
		if !out.OK() {
			return bangumiSearchResp{}, domain.WrapError(domain.ErrNetwork, "discover-bangumi", "Bangumi 发现页加载失败", apiBase, out.Err)
		}
		return resp, nil
	}

	resp, err := runSearch(true)
	if err != nil {
		return nil, false, err
	}
	if req.Query != "" && len(resp.Data) == 0 {
		if fbResp, fbErr := runSearch(false); fbErr == nil && len(fbResp.Data) > 0 {
			resp = fbResp
		}
	}

	items := make([]Item, 0, len(resp.Data))
	for _, subj := range resp.Data {
		items = append(items, mapBangumiItem(subj, req.Mode == ModeChinese))
	}
	if req.Query == "" && req.Mode == ModeRecent {
		sort.SliceStable(items, func(i, j int) bool {
			di := strings.TrimSpace(items[i].ReleaseDate)
			dj := strings.TrimSpace(items[j].ReleaseDate)
			if di == "" {
				return false
			}
			if dj == "" {
				return true
			}
			return di > dj
		})
	}
	hasMore := len(items) >= defaultPageSize && (resp.Total == 0 || offset+len(items) < resp.Total)
	return items, hasMore, nil
}

func hasBangumiOfficialChinese(subj metadata.BangumiSubject) bool {
	for _, t := range subj.Tags {
		switch strings.ToLower(strings.TrimSpace(t.Name)) {
		case "官中", "官方中文", "官方汉化", "简中", "繁中":
			return true
		}
	}
	for _, mt := range subj.MetaTags {
		switch strings.ToLower(strings.TrimSpace(mt)) {
		case "官中", "官方中文", "官方汉化", "简中", "繁中":
			return true
		}
	}
	return false
}

func mapBangumiItem(subj metadata.BangumiSubject, chineseMode bool) Item {
	title := strings.TrimSpace(subj.NameCN)
	if title == "" {
		title = strings.TrimSpace(subj.Name)
	}
	cover := strings.TrimSpace(subj.Images.Large)
	if cover == "" {
		cover = strings.TrimSpace(subj.Images.Common)
	}
	dev := extractBangumiDeveloper(subj.Infobox)
	officialURL := fmt.Sprintf("https://bgm.tv/subject/%d", subj.ID)
	return Item{
		Source:        SourceBangumi,
		SourceID:      strconv.Itoa(subj.ID),
		Title:         title,
		OriginalTitle: strings.TrimSpace(subj.Name),
		Developer:     dev,
		ReleaseDate:   strings.TrimSpace(subj.Date),
		CoverURL:      cover,
		Description:   metadata.CleanText(metadata.StripMarkup(subj.Summary)),
		Rating:        subj.Rating.Score,
		RatingCount:   subj.Rating.Total,
		HasChinese:    chineseMode || hasBangumiOfficialChinese(subj),
		OfficialURL:   officialURL,
		OfficialLinks: []OfficialLink{{Label: "Bangumi", URL: officialURL, Kind: "bangumi"}},
	}
}

var (
	bangumiExactDeveloperKeys = []string{
		"开发", "开发商", "游戏开发", "游戏开发商", "开发公司", "开发团队",
		"发行", "发行商", "游戏发行",
		"制作", "制作公司", "制作社团", "社团", "品牌",
	}
	bangumiNonDeveloperLabelHints = []string{
		"日期", "时间", "发售", "动画", "平台", "版本", "售价", "价格",
		"音乐", "原画", "剧本", "声优", "引擎", "官网", "网站", "链接",
	}
)

func extractBangumiDeveloper(box []metadata.BangumiInfoboxItem) string {
	readValue := func(val any) string {
		if s, ok := val.(string); ok && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
		if arr, ok := val.([]any); ok {
			var parts []string
			for _, el := range arr {
				if m, ok := el.(map[string]any); ok {
					if v, ok := m["v"].(string); ok && strings.TrimSpace(v) != "" {
						parts = append(parts, strings.TrimSpace(v))
					}
				}
			}
			if len(parts) > 0 {
				return strings.Join(parts, ", ")
			}
		}
		return ""
	}

	itemLabel := func(item metadata.BangumiInfoboxItem) string {
		label := strings.TrimSpace(item.Key)
		if label == "" {
			label = strings.TrimSpace(item.Name)
		}
		return label
	}

	// Pass 1: exact canonical key match so "发行日期" or "动画制作" never masquerades as developer.
	for _, k := range bangumiExactDeveloperKeys {
		for _, item := range box {
			if itemLabel(item) == k {
				if val := readValue(item.Value); val != "" {
					return val
				}
			}
		}
	}

	// Pass 2: fallback substring match while explicitly excluding date/time/non-studio keys.
	for _, k := range []string{"开发", "发行", "制作"} {
		for _, item := range box {
			label := itemLabel(item)
			if label == "" || !strings.Contains(label, k) {
				continue
			}
			skip := false
			for _, bad := range bangumiNonDeveloperLabelHints {
				if strings.Contains(label, bad) {
					skip = true
					break
				}
			}
			if skip {
				continue
			}
			if val := readValue(item.Value); val != "" {
				return val
			}
		}
	}
	return ""
}
