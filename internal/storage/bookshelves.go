package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	"gal-launcher-v2/internal/domain"
)

// ListBookshelves returns all bookshelves ordered by creation order.
func (r *Repository) ListBookshelves(ctx context.Context) ([]domain.Bookshelf, error) {
	var shelves []domain.Bookshelf
	err := r.withTx(ctx, func(tx *sql.Tx) error {
		var err error
		shelves, err = listBookshelvesTx(tx)
		return err
	})
	return shelves, err
}

func listBookshelvesTx(tx *sql.Tx) ([]domain.Bookshelf, error) {
	rows, err := tx.Query(`SELECT id, name, created_at FROM bookshelves ORDER BY rowid ASC`)
	if err != nil {
		return nil, domain.WrapError(domain.ErrIO, "list-shelves", "读取书架列表失败", "", err)
	}
	defer rows.Close()
	out := make([]domain.Bookshelf, 0)
	for rows.Next() {
		var s domain.Bookshelf
		if err := rows.Scan(&s.ID, &s.Name, &s.CreatedAt); err != nil {
			return nil, domain.WrapError(domain.ErrIO, "scan-shelf", "读取书架失败", "", err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	orderRaw, ok, err := getSettingTx(tx, settingKeyBookshelfOrder)
	if err != nil || !ok {
		return out, err
	}
	var orderedIDs []string
	if err := json.Unmarshal([]byte(orderRaw), &orderedIDs); err != nil {
		return out, nil
	}
	rank := make(map[string]int, len(orderedIDs))
	for i, id := range orderedIDs {
		rank[id] = i
	}
	byID := make(map[string]domain.Bookshelf, len(out))
	for _, s := range out {
		byID[s.ID] = s
	}
	sorted := make([]domain.Bookshelf, 0, len(out))
	for _, id := range orderedIDs {
		if s, exists := byID[id]; exists {
			sorted = append(sorted, s)
			delete(byID, id)
		}
	}
	for _, s := range out {
		if _, remaining := byID[s.ID]; remaining {
			sorted = append(sorted, s)
		}
	}
	return sorted, nil
}

// ReorderBookshelves persists custom bookshelf display order.
func (r *Repository) ReorderBookshelves(ctx context.Context, orderedIDs []string) ([]domain.Bookshelf, error) {
	var out []domain.Bookshelf
	err := r.withTx(ctx, func(tx *sql.Tx) error {
		seen := make(map[string]struct{}, len(orderedIDs))
		clean := make([]string, 0, len(orderedIDs))
		for _, id := range orderedIDs {
			id = strings.TrimSpace(id)
			if id == "" {
				continue
			}
			if _, dup := seen[id]; dup {
				continue
			}
			seen[id] = struct{}{}
			clean = append(clean, id)
		}
		if err := setSettingTx(tx, settingKeyBookshelfOrder, clean); err != nil {
			return err
		}
		var err error
		out, err = listBookshelvesTx(tx)
		return err
	})
	return out, err
}

// CreateBookshelf creates a new uniquely named bookshelf.
func (r *Repository) CreateBookshelf(ctx context.Context, inputName string, now time.Time) (domain.Bookshelf, error) {
	name, err := domain.ValidateBookshelfName(inputName)
	if err != nil {
		return domain.Bookshelf{}, err
	}
	var created domain.Bookshelf
	err = r.withTx(ctx, func(tx *sql.Tx) error {
		var exists int
		err := tx.QueryRow(`SELECT 1 FROM bookshelves WHERE LOWER(name) = LOWER(?)`, name).Scan(&exists)
		if err == nil {
			return domain.NewError(domain.ErrConflict, "已有同名书架")
		}
		if err != sql.ErrNoRows {
			return domain.WrapError(domain.ErrIO, "check-shelf-name", "校验书架名称失败", "", err)
		}
		shelf := domain.Bookshelf{
			ID:        newUUID(),
			Name:      name,
			CreatedAt: nowISO(now),
		}
		if _, err := tx.Exec(
			`INSERT INTO bookshelves (id, name, created_at) VALUES (?, ?, ?)`,
			shelf.ID, shelf.Name, shelf.CreatedAt,
		); err != nil {
			return domain.WrapError(domain.ErrIO, "create-shelf", "创建书架失败", "", err)
		}
		created = shelf
		return nil
	})
	return created, err
}

// RenameBookshelf renames an existing bookshelf while checking case-insensitive uniqueness.
func (r *Repository) RenameBookshelf(ctx context.Context, bookshelfID, inputName string) (domain.Bookshelf, error) {
	name, err := domain.ValidateBookshelfName(inputName)
	if err != nil {
		return domain.Bookshelf{}, err
	}
	var updated domain.Bookshelf
	err = r.withTx(ctx, func(tx *sql.Tx) error {
		var createdAt string
		err := tx.QueryRow(`SELECT created_at FROM bookshelves WHERE id = ?`, bookshelfID).Scan(&createdAt)
		if err == sql.ErrNoRows {
			return domain.NewError(domain.ErrNotFound, "找不到书架")
		}
		if err != nil {
			return domain.WrapError(domain.ErrIO, "find-shelf", "查询书架失败", "", err)
		}

		var conflict int
		err = tx.QueryRow(`SELECT 1 FROM bookshelves WHERE LOWER(name) = LOWER(?) AND id != ?`, name, bookshelfID).Scan(&conflict)
		if err == nil {
			return domain.NewError(domain.ErrConflict, "已有同名书架")
		}
		if err != sql.ErrNoRows {
			return domain.WrapError(domain.ErrIO, "check-shelf-conflict", "校验书架名称失败", "", err)
		}

		if _, err := tx.Exec(`UPDATE bookshelves SET name = ? WHERE id = ?`, name, bookshelfID); err != nil {
			return domain.WrapError(domain.ErrIO, "rename-shelf", "重命名书架失败", "", err)
		}
		updated = domain.Bookshelf{ID: bookshelfID, Name: name, CreatedAt: createdAt}
		return nil
	})
	return updated, err
}

// DeleteBookshelf removes a bookshelf, its game associations (via ON DELETE CASCADE),
// and its collection preference entry.
func (r *Repository) DeleteBookshelf(ctx context.Context, bookshelfID string) (domain.Bookshelf, error) {
	var removed domain.Bookshelf
	err := r.withTx(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRow(`SELECT id, name, created_at FROM bookshelves WHERE id = ?`, bookshelfID).
			Scan(&removed.ID, &removed.Name, &removed.CreatedAt)
		if err == sql.ErrNoRows {
			return domain.NewError(domain.ErrNotFound, "找不到书架")
		}
		if err != nil {
			return domain.WrapError(domain.ErrIO, "find-shelf", "查询书架失败", "", err)
		}
		if _, err := tx.Exec(`DELETE FROM bookshelves WHERE id = ?`, bookshelfID); err != nil {
			return domain.WrapError(domain.ErrIO, "delete-shelf", "删除书架失败", "", err)
		}
		scopeKey := domain.CollectionKey("shelf", bookshelfID)
		if _, err := tx.Exec(`DELETE FROM collection_preferences WHERE scope_key = ?`, scopeKey); err != nil {
			return domain.WrapError(domain.ErrIO, "delete-shelf-pref", "清理书架排序偏好失败", "", err)
		}
		return nil
	})
	return removed, err
}

// SetGameBookshelves updates the bookshelf memberships of a single game atomically.
func (r *Repository) SetGameBookshelves(ctx context.Context, gameID string, bookshelfIDs []string) (domain.Game, error) {
	var updated domain.Game
	err := r.withTx(ctx, func(tx *sql.Tx) error {
		var exists int
		err := tx.QueryRow(`SELECT 1 FROM games WHERE id = ?`, gameID).Scan(&exists)
		if err == sql.ErrNoRows {
			return domain.NewError(domain.ErrNotFound, "找不到游戏")
		}
		if err != nil {
			return domain.WrapError(domain.ErrIO, "check-game", "查询游戏失败", "", err)
		}
		if err := replaceGameBookshelvesTx(tx, gameID, bookshelfIDs); err != nil {
			return err
		}
		g, err := loadGameTx(tx, gameID)
		if err != nil {
			return err
		}
		updated = g
		return nil
	})
	return updated, err
}

// GetCollectionPreferences returns normalized preferences for all, unfiled, and existing shelves.
func (r *Repository) GetCollectionPreferences(ctx context.Context) (map[string]domain.CollectionPreference, error) {
	var prefs map[string]domain.CollectionPreference
	err := r.withTx(ctx, func(tx *sql.Tx) error {
		var err error
		prefs, err = loadCollectionPreferencesTx(tx)
		return err
	})
	return prefs, err
}

func loadCollectionPreferencesTx(tx *sql.Tx) (map[string]domain.CollectionPreference, error) {
	shelves, err := listBookshelvesTx(tx)
	if err != nil {
		return nil, err
	}
	rawPrefs := make(map[string]domain.CollectionPreference)
	rows, err := tx.Query(`SELECT scope_key, sort_mode, direction, game_order_json FROM collection_preferences`)
	if err != nil {
		return nil, domain.WrapError(domain.ErrIO, "read-prefs", "读取集合排序偏好失败", "", err)
	}
	defer rows.Close()
	for rows.Next() {
		var key, sortMode, direction, orderJSON string
		if err := rows.Scan(&key, &sortMode, &direction, &orderJSON); err != nil {
			return nil, domain.WrapError(domain.ErrIO, "scan-prefs", "解析集合排序偏好失败", "", err)
		}
		var order []string
		if err := json.Unmarshal([]byte(orderJSON), &order); err != nil {
			return nil, domain.WrapError(domain.ErrLibraryCorrupt, "unmarshal-order", "排序列表 JSON 已损坏", "", err)
		}
		rawPrefs[key] = domain.CollectionPreference{
			Sort:         domain.CollectionSort(sortMode),
			Direction:    domain.SortDirection(direction),
			GameOrderIDs: order,
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Build known membership sets per scope so stale IDs are filtered consistently.
	allIDs, unfiledIDs, wishlistIDs, byShelf, err := scopeMembershipTx(tx)
	if err != nil {
		return nil, err
	}

	out := make(map[string]domain.CollectionPreference, 3+len(shelves))
	out["all"] = domain.NormalizeCollectionPreference(rawPrefs["all"], allIDs)
	out["unfiled"] = domain.NormalizeCollectionPreference(rawPrefs["unfiled"], unfiledIDs)
	out["wishlist"] = domain.NormalizeCollectionPreference(rawPrefs["wishlist"], wishlistIDs)
	for _, s := range shelves {
		k := domain.CollectionKey("shelf", s.ID)
		known := byShelf[s.ID]
		if known == nil {
			known = map[string]struct{}{}
		}
		out[k] = domain.NormalizeCollectionPreference(rawPrefs[k], known)
	}
	return out, nil
}

func scopeMembershipTx(tx *sql.Tx) (allIDs, unfiledIDs, wishlistIDs map[string]struct{}, byShelf map[string]map[string]struct{}, err error) {
	allIDs = make(map[string]struct{})
	unfiledIDs = make(map[string]struct{})
	wishlistIDs = make(map[string]struct{})
	byShelf = make(map[string]map[string]struct{})

	rows, err := tx.Query(`SELECT id, status, executable_path, COALESCE(json_extract(payload_json, '$.isoPath'), '') FROM games`)
	if err != nil {
		return nil, nil, nil, nil, domain.WrapError(domain.ErrIO, "scope-games", "查询游戏集合失败", "", err)
	}
	for rows.Next() {
		var id, status, exePath, isoPath string
		if err := rows.Scan(&id, &status, &exePath, &isoPath); err != nil {
			_ = rows.Close()
			return nil, nil, nil, nil, err
		}
		allIDs[id] = struct{}{}
		unfiledIDs[id] = struct{}{}
		if domain.GameStatus(status) == domain.StatusWantToPlay && strings.TrimSpace(exePath) == "" && strings.TrimSpace(isoPath) == "" {
			wishlistIDs[id] = struct{}{}
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, nil, nil, nil, domain.WrapError(domain.ErrIO, "scope-games-iter", "读取游戏集合失败", "", err)
	}
	_ = rows.Close()

	linkRows, err := tx.Query(`SELECT game_id, bookshelf_id FROM game_bookshelves`)
	if err != nil {
		return nil, nil, nil, nil, domain.WrapError(domain.ErrIO, "scope-links", "查询书架归属失败", "", err)
	}
	defer linkRows.Close()
	for linkRows.Next() {
		var gid, sid string
		if err := linkRows.Scan(&gid, &sid); err != nil {
			return nil, nil, nil, nil, err
		}
		delete(unfiledIDs, gid)
		if byShelf[sid] == nil {
			byShelf[sid] = make(map[string]struct{})
		}
		byShelf[sid][gid] = struct{}{}
	}
	return allIDs, unfiledIDs, wishlistIDs, byShelf, linkRows.Err()
}

// SetCollectionPreference persists the sort, direction, and manual order for a single scope.
func (r *Repository) SetCollectionPreference(
	ctx context.Context,
	scope, bookshelfID string,
	pref domain.CollectionPreference,
) (domain.CollectionPreference, error) {
	key := domain.CollectionKey(scope, bookshelfID)
	var saved domain.CollectionPreference
	err := r.withTx(ctx, func(tx *sql.Tx) error {
		if strings.HasPrefix(key, "shelf:") {
			sid := strings.TrimPrefix(key, "shelf:")
			var exists int
			if err := tx.QueryRow(`SELECT 1 FROM bookshelves WHERE id = ?`, sid).Scan(&exists); err != nil {
				if err == sql.ErrNoRows {
					return domain.NewError(domain.ErrNotFound, "找不到书架")
				}
				return err
			}
		}
		allIDs, unfiledIDs, wishlistIDs, byShelf, err := scopeMembershipTx(tx)
		if err != nil {
			return err
		}
		var known map[string]struct{}
		switch {
		case key == "all":
			known = allIDs
		case key == "unfiled":
			known = unfiledIDs
		case key == "wishlist":
			known = wishlistIDs
		default:
			sid := strings.TrimPrefix(key, "shelf:")
			known = byShelf[sid]
			if known == nil {
				known = map[string]struct{}{}
			}
		}
		norm := domain.NormalizeCollectionPreference(pref, known)
		if err := saveCollectionPreferenceTx(tx, key, norm); err != nil {
			return err
		}
		saved = norm
		return nil
	})
	return saved, err
}

func saveCollectionPreferenceTx(tx *sql.Tx, key string, pref domain.CollectionPreference) error {
	orderBytes, err := json.Marshal(pref.GameOrderIDs)
	if err != nil {
		return domain.WrapError(domain.ErrValidation, "marshal-order", "序列化排序偏好失败", "", err)
	}
	_, err = tx.Exec(`
		INSERT INTO collection_preferences (scope_key, sort_mode, direction, game_order_json)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(scope_key) DO UPDATE SET
			sort_mode = excluded.sort_mode,
			direction = excluded.direction,
			game_order_json = excluded.game_order_json
	`, key, string(pref.Sort), string(pref.Direction), string(orderBytes))
	if err != nil {
		return domain.WrapError(domain.ErrIO, "save-pref", "保存排序偏好失败", "", err)
	}
	return nil
}
