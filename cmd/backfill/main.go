// Command backfill is a one-off: it copies the existing JSON decks into Postgres
// and embeds every question. The server never runs this.
//
//	cd core && go run ./cmd/backfill
//
// It is safe to run again: decks and questions are upserted by slug/id, and
// only questions without an embedding (or with one from another model) are embedded.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/jmoiron/sqlx"
	"github.com/joho/godotenv"
	"github.com/pgvector/pgvector-go"
	"github.com/yomiAdenaike01/buzz-core/internals/config"
	"github.com/yomiAdenaike01/buzz-core/internals/question"
	serviceClients "github.com/yomiAdenaike01/buzz-core/internals/service-clients"
	"github.com/yomiAdenaike01/buzz-core/internals/store"
)

const batchSize = 32

type deckSeed struct {
	slug, name, source string
	questions          []question.Question
}

func main() {
	_, file, _, _ := runtime.Caller(0)
	coreDir := filepath.Join(filepath.Dir(file), "..", "..")
	if err := godotenv.Load(filepath.Join(coreDir, ".env")); err != nil {
		log.Println("no .env found, using OS env vars")
	}
	postsPath := flag.String("posts", filepath.Join(coreDir, "internals", "config", "posts.json"), "AITA questions file (skipped if missing)")
	flag.Parse()

	cfg := config.NewConfig()
	ctx := context.Background()

	db, err := store.NewDb(ctx, cfg.DATABASE_URL) // also creates the tables if needed
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	seeds, err := loadSeeds(*postsPath)
	if err != nil {
		log.Fatal(err)
	}
	for _, s := range seeds {
		if err := upsertDeck(ctx, db, s); err != nil {
			log.Fatal(err)
		}
		log.Printf("deck %-26s %3d questions", s.slug, len(s.questions))
	}

	n, err := embedMissing(ctx, db, serviceClients.NewEmbed(cfg.OLLAMA_URL, cfg.EMBED_MODEL))
	if err != nil {
		log.Fatalf("embedding stopped after %d questions: %v", n, err)
	}
	log.Printf("done, embedded %d questions", n)
}

func loadSeeds(postsPath string) ([]deckSeed, error) {
	byCat, err := store.LoadDeck()
	if err != nil {
		return nil, err
	}
	var seeds []deckSeed
	for category, qs := range byCat {
		seeds = append(seeds, deckSeed{"builtin-" + slugify(category), category, "builtin", qs})
	}

	data, err := os.ReadFile(postsPath)
	if os.IsNotExist(err) {
		log.Printf("no %s, skipping AITA deck", postsPath)
		return seeds, nil
	}
	if err != nil {
		return nil, err
	}
	aita, err := question.ParseList(data)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", postsPath, err)
	}
	return append(seeds, deckSeed{"reddit-aita", "AITA", "reddit", aita}), nil
}

// upsertDeck writes one deck and its questions in a single transaction.
// An edited question keeps its row but loses its embedding, so it's re-embedded.
func upsertDeck(ctx context.Context, db *sqlx.DB, s deckSeed) error {
	tx, err := db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var deckPk int64
	if err := tx.GetContext(ctx, &deckPk, `
		INSERT INTO decks (slug, name, source) VALUES ($1, $2, $3)
		ON CONFLICT (slug) DO UPDATE SET name = EXCLUDED.name
		RETURNING pk
	`, s.slug, s.name, s.source); err != nil {
		return fmt.Errorf("deck %s: %w", s.slug, err)
	}

	for i, q := range s.questions {
		var questionPk int64
		if err := tx.GetContext(ctx, &questionPk, `
			INSERT INTO questions (id, text, category, question_type, metadata, min_players, rare)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
			ON CONFLICT (id) DO UPDATE SET
				text          = EXCLUDED.text,
				category      = EXCLUDED.category,
				question_type = EXCLUDED.question_type,
				metadata      = EXCLUDED.metadata,
				min_players   = EXCLUDED.min_players,
				rare          = EXCLUDED.rare,
				embedding     = CASE WHEN questions.text = EXCLUDED.text THEN questions.embedding END
			RETURNING pk
		`, q.GetId(), q.GetText(), q.GetCategory(), string(q.GetQuestionType()),
			q.GetMetadata(), q.GetMinPlayers(), q.IsRare()); err != nil {
			return fmt.Errorf("question %s: %w", q.GetId(), err)
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO deck_questions (deck_pk, question_pk, position) VALUES ($1, $2, $3)
			ON CONFLICT (deck_pk, question_pk) DO UPDATE SET position = EXCLUDED.position
		`, deckPk, questionPk, i); err != nil {
			return fmt.Errorf("link %s: %w", q.GetId(), err)
		}
	}
	return tx.Commit()
}

// embedMissing embeds questions a batch at a time until none are left.
func embedMissing(ctx context.Context, db *sqlx.DB, e serviceClients.EmbedClient) (int, error) {
	total := 0
	for {
		var rows []struct {
			Pk   int64  `db:"pk"`
			Text string `db:"text"`
		}
		if err := db.SelectContext(ctx, &rows, `
			SELECT pk, text FROM questions
			WHERE embedding IS NULL OR embedding_model IS DISTINCT FROM $1
			ORDER BY pk LIMIT $2
		`, e.Model(), batchSize); err != nil {
			return total, err
		}
		if len(rows) == 0 {
			return total, nil
		}

		texts := make([]string, len(rows))
		for i, r := range rows {
			texts[i] = r.Text
		}
		vecs, err := e.EmbedDocuments(ctx, texts)
		if err != nil {
			return total, err
		}

		tx, err := db.BeginTxx(ctx, nil)
		if err != nil {
			return total, err
		}
		for i, r := range rows {
			if len(vecs[i]) != store.EmbeddingDims {
				tx.Rollback()
				return total, fmt.Errorf("model returned %d dims, column is %d", len(vecs[i]), store.EmbeddingDims)
			}
			if _, err := tx.ExecContext(ctx,
				`UPDATE questions SET embedding = $1, embedding_model = $2 WHERE pk = $3`,
				pgvector.NewVector(vecs[i]), e.Model(), r.Pk); err != nil {
				tx.Rollback()
				return total, err
			}
		}
		if err := tx.Commit(); err != nil {
			return total, err
		}
		total += len(rows)
		log.Printf("embedded %d", total)
	}
}

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

func slugify(s string) string {
	return strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(s), "-"), "-")
}
