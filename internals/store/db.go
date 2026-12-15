package store

import (
	"context"
	"fmt"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib" // registers the "pgx" database/sql driver
	"github.com/jmoiron/sqlx"
)

// EmbeddingDims must match the embedding model (nomic-embed-text = 768).
// Changing model to one with a different size means a new column/migration.
const EmbeddingDims = 768

// schema is idempotent so it can run on every boot.
//
//	decks          one row per deck (built-in category, reddit AITA, or AI/generated)
//	questions      every question once, with its embedding
//	deck_questions which questions are in which deck, in order (many-to-many)
//	deck_requests  the semantic cache: a host's description -> the deck we made for it
var schema = fmt.Sprintf(`
SELECT pg_advisory_xact_lock(1020);

CREATE EXTENSION IF NOT EXISTS vector;

CREATE TABLE IF NOT EXISTS decks (
	pk         BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
	id         UUID UNIQUE NOT NULL DEFAULT gen_random_uuid(),
	slug       TEXT UNIQUE, -- stable key for seeded decks, NULL for generated ones
	name       TEXT NOT NULL,
	source     TEXT NOT NULL CHECK (source IN ('builtin', 'reddit', 'generated')),
	created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS questions (
	pk              BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
	id              TEXT UNIQUE NOT NULL DEFAULT gen_random_uuid()::text,
	text            TEXT NOT NULL,
	category        TEXT NOT NULL,
	question_type   TEXT NOT NULL,
	metadata        TEXT NOT NULL DEFAULT '',
	min_players     INT NOT NULL DEFAULT 2,
	rare            BOOLEAN NOT NULL DEFAULT false,
	embedding       vector(%[1]d),
	embedding_model TEXT,
	created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS deck_questions (
	deck_pk     BIGINT NOT NULL REFERENCES decks(pk) ON DELETE CASCADE,
	question_pk BIGINT NOT NULL REFERENCES questions(pk) ON DELETE CASCADE,
	position    INT NOT NULL,
	PRIMARY KEY (deck_pk, question_pk)
);

CREATE TABLE IF NOT EXISTS deck_requests (
	pk                    BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
	id                    UUID UNIQUE NOT NULL DEFAULT gen_random_uuid(),
	description           TEXT NOT NULL,
	question_types        TEXT[] NOT NULL, -- stored sorted so equality works
	level                 TEXT NOT NULL,
	description_embedding vector(%[1]d) NOT NULL,
	embedding_model       TEXT NOT NULL,
	deck_pk               BIGINT NOT NULL REFERENCES decks(pk) ON DELETE CASCADE,
	created_at            TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS deck_questions_question_idx ON deck_questions (question_pk);
CREATE INDEX IF NOT EXISTS questions_embedding_idx ON questions USING hnsw (embedding vector_cosine_ops);
CREATE INDEX IF NOT EXISTS deck_requests_embedding_idx ON deck_requests USING hnsw (description_embedding vector_cosine_ops);
`, EmbeddingDims)

func migrate(ctx context.Context, db *sqlx.DB) error {
	tx, err := db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	// no-op once Commit succeeds; releases the advisory lock and connection on failure
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, schema); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	return tx.Commit()
}

func NewDb(ctx context.Context, dsn string) (*sqlx.DB, error) {
	if dsn == "" {
		return nil, fmt.Errorf("DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	db, err := sqlx.ConnectContext(ctx, "pgx", dsn)
	if err != nil {
		return nil, fmt.Errorf("connect: %w", err)
	}
	db.SetMaxIdleConns(20)
	db.SetMaxOpenConns(20)

	if err := migrate(ctx, db); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}
