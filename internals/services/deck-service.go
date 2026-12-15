package services

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"unicode/utf8"

	"github.com/yomiAdenaike01/buzz-core/internals/config"
	serviceClients "github.com/yomiAdenaike01/buzz-core/internals/service-clients"
	"github.com/yomiAdenaike01/buzz-core/internals/store"
)

const (
	// cacheMinSimilarity is the cosine similarity above which a previous request
	// counts as "the same ask". Tune it by logging real scores. Too low and
	// "leaving drinks for Priya" reuses Tom's deck.
	cacheMinSimilarity = 0.9
	deckSize           = 25
	maxDescriptionLen  = 500
	defaultLevel       = "medium"
)

var (
	ErrInvalidDeckRequest = errors.New("invalid deck request")
	// ErrBankNotIndexed means the embedding backfill hasn't finished yet.
	ErrBankNotIndexed = errors.New("question bank is still being indexed")
)

var validQuestionTypes = map[string]bool{
	string(config.QuestionTypeAction):         true,
	string(config.QuestionTypeVote):           true,
	string(config.QuestionTypeWouldYouRather): true,
	string(config.QuestionTypeAITA):           true,
	string(config.QuestionTypeGuessMyAnswer):  true,
}

type CreateDeckRequest struct {
	Description   string   `json:"description"`
	Level         string   `json:"level"`
	QuestionTypes []string `json:"questionTypes"`
}

type CreateDeckResult struct {
	DeckId     string            `json:"deckId"`
	Name       string            `json:"name"`
	Cached     bool              `json:"cached"`
	Similarity float64           `json:"similarity,omitempty"`
	MatchedOn  string            `json:"matchedOn,omitempty"`
	Questions  []config.Question `json:"questions"`
}

type DeckService struct {
	decks    *store.DeckStore
	embedder serviceClients.EmbedClient
}

func (r *CreateDeckRequest) normalise() error {
	r.Description = strings.TrimSpace(r.Description)
	if r.Description == "" {
		return fmt.Errorf("%w: description is required", ErrInvalidDeckRequest)
	}
	if utf8.RuneCountInString(r.Description) > maxDescriptionLen {
		return fmt.Errorf("%w: description is longer than %d characters", ErrInvalidDeckRequest, maxDescriptionLen)
	}
	r.Level = strings.ToLower(strings.TrimSpace(r.Level))
	if r.Level == "" {
		r.Level = defaultLevel
	}
	if len(r.Level) > 20 {
		return fmt.Errorf("%w: unknown level", ErrInvalidDeckRequest)
	}
	for _, t := range r.QuestionTypes {
		if !validQuestionTypes[t] {
			return fmt.Errorf("%w: unknown question type %q", ErrInvalidDeckRequest, t)
		}
	}
	return nil
}

// CreateDeck is the semantic cache:
//  1. embed the description
//  2. if a previous request with the same settings is close enough, reuse its deck
//  3. otherwise build a new deck and remember the request for next time
func (s *DeckService) CreateDeck(ctx context.Context, req CreateDeckRequest) (CreateDeckResult, error) {
	var result CreateDeckResult
	if err := req.normalise(); err != nil {
		return result, err
	}

	embedding, err := s.embedder.EmbedQuery(ctx, req.Description)
	if err != nil {
		return result, fmt.Errorf("embed description: %w", err)
	}

	match, err := s.decks.FindClosestRequest(ctx, store.FindDeck{
		Embedding:     embedding,
		Model:         s.embedder.Model(),
		Level:         req.Level,
		QuestionTypes: req.QuestionTypes,
	})
	if err != nil {
		return result, fmt.Errorf("cache lookup: %w", err)
	}
	if match != nil && match.Similarity >= cacheMinSimilarity {
		deck, err := s.decks.GetDeck(ctx, match.DeckId)
		if err != nil {
			return result, err
		}
		return CreateDeckResult{
			DeckId:     deck.Id,
			Name:       deck.Name,
			Cached:     true,
			Similarity: match.Similarity,
			MatchedOn:  match.Description,
			Questions:  deck.Questions,
		}, nil
	}

	if match != nil {
		// log near-misses so the threshold can be tuned from real data
		log.Printf("[DeckService.CreateDeck] cache miss, closest=%.3f %q", match.Similarity, match.Description)
	}

	// Cache miss. For now the deck is the nearest questions in the existing bank.
	// TODO: this is where the LLM writes fresh questions (save them into
	// `questions` with embeddings, then pass their ids below).
	questions, err := s.decks.SearchQuestions(ctx, embedding, s.embedder.Model(), req.QuestionTypes, deckSize)
	if err != nil {
		return result, fmt.Errorf("search questions: %w", err)
	}
	if len(questions) == 0 {
		return result, ErrBankNotIndexed
	}

	ids := make([]string, len(questions))
	for i, q := range questions {
		ids[i] = q.GetId()
	}
	name := deckName(req.Description)
	deckId, err := s.decks.CreateGeneratedDeck(ctx, store.CreateDeckInput{
		Name:          name,
		Description:   req.Description,
		Level:         req.Level,
		QuestionTypes: req.QuestionTypes,
		Embedding:     embedding,
		Model:         s.embedder.Model(),
		QuestionIds:   ids,
	})
	if err != nil {
		return result, fmt.Errorf("save deck: %w", err)
	}
	return CreateDeckResult{DeckId: deckId, Name: name, Questions: questions}, nil
}

func deckName(description string) string {
	const max = 60
	if utf8.RuneCountInString(description) <= max {
		return description
	}
	return string([]rune(description)[:max-1]) + "…"
}

func NewDeckService(decks *store.DeckStore, embedder serviceClients.EmbedClient) *DeckService {
	return &DeckService{decks: decks, embedder: embedder}
}
