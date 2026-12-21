package discover

import (
	"net/url"
	"strings"
)

const (
	SourceVNDB    = "vndb"
	SourceYmGal   = "ymgal"
	SourceBangumi = "bangumi"

	ModeRecent  = "recent"
	ModeTop     = "top"
	ModeChinese = "chinese"
)

// FeedRequest selects a compliant discovery source, ranking mode, optional search query, and page.
type FeedRequest struct {
	Source string `json:"source"` // vndb | ymgal | bangumi
	Mode   string `json:"mode"`   // recent | top | chinese
	Query  string `json:"query,omitempty"`
	Page   int    `json:"page,omitempty"`
}

// OfficialLink represents a verified official store or database page link.
type OfficialLink struct {
	Label string `json:"label"`
	URL   string `json:"url"`
	Kind  string `json:"kind,omitempty"`
}

// Item represents one normalized visual novel entry returned by a discovery feed.
type Item struct {
	Source          string         `json:"source"`
	SourceID        string         `json:"sourceId"`
	Title           string         `json:"title"`
	OriginalTitle   string         `json:"originalTitle,omitempty"`
	Developer       string         `json:"developer,omitempty"`
	ReleaseDate     string         `json:"releaseDate,omitempty"`
	CoverURL        string         `json:"coverUrl,omitempty"`
	Description     string         `json:"description,omitempty"`
	Rating          float64        `json:"rating,omitempty"`
	RatingCount     int            `json:"ratingCount,omitempty"`
	Tags            []string       `json:"tags,omitempty"`
	HasChinese      bool           `json:"hasChinese,omitempty"`
	OfficialURL     string         `json:"officialUrl"`
	OfficialLinks   []OfficialLink `json:"officialLinks,omitempty"`
	InLibraryGameID string         `json:"inLibraryGameId,omitempty"`
}

// FeedResult holds a paginated discovery response along with cache metadata.
type FeedResult struct {
	Source    string `json:"source"`
	Mode      string `json:"mode"`
	Query     string `json:"query,omitempty"`
	Page      int    `json:"page"`
	HasMore   bool   `json:"hasMore"`
	Cached    bool   `json:"cached"`
	FetchedAt string `json:"fetchedAt"`
	Items     []Item `json:"items"`
}

var allowedOfficialHosts = map[string]string{
	"vndb.org":              "vndb",
	"www.vndb.org":          "vndb",
	"ymgal.games":           "ymgal",
	"www.ymgal.games":       "ymgal",
	"bgm.tv":                "bangumi",
	"bangumi.tv":            "bangumi",
	"chii.in":               "bangumi",
	"store.steampowered.com": "steam",
	"dlsite.com":            "dlsite",
	"www.dlsite.com":        "dlsite",
}

// ClassifyOfficialURL verifies that rawURL is an http(s) URL belonging to an allowed
// official database or storefront domain. Unofficial or non-HTTP links are rejected.
func ClassifyOfficialURL(rawURL string) (string, string, bool) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return "", "", false
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", "", false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "https" && scheme != "http" {
		return "", "", false
	}
	host := strings.ToLower(u.Hostname())
	if kind, ok := allowedOfficialHosts[host]; ok {
		return u.String(), kind, true
	}
	return "", "", false
}
