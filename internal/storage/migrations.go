package storage

import (
	"database/sql"
	"fmt"

	"gal-launcher-v2/internal/domain"
)

type migration struct {
	version int
	name    string
	stmts   []string
}

var migrations = []migration{
	{
		version: 1,
		name:    "initial_schema",
		stmts: []string{
			`CREATE TABLE IF NOT EXISTS games (
				id TEXT PRIMARY KEY,
				title TEXT NOT NULL DEFAULT '',
				original_title TEXT NOT NULL DEFAULT '',
				developer TEXT NOT NULL DEFAULT '',
				release_date TEXT NOT NULL DEFAULT '',
				status TEXT NOT NULL DEFAULT '未开始',
				rating REAL NOT NULL DEFAULT 0,
				bgm_score REAL,
				play_count INTEGER NOT NULL DEFAULT 0,
				total_play_seconds INTEGER NOT NULL DEFAULT 0,
				play_time_adjustment_seconds INTEGER,
				play_time_adjustment_updated_at TEXT,
				last_played_at TEXT,
				created_at TEXT NOT NULL DEFAULT '',
				updated_at TEXT NOT NULL DEFAULT '',
				cover_path TEXT NOT NULL DEFAULT '',
				background_path TEXT NOT NULL DEFAULT '',
				install_path TEXT NOT NULL DEFAULT '',
				executable_path TEXT NOT NULL DEFAULT '',
				working_directory TEXT NOT NULL DEFAULT '',
				payload_json TEXT NOT NULL
			);`,
			`CREATE INDEX IF NOT EXISTS idx_games_title ON games(title);`,
			`CREATE INDEX IF NOT EXISTS idx_games_last_played ON games(last_played_at);`,
			`CREATE TABLE IF NOT EXISTS bookshelves (
				id TEXT PRIMARY KEY,
				name TEXT NOT NULL,
				created_at TEXT NOT NULL DEFAULT ''
			);`,
			`CREATE UNIQUE INDEX IF NOT EXISTS idx_bookshelves_name_ci ON bookshelves(LOWER(name));`,
			`CREATE TABLE IF NOT EXISTS game_bookshelves (
				game_id TEXT NOT NULL,
				bookshelf_id TEXT NOT NULL,
				position INTEGER NOT NULL DEFAULT 0,
				PRIMARY KEY (game_id, bookshelf_id),
				FOREIGN KEY (game_id) REFERENCES games(id) ON DELETE CASCADE,
				FOREIGN KEY (bookshelf_id) REFERENCES bookshelves(id) ON DELETE CASCADE
			);`,
			`CREATE TABLE IF NOT EXISTS play_sessions (
				session_id TEXT PRIMARY KEY,
				game_id TEXT NOT NULL,
				started_at TEXT NOT NULL,
				ended_at TEXT NOT NULL,
				duration_seconds INTEGER NOT NULL DEFAULT 0,
				FOREIGN KEY (game_id) REFERENCES games(id) ON DELETE CASCADE
			);`,
			`CREATE INDEX IF NOT EXISTS idx_play_sessions_game ON play_sessions(game_id, started_at);`,
			`CREATE TABLE IF NOT EXISTS collection_preferences (
				scope_key TEXT PRIMARY KEY,
				sort_mode TEXT NOT NULL DEFAULT 'lastPlayed',
				direction TEXT NOT NULL DEFAULT 'desc',
				game_order_json TEXT NOT NULL DEFAULT '[]'
			);`,
			`CREATE TABLE IF NOT EXISTS recently_removed (
				id TEXT PRIMARY KEY,
				removed_at TEXT NOT NULL,
				expires_at TEXT NOT NULL,
				position INTEGER,
				reason TEXT NOT NULL DEFAULT '',
				game_json TEXT NOT NULL
			);`,
			`CREATE TABLE IF NOT EXISTS metadata_queue_tasks (
				id TEXT PRIMARY KEY,
				game_id TEXT NOT NULL,
				status TEXT NOT NULL,
				result_json TEXT,
				error_json TEXT,
				created_at TEXT NOT NULL DEFAULT '',
				updated_at TEXT NOT NULL DEFAULT '',
				recovered_at TEXT NOT NULL DEFAULT '',
				sort_order INTEGER NOT NULL DEFAULT 0
			);`,
			`CREATE INDEX IF NOT EXISTS idx_metadata_queue_game ON metadata_queue_tasks(game_id);`,
			`CREATE TABLE IF NOT EXISTS app_settings (
				key TEXT PRIMARY KEY,
				value_json TEXT NOT NULL
			);`,
		},
	},
	{
		version: 2,
		name:    "play_session_journal",
		stmts: []string{
			`CREATE TABLE IF NOT EXISTS play_session_journal (
				session_id TEXT PRIMARY KEY,
				game_id TEXT NOT NULL,
				started_at TEXT NOT NULL,
				started_ms INTEGER NOT NULL DEFAULT 0,
				snapshot_seconds INTEGER NOT NULL DEFAULT 0
			);`,
			`CREATE INDEX IF NOT EXISTS idx_play_session_journal_game ON play_session_journal(game_id);`,
		},
	},
	{
		version: 3,
		name:    "steam_and_archive_columns",
		stmts: []string{
			`ALTER TABLE games ADD COLUMN steam_app_id INTEGER NOT NULL DEFAULT 0;`,
			`ALTER TABLE games ADD COLUMN steam_play_seconds INTEGER NOT NULL DEFAULT 0;`,
			`ALTER TABLE games ADD COLUMN steam_synced_at TEXT NOT NULL DEFAULT '';`,
			`ALTER TABLE games ADD COLUMN archived INTEGER NOT NULL DEFAULT 0;`,
			`CREATE INDEX IF NOT EXISTS idx_games_steam_app_id ON games(steam_app_id);`,
		},
	},
	{
		version: 4,
		name:    "play_sessions_note",
		stmts: []string{
			`ALTER TABLE play_sessions ADD COLUMN note TEXT NOT NULL DEFAULT '';`,
		},
	},
	{version: 5, name: "protected_provider_preferences"},
}

// checkSchemaCompatibility intentionally uses only SELECT: never try to repair an
// unknown schema. Bump schema_migrations also for incompatible payload changes.
func checkSchemaCompatibility(db *sql.DB, path string) error {
	var exists int
	if err := db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name='schema_migrations'").Scan(&exists); err != nil {
		return domain.WrapError(domain.ErrLibraryCorrupt, "schema-read", "无法读取书库版本", path, err)
	}
	if exists == 0 {
		return nil // pre-migration database
	}
	var version int
	if err := db.QueryRow("SELECT COALESCE(MAX(version), 0) FROM schema_migrations").Scan(&version); err != nil {
		return domain.WrapError(domain.ErrLibraryCorrupt, "schema-read", "无法读取书库版本", path, err)
	}
	max := migrations[len(migrations)-1].version
	if version > max {
		return &domain.DomainError{Code: domain.ErrFutureVersion, Kind: "newer-database", Version: version, Path: path,
			Message: fmt.Sprintf("书库格式版本为 %d，本程序最高支持 %d。已停止写入，请使用创建此书库的新版启动器打开，不要用旧备份覆盖。", version, max)}
	}
	return nil
}

func runMigrations(db *sql.DB) error {
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (
		version INTEGER PRIMARY KEY,
		name TEXT NOT NULL,
		applied_at TEXT NOT NULL
	);`); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}

	var currentVersion int
	if err := db.QueryRow(`SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&currentVersion); err != nil {
		return fmt.Errorf("query schema version: %w", err)
	}

	for _, m := range migrations {
		if m.version <= currentVersion {
			continue
		}
		tx, err := db.Begin()
		if err != nil {
			return fmt.Errorf("begin migration %d: %w", m.version, err)
		}
		for _, stmt := range m.stmts {
			if _, err := tx.Exec(stmt); err != nil {
				_ = tx.Rollback()
				return fmt.Errorf("exec migration %d (%s): %w", m.version, m.name, err)
			}
		}
		if _, err := tx.Exec(
			`INSERT INTO schema_migrations (version, name, applied_at) VALUES (?, ?, datetime('now'))`,
			m.version, m.name,
		); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("record migration %d: %w", m.version, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit migration %d: %w", m.version, err)
		}
	}
	return nil
}
