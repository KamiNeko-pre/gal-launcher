package app

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/launcher"
)

type RebindPreviewRow struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	OldPath   string `json:"oldPath"`
	NewPath   string `json:"newPath"`
	Reason    string `json:"reason"`
	UpdatedAt string `json:"updatedAt"`
	ISO       bool   `json:"iso"`
}
type RebindSelection struct {
	ID        string `json:"id"`
	OldPath   string `json:"oldPath"`
	UpdatedAt string `json:"updatedAt"`
	NewPath   string `json:"newPath"`
}

func rebindRoots(oldRoot, newRoot string) (string, string, error) {
	oldRoot, newRoot = strings.TrimSpace(oldRoot), strings.TrimSpace(newRoot)
	if !filepath.IsAbs(oldRoot) || !filepath.IsAbs(newRoot) {
		return "", "", fmt.Errorf("请输入旧目录的完整绝对路径，并选择新的游戏库目录")
	}
	oldRoot, newRoot = filepath.Clean(oldRoot), filepath.Clean(newRoot)
	if strings.EqualFold(oldRoot, newRoot) {
		return "", "", fmt.Errorf("新旧目录相同，不需要重绑")
	}
	st, err := os.Stat(newRoot)
	if err != nil || !st.IsDir() {
		return "", "", fmt.Errorf("无法访问新目录 %s，请确认磁盘已连接且目录可读", newRoot)
	}
	return oldRoot, newRoot, nil
}

func rebaseUnder(path, oldRoot, newRoot string) (string, bool) {
	if !filepath.IsAbs(path) {
		return "", false
	}
	rel, err := filepath.Rel(oldRoot, filepath.Clean(path))
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", false
	}
	return filepath.Join(newRoot, rel), true
}

func rebindPrimary(g domain.Game) (string, bool) {
	// Runtime mounts an ISO in preference to direct launch paths.
	if g.ISOPath != "" {
		return g.ISOPath, true
	}
	return g.ExecutablePath, false
}

func rebindOwnerKey(path, internal string, iso bool) string {
	if iso {
		return normalizedISOKey(path, internal)
	}
	return normalizedExecKey(path)
}

func rebindGameOwnerKeys(g domain.Game) []string {
	primary, iso := rebindPrimary(g)
	keys := make([]string, 0, 1+len(g.AlternateLaunchPaths))
	if k := rebindOwnerKey(primary, g.ISOInternalPath, iso); k != "" {
		keys = append(keys, k)
	}
	for _, a := range g.AlternateLaunchPaths {
		if k := normalizedExecKey(a); k != "" {
			keys = append(keys, k)
		}
	}
	return keys
}

func rebindOwners(games []domain.Game) map[string]map[string]bool {
	owners := map[string]map[string]bool{}
	for _, g := range games {
		for _, k := range rebindGameOwnerKeys(g) {
			if owners[k] == nil {
				owners[k] = map[string]bool{}
			}
			owners[k][g.ID] = true
		}
	}
	return owners
}

func rebindCheck(g domain.Game, target, newRoot string, owners map[string]map[string]bool) error {
	if g.CurrentSessionID != nil && *g.CurrentSessionID != "" {
		return fmt.Errorf("请先结束游戏的计时会话，再刷新预览")
	}
	if g.Archived {
		return fmt.Errorf("此作品已归档，请从详情页解除归档后再操作")
	}
	if _, ok := rebaseUnder(target, newRoot, newRoot); !ok {
		return fmt.Errorf("所选文件必须位于新目录内")
	}
	_, iso := rebindPrimary(g)
	if iso {
		if !strings.EqualFold(filepath.Ext(target), ".iso") {
			return fmt.Errorf("此条目需要选择 ISO 镜像")
		}
	} else if _, ok := launcher.IsSupportedLaunchExt(target); !ok {
		return fmt.Errorf("请选择 EXE、BAT、CMD 或 LNK 启动文件")
	}
	st, err := os.Stat(target)
	if err != nil {
		return fmt.Errorf("未找到或无法读取对应文件，请手动选择：%w", err)
	}
	if !st.Mode().IsRegular() {
		return fmt.Errorf("目标不是普通文件，请手动选择启动文件")
	}
	for owner := range owners[rebindOwnerKey(target, g.ISOInternalPath, iso)] {
		if owner != g.ID {
			return fmt.Errorf("目标已绑定其他作品，请核对后手动选择，不会覆盖")
		}
	}
	return nil
}

func (s *ImportService) PreviewRootRebind(oldRoot, newRoot string) ([]RebindPreviewRow, error) {
	oldRoot, newRoot, err := rebindRoots(oldRoot, newRoot)
	if err != nil {
		return nil, err
	}
	repo, repoErr := s.c.requireRepo()
	if repoErr != nil {
		return nil, repoErr
	}
	games, err := repo.ListGames(s.c.Context())
	if err != nil {
		return nil, err
	}
	rows := []RebindPreviewRow{}
	counts := map[string]int{}
	rowKeys := map[string]string{}
	_, nestedDestination := rebaseUnder(newRoot, oldRoot, oldRoot)
	owners := rebindOwners(games)
	for _, g := range games {
		old, iso := rebindPrimary(g)
		if _, alreadyUnderDestination := rebaseUnder(old, newRoot, newRoot); nestedDestination && alreadyUnderDestination {
			continue
		}
		target, ok := rebaseUnder(old, oldRoot, newRoot)
		if !ok {
			continue
		}
		row := RebindPreviewRow{ID: g.ID, Title: g.Title, OldPath: old, NewPath: target, ISO: iso, UpdatedAt: g.UpdatedAt}
		key := rebindOwnerKey(target, g.ISOInternalPath, iso)
		counts[key]++
		rowKeys[g.ID] = key
		if err := rebindCheck(g, target, newRoot, owners); err != nil {
			row.Reason = err.Error()
		}
		rows = append(rows, row)
	}
	for i := range rows {
		if rows[i].Reason == "" && counts[rowKeys[rows[i].ID]] > 1 {
			rows[i].Reason = "多部作品对应同一文件，请逐项手动确认"
		}
	}
	return rows, nil
}

func rebindPatch(g domain.Game, oldRoot, newRoot, target string) domain.GamePatch {
	primary, iso := rebindPrimary(g)
	// A manually selected renamed/moved entry may now reside in a different game subfolder.
	mapPath := func(p string) *string {
		if p == "" {
			return nil
		}
		if _, ok := rebaseUnder(p, oldRoot, newRoot); !ok {
			return nil
		}
		if v, ok := rebaseUnder(p, filepath.Dir(primary), filepath.Dir(target)); ok {
			return &v
		}
		if v, ok := rebaseUnder(p, oldRoot, newRoot); ok {
			return &v
		}
		return nil
	}
	paths := func(in []string) *[]string {
		var changed bool
		out := append([]string(nil), in...)
		for i, path := range in {
			if next := mapPath(path); next != nil {
				out[i] = *next
				changed = true
			}
		}
		if !changed {
			return nil
		}
		return &out
	}
	patch := domain.GamePatch{Mode: domain.PatchModeSystem, InstallPath: mapPath(g.InstallPath), WorkingDirectory: mapPath(g.WorkingDirectory),
		AlternateLaunchPaths: paths(g.AlternateLaunchPaths), SavePaths: paths(g.SavePaths),
		LaunchTargetPath: mapPath(g.LaunchTargetPath), LaunchTargetWorkingDir: mapPath(g.LaunchTargetWorkingDir)}
	if iso {
		patch.ISOPath = &target
	} else {
		patch.ExecutablePath = &target
	}
	return patch
}

func (s *ImportService) ApplyRootRebind(oldRoot, newRoot string, choices []RebindSelection) (ImportBatchResult, error) {
	result := ImportBatchResult{Games: []domain.Game{}, Failures: []ImportItemFailure{}}
	oldRoot, newRoot, err := rebindRoots(oldRoot, newRoot)
	if err != nil {
		return result, err
	}
	repo, repoErr := s.c.requireRepo()
	if repoErr != nil {
		return result, repoErr
	}
	games, err := repo.ListGames(s.c.Context())
	if err != nil {
		return result, err
	}
	owners := rebindOwners(games)
	byID := make(map[string]domain.Game, len(games))
	for _, g := range games {
		byID[g.ID] = g
	}
	requested := map[string]int{}
	for _, c := range choices {
		g, ok := byID[c.ID]
		if !ok {
			continue
		}
		_, iso := rebindPrimary(g)
		requested[rebindOwnerKey(c.NewPath, g.ISOInternalPath, iso)]++
	}
	for i, choice := range choices {
		target := filepath.Clean(strings.TrimSpace(choice.NewPath))
		g, ok := byID[choice.ID]
		primary, iso := rebindPrimary(g)
		key := rebindOwnerKey(target, g.ISOInternalPath, iso)
		_, under := rebaseUnder(primary, oldRoot, newRoot)
		var issue error
		switch {
		case !ok || !under || !strings.EqualFold(primary, choice.OldPath) || g.UpdatedAt != choice.UpdatedAt:
			issue = fmt.Errorf("条目自预览后已改变，请重新预览")
		case requested[key] > 1:
			issue = fmt.Errorf("多项选择指向同一文件，请分别指定目标或取消重复选择")
		default:
			issue = rebindCheck(g, target, newRoot, owners)
		}
		if issue == nil {
			patch := rebindPatch(g, oldRoot, newRoot, target)
			// Cached shortcut details belong to the previous file; never use them for a manual replacement.
			expected, _ := rebaseUnder(primary, oldRoot, newRoot)
			if !iso && (!strings.EqualFold(expected, target) || strings.EqualFold(filepath.Ext(target), ".lnk")) {
				picked := s.buildPickedLaunchFile(target)
				patch.LaunchFileType, patch.LaunchIconDataUrl = &picked.LaunchFileType, &picked.LaunchIconDataUrl
				patch.LaunchTargetPath, patch.LaunchTargetArguments, patch.LaunchTargetWorkingDir = &picked.LaunchTargetPath, &picked.LaunchTargetArguments, &picked.LaunchTargetWorkingDir
			}
			var updated domain.Game
			updated, issue = repo.PatchGameGuarded(s.c.Context(), g.ID, patch, func(current domain.Game) error {
				if !reflect.DeepEqual(current, g) {
					return fmt.Errorf("条目自上次读取后已改变，请刷新预览再确认")
				}
				return nil
			})
			if issue == nil {
				result.Games = append(result.Games, updated)
				for _, oldKey := range rebindGameOwnerKeys(g) {
					delete(owners[oldKey], g.ID)
					if len(owners[oldKey]) == 0 {
						delete(owners, oldKey)
					}
				}
				for _, newKey := range rebindGameOwnerKeys(updated) {
					if owners[newKey] == nil {
						owners[newKey] = map[string]bool{}
					}
					owners[newKey][updated.ID] = true
				}
				byID[updated.ID] = updated
			}
		}
		if issue != nil {
			result.Failures = append(result.Failures, ImportItemFailure{Index: i, Path: target, Reason: issue.Error()})
		}
	}
	return result, nil
}
