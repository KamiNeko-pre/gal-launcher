package storage

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gal-launcher-v2/internal/domain"

	_ "modernc.org/sqlite"
)

// Repository provides ACID SQLite WAL persistence for the launcher library.
type Repository struct {
	db   *sql.DB
	path string
	mu   sync.Mutex
}

// Open opens (or creates) a SQLite WAL database at dbPath and runs pending migrations.
func Open(dbPath string) (*Repository, error) {
	if strings.TrimSpace(dbPath) == "" {
		return nil, domain.NewError(domain.ErrValidation, "数据库路径不能为空")
	}
	absPath, err := filepath.Abs(dbPath)
	if err != nil {
		return nil, domain.WrapError(domain.ErrIO, "path", "无法解析数据库路径", dbPath, err)
	}
	if err := os.MkdirAll(filepath.Dir(absPath), 0o755); err != nil {
		return nil, domain.WrapError(domain.ErrIO, "mkdir", "无法创建数据库目录", absPath, err)
	}

	// Use a single pooled connection so PRAGMAs (WAL, foreign_keys=ON, busy_timeout)
	// apply uniformly without file: URI escaping pitfalls on Windows drive/Unicode paths.
	existedNonEmpty := false
	if st, statErr := os.Stat(absPath); statErr == nil {
		existedNonEmpty = !st.IsDir() && st.Size() > 0
	} else if !os.IsNotExist(statErr) {
		return nil, domain.WrapError(domain.ErrIO, "stat", "无法检查书库，请确认文件可读后重试。", absPath, statErr)
	}
	if existedNonEmpty {
		// A writable SQLite connection may checkpoint a newer WAL on close
		// even when we only SELECT. Use mode=ro (not immutable: honor WAL).
		filename := filepath.ToSlash(absPath)
		if !strings.HasPrefix(filename, "/") {
			filename = "/" + filename
		}
		uri := &url.URL{Scheme: "file", Path: filename, RawQuery: "mode=ro"}
		probe, err := sql.Open("sqlite", uri.String())
		if err != nil {
			return nil, domain.WrapError(domain.ErrIO, "open-readonly", "无法以只读方式检查书库版本。", absPath, err)
		}
		err = checkSchemaCompatibility(probe, absPath)
		_ = probe.Close()
		if err != nil {
			return nil, err
		}
	}

	db, err := sql.Open("sqlite", absPath)
	if err != nil {
		return nil, domain.WrapError(domain.ErrIO, "open", "无法打开 SQLite 数据库", absPath, err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	// Check compatibility before enabling WAL or creating/upgrading any tables.
	if existedNonEmpty {
		if err := checkSchemaCompatibility(db, absPath); err != nil {
			_ = db.Close()
			return nil, err
		}
	}
	if err := applyPragmas(db); err != nil {
		_ = db.Close()
		return nil, domain.WrapError(domain.ErrLibraryCorrupt, "pragma", "配置 SQLite WAL 失败", absPath, err)
	}
	if existedNonEmpty {
		var check string
		if qErr := db.QueryRow(`PRAGMA quick_check(1);`).Scan(&check); qErr != nil || strings.ToLower(check) != "ok" {
			_ = db.Close()
			return nil, domain.WrapError(domain.ErrLibraryCorrupt, "corrupt", "游戏库数据库文件已损坏", absPath, qErr)
		}
	}
	if err := runMigrations(db); err != nil {
		_ = db.Close()
		return nil, domain.WrapError(domain.ErrLibraryCorrupt, "migration", "执行数据库迁移失败", absPath, err)
	}
	return &Repository{db: db, path: absPath}, nil
}

func applyPragmas(db *sql.DB) error {
	pragmas := []string{
		`PRAGMA journal_mode = WAL;`,
		`PRAGMA foreign_keys = ON;`,
		`PRAGMA busy_timeout = 5000;`,
		`PRAGMA synchronous = NORMAL;`,
	}
	for _, p := range pragmas {
		if _, err := db.Exec(p); err != nil {
			return err
		}
	}
	return nil
}

// Close closes the underlying SQLite connection.
func (r *Repository) Close() error {
	if r == nil || r.db == nil {
		return nil
	}
	return r.db.Close()
}

// Path returns the resolved SQLite database file path.
func (r *Repository) Path() string {
	return r.path
}

// DB exposes the underlying *sql.DB for advanced diagnostics in tests.
func (r *Repository) DB() *sql.DB {
	return r.db
}

func (r *Repository) withTx(ctx context.Context, fn func(*sql.Tx) error) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.WrapError(domain.ErrIO, "tx-begin", "开启数据库事务失败", r.path, err)
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	if err := tx.Commit(); err != nil {
		return domain.WrapError(domain.ErrIO, "tx-commit", "提交数据库事务失败", r.path, err)
	}
	return nil
}

func newUUID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("id-%d", time.Now().UnixNano())
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%s-%s-%s-%s-%s",
		hex.EncodeToString(b[0:4]),
		hex.EncodeToString(b[4:6]),
		hex.EncodeToString(b[6:8]),
		hex.EncodeToString(b[8:10]),
		hex.EncodeToString(b[10:16]),
	)
}

func nowISO(t time.Time) string {
	if t.IsZero() {
		t = time.Now().UTC()
	}
	return t.UTC().Format(time.RFC3339Nano)
}

func nullableStr(s *string) any {
	if s == nil {
		return nil
	}
	return *s
}

func nullableFloat(f *float64) any {
	if f == nil {
		return nil
	}
	return *f
}

func nullableInt64(v *int64) any {
	if v == nil {
		return nil
	}
	return *v
}

func upsertGameTx(tx *sql.Tx, g domain.Game) error {
	if err := g.Validate(); err != nil {
		return err
	}
	if g.Status == "" {
		g.Status = domain.StatusNotStarted
	}
	if g.Tags == nil {
		g.Tags = []string{}
	}

	// Sessions and bookshelf links are stored in normalized tables to maintain
	// relational integrity while payload_json stores the full game document.
	stored := g
	stored.Sessions = nil
	stored.BookshelfIDs = nil
	payload, err := json.Marshal(stored)
	if err != nil {
		return domain.WrapError(domain.ErrValidation, "marshal", "序列化游戏记录失败", "", err)
	}

	_, err = tx.Exec(`
		INSERT INTO games (
			id, title, original_title, developer, release_date, status, rating, bgm_score,
			play_count, total_play_seconds, play_time_adjustment_seconds, play_time_adjustment_updated_at,
			last_played_at, created_at, updated_at, cover_path, background_path,
			install_path, executable_path, working_directory, payload_json,
			steam_app_id, steam_play_seconds, steam_synced_at, archived
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			title = excluded.title,
			original_title = excluded.original_title,
			developer = excluded.developer,
			release_date = excluded.release_date,
			status = excluded.status,
			rating = excluded.rating,
			bgm_score = excluded.bgm_score,
			play_count = excluded.play_count,
			total_play_seconds = excluded.total_play_seconds,
			play_time_adjustment_seconds = excluded.play_time_adjustment_seconds,
			play_time_adjustment_updated_at = excluded.play_time_adjustment_updated_at,
			last_played_at = excluded.last_played_at,
			created_at = excluded.created_at,
			updated_at = excluded.updated_at,
			cover_path = excluded.cover_path,
			background_path = excluded.background_path,
			install_path = excluded.install_path,
			executable_path = excluded.executable_path,
			working_directory = excluded.working_directory,
			steam_app_id = excluded.steam_app_id,
			steam_play_seconds = excluded.steam_play_seconds,
			steam_synced_at = excluded.steam_synced_at,
			archived = excluded.archived,
			payload_json = excluded.payload_json
	`,
		g.ID, g.Title, g.OriginalTitle, g.Developer, g.ReleaseDate, string(g.Status), g.Rating, nullableFloat(g.BgmScore),
		g.PlayCount, g.TotalPlaySeconds, nullableInt64(g.PlayTimeAdjustmentSeconds), nullableStr(g.PlayTimeAdjustmentUpdatedAt),
		nullableStr(g.LastPlayedAt), g.CreatedAt, g.UpdatedAt, g.CoverPath, g.BackgroundPath,
		g.InstallPath, g.ExecutablePath, g.WorkingDirectory, string(payload),
		g.SteamAppID, g.SteamPlaySeconds, g.SteamSyncedAt, g.Archived,
	)
	if err != nil {
		return domain.WrapError(domain.ErrIO, "upsert-game", "保存游戏记录失败", "", err)
	}

	if err := replaceGameBookshelvesTx(tx, g.ID, g.BookshelfIDs); err != nil {
		return err
	}
	if err := replacePlaySessionsTx(tx, g.ID, g.Sessions); err != nil {
		return err
	}
	return nil
}

func replaceGameBookshelvesTx(tx *sql.Tx, gameID string, shelfIDs []string) error {
	if _, err := tx.Exec(`DELETE FROM game_bookshelves WHERE game_id = ?`, gameID); err != nil {
		return domain.WrapError(domain.ErrIO, "clear-shelves", "更新游戏书架关联失败", "", err)
	}
	seen := make(map[string]struct{}, len(shelfIDs))
	pos := 0
	for _, shelfID := range shelfIDs {
		if shelfID == "" {
			continue
		}
		if _, dup := seen[shelfID]; dup {
			continue
		}
		var exists int
		if err := tx.QueryRow(`SELECT 1 FROM bookshelves WHERE id = ?`, shelfID).Scan(&exists); err != nil {
			if err == sql.ErrNoRows {
				return domain.NewError(domain.ErrNotFound, "找不到书架："+shelfID)
			}
			return domain.WrapError(domain.ErrIO, "check-shelf", "校验书架存在性失败", "", err)
		}
		seen[shelfID] = struct{}{}
		if _, err := tx.Exec(
			`INSERT INTO game_bookshelves (game_id, bookshelf_id, position) VALUES (?, ?, ?)`,
			gameID, shelfID, pos,
		); err != nil {
			return domain.WrapError(domain.ErrIO, "link-shelf", "写入游戏书架关联失败", "", err)
		}
		pos++
	}
	return nil
}

func replacePlaySessionsTx(tx *sql.Tx, gameID string, sessions []domain.PlaySession) error {
	if _, err := tx.Exec(`DELETE FROM play_sessions WHERE game_id = ?`, gameID); err != nil {
		return domain.WrapError(domain.ErrIO, "clear-sessions", "更新会话记录失败", "", err)
	}
	for _, s := range sessions {
		if strings.TrimSpace(s.SessionID) == "" {
			s.SessionID = newUUID()
		}
		if _, err := tx.Exec(
			`INSERT INTO play_sessions (session_id, game_id, started_at, ended_at, duration_seconds, note) VALUES (?, ?, ?, ?, ?, ?)`,
			s.SessionID, gameID, s.StartedAt, s.EndedAt, s.DurationSeconds, s.Note,
		); err != nil {
			return domain.WrapError(domain.ErrIO, "insert-session", "写入游玩会话失败", "", err)
		}
	}
	return nil
}
