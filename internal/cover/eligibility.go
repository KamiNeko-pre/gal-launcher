package cover

import (
	"bytes"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"
)

const (
	// MinCommunityTitleConfidence prevents unrelated community posts from
	// supplying off-target cover images.
	MinCommunityTitleConfidence = 0.58

	// Grounded landscape bounds:
	// - width >= 450 & height >= 210 accept Steam 460x215 headers & 616x353 capsules,
	//   YmGal 460x215 main visuals, and classic 800x600 / 960x540 / 1024x576 Galgame CGs
	//   while rejecting tiny icons/thumbnails (e.g. 400x200).
	// - ratio 1.15..3.6 accepts classic 4:3 (1.33), 16:9 (1.78), 460x215 (2.14), and
	//   Steam/SteamGridDB 1920x620 / 3840x1240 hero banners (3.097) while rejecting
	//   portrait box art & thin ribbons.
	minLandscapeWidth  = 450
	minLandscapeHeight = 210
	minLandscapeRatio  = 1.15
	maxLandscapeRatio  = 3.6
)

// IsReliableCommunityTitleMatch reports whether a community title similarity
// score meets the reliability threshold.
func IsReliableCommunityTitleMatch(score float64) bool {
	return !math.IsNaN(score) && !math.IsInf(score, 0) && score >= MinCommunityTitleConfidence
}

// IsLandscapeCoverDimensions checks whether image dimensions qualify as a
// widescreen hero/cover candidate.
func IsLandscapeCoverDimensions(width, height int) bool {
	if width < minLandscapeWidth || height < minLandscapeHeight {
		return false
	}
	ratio := float64(width) / float64(height)
	return ratio >= minLandscapeRatio && ratio <= maxLandscapeRatio
}

// DecodeImageDimensions reads width and height headers from PNG/JPEG/GIF/WebP/BMP bytes.
func DecodeImageDimensions(data []byte) (int, int, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return 0, 0, err
	}
	return cfg.Width, cfg.Height, nil
}

// FileImageDimensions opens filePath and decodes its image header dimensions.
func FileImageDimensions(filePath string) (int, int, error) {
	f, err := os.Open(filePath)
	if err != nil {
		return 0, 0, err
	}
	defer f.Close()
	cfg, _, err := image.DecodeConfig(f)
	if err != nil {
		return 0, 0, err
	}
	return cfg.Width, cfg.Height, nil
}

var (
	reGoodFileHint  = regexp.MustCompile(`(?i)mainvisual|keyvisual|visual|kv|hero|background|wallpaper|ogp|top|main|official`)
	reBadFileHint   = regexp.MustCompile(`(?i)cover|jacket|package|poster|icon|logo|button|thumb|thumbnail|caution|warning|readme|manual|sprite`)
	reCGFileHint    = regexp.MustCompile(`(?i)cg|ss|sample|event`)
	reURLHeroHint   = regexp.MustCompile(`(?i)keyvisual|mainvisual|main-visual|kv|mv|hero|mainimg|main_img|mainimage|topvisual|top_visual`)
	reURLSceneHint  = regexp.MustCompile(`(?i)background|wallpaper|visual|ogp|twitter|top|bg`)
	reURLResHint    = regexp.MustCompile(`1920|1600|1440|1366|1280|1080|720`)
	reURLBadHint    = regexp.MustCompile(`(?i)bnr|banner|logo|icon|button|btn|thumb|thumbnail|package|jacket|cover|poster`)
	reURLAdHint     = regexp.MustCompile(`(?i)(?:^|[/])ads?(?:[/]|$)|advert|sponsor`)
	reURLCharaHint  = regexp.MustCompile(`(?i)cg|sample|ss|screenshot|event|gallery|character|chara|face|stand|sprite`)
)

// ScoreCandidateDimensions scores an eligible landscape candidate image.
// Standard desktop ratios (16:9, 16:10, 4:3) outrank ultra-wide 3.1:1 banners so
// key visuals are chosen ahead of thin Steam header ribbons while keeping banners
// available as fallback candidates.
// Returns (0, false) if dimensions fail landscape eligibility.
func ScoreCandidateDimensions(width, height int, fileName string, sourceWeight float64) (float64, bool) {
	if !IsLandscapeCoverDimensions(width, height) {
		return 0, false
	}
	ratio := float64(width) / float64(height)
	megapixels := float64(width*height) / 1_000_000.0
	bonus := megapixels * 20
	if bonus > 45 {
		bonus = 45
	}
	score := sourceWeight + bonus
	switch {
	case ratio >= 1.45 && ratio <= 1.95:
		score += 90
	case (ratio >= 1.25 && ratio < 1.45) || (ratio > 1.95 && ratio <= 2.25):
		score += 64
	case ratio > 2.25:
		// Ultra-wide hero strips (e.g. 1920x620 / 3840x1240 = 3.097) stay eligible
		// as fallback candidates but must not outrank standard 16:9 / 4:3 artwork.
		score -= 30
	}
	if width >= 1280 {
		score += 20
	}
	if width >= 1920 {
		score += 12
	}
	if height >= 720 {
		score += 16
	}
	lower := strings.ToLower(filepath.Base(fileName))
	if reGoodFileHint.MatchString(lower) {
		score += 28
	}
	if reBadFileHint.MatchString(lower) {
		score -= 60
	}
	if reCGFileHint.MatchString(lower) {
		score -= 24
	}
	return score, true
}

// URLHintScore estimates image suitability as a hero/key-visual from its URL.
func URLHintScore(rawURL string) float64 {
	decoded, err := url.PathUnescape(rawURL)
	if err != nil {
		decoded = rawURL
	}
	lower := strings.ToLower(decoded)
	score := 0.0
	if reURLHeroHint.MatchString(lower) {
		score += 80
	}
	if reURLSceneHint.MatchString(lower) {
		score += 38
	}
	if reURLResHint.MatchString(lower) {
		score += 26
	}
	if reURLBadHint.MatchString(lower) {
		score -= 70
	}
	if reURLAdHint.MatchString(lower) {
		score -= 120
	}
	if reURLCharaHint.MatchString(lower) {
		score -= 48
	}
	return score
}
