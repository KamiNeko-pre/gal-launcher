package cover

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gal-launcher-v2/internal/domain"
)

// ExistingLocalCandidate returns the game's current background if it is a valid
// local landscape image.
func ExistingLocalCandidate(game domain.Game) *domain.CoverCandidate {
	if game.BackgroundPath == "" {
		return nil
	}
	w, h, err := FileImageDimensions(game.BackgroundPath)
	if err != nil {
		return nil
	}
	score, ok := ScoreCandidateDimensions(w, h, game.BackgroundPath, 120)
	if !ok {
		return nil
	}
	return &domain.CoverCandidate{
		ID:         candidateID("current-background", game.BackgroundPath),
		ProviderID: "local",
		Title:      filepath.Base(game.BackgroundPath),
		Source:     "当前横版图",
		Path:       game.BackgroundPath,
		Width:      w,
		Height:     h,
		Score:      score,
		Reason:     "已在主页中使用",
	}
}

// LocalDirectoryCandidates scans the game's install directory for eligible
// landscape hero images.
func LocalDirectoryCandidates(game domain.Game) []domain.CoverCandidate {
	root := game.InstallPath
	if root == "" && game.ExecutablePath != "" {
		root = filepath.Dir(game.ExecutablePath)
	}
	if root == "" {
		return nil
	}
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return nil
	}
	var cands []domain.CoverCandidate
	baseDepth := strings.Count(filepath.Clean(root), string(filepath.Separator))
	if err := filepath.WalkDir(root, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if d.IsDir() {
			if strings.Count(filepath.Clean(p), string(filepath.Separator))-baseDepth > 4 {
				return filepath.SkipDir
			}
			return nil
		}
		ext := strings.ToLower(filepath.Ext(p))
		if ext != ".png" && ext != ".jpg" && ext != ".jpeg" && ext != ".webp" && ext != ".bmp" {
			return nil
		}
		w, h, err := FileImageDimensions(p)
		if err != nil {
			return nil
		}
		score, ok := ScoreCandidateDimensions(w, h, p, 20)
		if !ok {
			return nil
		}
		cands = append(cands, domain.CoverCandidate{
			ID:         candidateID("local", p),
			ProviderID: "local",
			Title:      filepath.Base(p),
			Source:     "本地文件夹",
			Path:       p,
			Width:      w,
			Height:     h,
			Score:      score,
			Reason:     "来自游戏目录",
		})
		return nil
	}); err != nil {
		return nil
	}
	sort.SliceStable(cands, func(i, j int) bool { return cands[i].Score > cands[j].Score })
	if len(cands) > 12 {
		cands = cands[:12]
	}
	return cands
}
