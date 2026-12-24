package db

import (
	"database/sql"
	_ "embed"
	"fmt"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite"
)

//go:embed schema.sql
var schemaSQL string

type Store struct {
	db *sql.DB
}

func Open(path string) (*Store, error) {
	if path != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, fmt.Errorf("create db dir: %w", err)
		}
	}

	dsn := path
	if path != ":memory:" {
		dsn = fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=foreign_keys(ON)&_pragma=busy_timeout(5000)", path)
	}

	sqldb, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}

	// Single connection eliminates SQLITE_BUSY write contention.
	sqldb.SetMaxOpenConns(1)
	sqldb.SetMaxIdleConns(1)

	if path == ":memory:" {
		if _, err := sqldb.Exec("PRAGMA foreign_keys = ON;"); err != nil {
			sqldb.Close()
			return nil, fmt.Errorf("enable foreign keys: %w", err)
		}
	}

	s := &Store{db: sqldb}
	if err := s.migrate(); err != nil {
		sqldb.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	return s, nil
}

func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) migrate() error {
	if _, err := s.db.Exec(schemaSQL); err != nil {
		return fmt.Errorf("exec schema: %w", err)
	}

	// Idempotent migrations for databases created by earlier versions.
	alterStmts := []string{
		`ALTER TABLE questions ADD COLUMN media_url TEXT`,
		`ALTER TABLE questions ADD COLUMN media_type TEXT`,
		`ALTER TABLE questions ADD COLUMN correct_answer TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE questions ADD COLUMN accepted_answers TEXT NOT NULL DEFAULT '[]'`,
		`ALTER TABLE questions ADD COLUMN show_media_on_play INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE teams ADD COLUMN avatar_url TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE answers ADD COLUMN ai_suggestion TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE answers ADD COLUMN ai_confidence REAL`,
		`ALTER TABLE answers ADD COLUMN ai_source TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE quiz_state ADD COLUMN quiz_started INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE quiz_state ADD COLUMN scoreboard_revealed_count INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE quiz_state ADD COLUMN active_round_id INTEGER`,
		`ALTER TABLE quiz_state ADD COLUMN progress_round_id INTEGER`,
		`ALTER TABLE quiz_state ADD COLUMN chat_visible INTEGER NOT NULL DEFAULT 1`,
	}
	for _, stmt := range alterStmts {
		_, _ = s.db.Exec(stmt)
	}

	if _, err := s.db.Exec(`
		INSERT OR IGNORE INTO quiz_state (id, active_question_id, active_round_id, progress_round_id, scoreboard_visible, scoreboard_revealed_count, quiz_started, chat_visible)
		VALUES (1, NULL, NULL, NULL, 0, 0, 0, 1)
	`); err != nil {
		return fmt.Errorf("init quiz_state: %w", err)
	}
	return nil
}
