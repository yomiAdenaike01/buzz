package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"github.com/jmoiron/sqlx"
	"github.com/pgvector/pgvector-go"
	"github.com/yomiAdenaike01/buzz-core/internals/config"
)

const DeckSourceGenerated = "generated"

type DeckStore struct {
	db *sqlx.DB
}

type questionRow struct {
	Pk           int64  `db:"pk"`
	Id           string `db:"id"`
	Text         string `db:"text"`
	Category     string `db:"category"`
	QuestionType string `db:"question_type"`
	Metadata     string `db:"metadata"`
	MinPlayers   int    `db:"min_players"`
	Rare         bool   `db:"rare"`
}

func (q questionRow) toQuestion() config.Question {
	return config.NewQuestion(config.QuestionInput{
		Id:           q.Id,
		Text:         q.Text,
		Category:     q.Category,
		QuestionType: config.QuestionType(q.QuestionType),
		Metadata:     q.Metadata,
		MinPlayers:   q.MinPlayers,
		Rare:         q.Rare,
	})
}

func toQuestions(rows []questionRow) []config.Question {
	out := make([]config.Question, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.toQuestion())
	}
	return out
}

const questionCols = `q.pk, q.id, q.text, q.category, q.question_type, q.metadata, q.min_players, q.rare`

// ---------- reads ----------

type Deck struct {
	Id        string            `json:"id"`
	Name      string            `json:"name"`
	Questions []config.Question `json:"questions"`
}

var ErrDeckNotFound = errors.New("deck not found")

func (d *DeckStore) GetDeck(ctx context.Context, deckId string) (Deck, error) {
	deck := Deck{Id: deckId}
	if err := d.db.GetContext(ctx, &deck.Name, `SELECT name FROM decks WHERE id::text = $1`, deckId); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return deck, ErrDeckNotFound
		}
		return deck, err
	}
	var rows []questionRow
	if err := d.db.SelectContext(ctx, &rows, `
		SELECT `+questionCols+`
		FROM decks d
		JOIN deck_questions dq ON dq.deck_pk = d.pk
		JOIN questions q ON q.pk = dq.question_pk
		WHERE d.id::text = $1
		ORDER BY dq.position
	`, deckId); err != nil {
		return deck, err
	}
	deck.Questions = toQuestions(rows)
	return deck, nil
}

// ---------- semantic cache ----------

type FindDeck struct {
	Embedding     []float32
	Model         string
	Level         string
	QuestionTypes []string
}

type DeckMatch struct {
	DeckId      string  `db:"deck_id"`
	Name        string  `db:"name"`
	Description string  `db:"description"`
	Similarity  float64 `db:"similarity"`
}

// FindClosestRequest returns the most similar previous request with exactly the
// same settings. The caller decides whether Similarity is close enough.
func (d *DeckStore) FindClosestRequest(ctx context.Context, in FindDeck) (*DeckMatch, error) {
	var m DeckMatch
	err := d.db.GetContext(ctx, &m, `
		SELECT d.id::text AS deck_id, d.name, dr.description,
		       1 - (dr.description_embedding <=> $1::vector) AS similarity
		FROM deck_requests dr
		JOIN decks d ON d.pk = dr.deck_pk
		WHERE dr.embedding_model = $2
		  AND dr.level = $3
		  AND dr.question_types = $4::text[]
		ORDER BY dr.description_embedding <=> $1::vector
		LIMIT 1
	`, pgvector.NewVector(in.Embedding), in.Model, in.Level, sortedCopy(in.QuestionTypes))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &m, nil
}

// SearchQuestions returns the bank questions (builtin + reddit) nearest to the
// embedding, limited to the given question types (all types if empty).
func (d *DeckStore) SearchQuestions(ctx context.Context, embedding []float32, model string, questionTypes []string, limit int) ([]config.Question, error) {
	var rows []questionRow
	if err := d.db.SelectContext(ctx, &rows, `
		SELECT `+questionCols+`
		FROM questions q
		WHERE q.embedding IS NOT NULL
		  AND q.embedding_model = $2
		  AND (cardinality($3::text[]) = 0 OR q.question_type = ANY($3::text[]))
		  AND EXISTS (
			SELECT 1 FROM deck_questions dq JOIN decks d ON d.pk = dq.deck_pk
			WHERE dq.question_pk = q.pk AND d.source IN ('builtin', 'reddit')
		  )
		ORDER BY q.embedding <=> $1::vector
		LIMIT $4
	`, pgvector.NewVector(embedding), model, nonNil(questionTypes), limit); err != nil {
		return nil, err
	}
	return toQuestions(rows), nil
}

type CreateDeckInput struct {
	Name          string
	Description   string
	Level         string
	QuestionTypes []string
	Embedding     []float32
	Model         string
	QuestionIds   []string
}

// CreateGeneratedDeck saves a new deck and the request that produced it, in one
// transaction, so a cache entry never points at a half-written deck.
func (d *DeckStore) CreateGeneratedDeck(ctx context.Context, in CreateDeckInput) (string, error) {
	tx, err := d.db.BeginTxx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()

	var deck struct {
		Pk int64  `db:"pk"`
		Id string `db:"id"`
	}
	if err := tx.GetContext(ctx, &deck, `
		INSERT INTO decks (name, source) VALUES ($1, $2) RETURNING pk, id::text AS id
	`, in.Name, DeckSourceGenerated); err != nil {
		return "", err
	}

	// WITH ORDINALITY keeps the order of the ids we were given
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO deck_questions (deck_pk, question_pk, position)
		SELECT $1, q.pk, ids.ord
		FROM unnest($2::text[]) WITH ORDINALITY AS ids(id, ord)
		JOIN questions q ON q.id = ids.id
	`, deck.Pk, in.QuestionIds); err != nil {
		return "", err
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO deck_requests (description, question_types, level, description_embedding, embedding_model, deck_pk)
		VALUES ($1, $2::text[], $3, $4::vector, $5, $6)
	`, in.Description, sortedCopy(in.QuestionTypes), in.Level, pgvector.NewVector(in.Embedding), in.Model, deck.Pk); err != nil {
		return "", err
	}

	if err := tx.Commit(); err != nil {
		return "", err
	}
	return deck.Id, nil
}

func sortedCopy(s []string) []string {
	out := slices.Clone(nonNil(s))
	slices.Sort(out)
	return slices.Compact(out)
}

// nonNil avoids sending NULL for an empty slice, which breaks cardinality()/= on text[].
func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func newDeckStore(db *sqlx.DB) *DeckStore {
	return &DeckStore{db: db}
}
