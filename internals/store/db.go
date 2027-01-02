package store

import (
	"context"

	"github.com/jmoiron/sqlx"
	_ "modernc.org/sqlite"
)

func NewDb(ctx context.Context) *sqlx.DB {
	db := sqlx.MustOpen("sqlite", "file:app.db?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)")

	db.MustExecContext(ctx, `
	CREATE TABLE IF NOT EXISTS processed_stories(
			pk INTEGER PRIMARY KEY,
			id TEXT UNIQUE NOT NULL,
			contents TEXT NOT NULL,
			title TEXT NOT NULL,
			contents_url TEXT NOT NULL,
			media_url TEXT NOT NULL,
			video_id TEXT NOT NULL,
			date_created TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		);
		CREATE INDEX IF NOT EXISTS idx_story_id ON processed_stories(id);
		CREATE TABLE IF NOT EXISTS cache (
			pk INTEGER PRIMARY KEY,
			video_id TEXT NOT NULL,
			request TEXT NOT NULL,
			response BLOB NOT NULL,
		);
		CREATE INDEX IF NOT EXISTS idx_cache_entry_id ON cache(video_id);
	`,
	)
	return db
}
