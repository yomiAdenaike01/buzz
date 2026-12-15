package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"path/filepath"
	"sync"

	"github.com/jmoiron/sqlx"
	"github.com/yomiAdenaike01/buzz-core/internals/config"
	"github.com/yomiAdenaike01/buzz-core/internals/game"
)

type Store struct {
	// mu guards ongoingGames: HTTP handlers and Game.Stop (via RemoveGame) touch it concurrently
	mu           sync.RWMutex
	ongoingGames map[string]*game.Game
	questionsSet []config.Question
	config       config.AppConfig
	DeckStore    *DeckStore
	db           *sqlx.DB
}

func (s *Store) GetGameQuestions() []config.Question {
	return s.questionsSet
}

// GetOnGoingGames returns a snapshot, safe to range over while games are added or removed.
func (s *Store) GetOnGoingGames() map[string]*game.Game {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return maps.Clone(s.ongoingGames)
}
func (s *Store) LoadRemoteChallengesFromFile() bool {
	configFilePath := s.config.GetConfigFilePath("posts.json")
	log.Printf("[LoadRemoteChallengesFromFile] Loading content from %s", configFilePath)
	_, err := os.Stat(configFilePath)
	if err != nil && errors.Is(err, os.ErrExist) {
		log.Println("[LoadRemoteChallengesFromFile]: File doesn't exist")
		return false
	}
	f, err := os.ReadFile(configFilePath)
	if err != nil {
		return false
	}
	configQuestions, err := config.ParseQuestions(f)
	if err != nil {
		return false
	}
	s.AppendQuestions(configQuestions)
	return true
}

func (s *Store) SaveFetchedChallenges(questions []config.Question) error {
	configDir := s.config.GetConfigDir()
	savePath := filepath.Clean(filepath.Join(*configDir, "posts.json"))
	saveData, err := json.Marshal(questions)
	if err != nil {
		log.Printf("Failed to save data, err=%s", err.Error())
	}
	err = os.WriteFile(savePath, saveData, 0o600)
	if err != nil {
		log.Printf("Failed to save file err=%s", err.Error())
		return err
	}
	return err
}

func (s *Store) AppendQuestions(newQuestions []config.Question) {
	s.questionsSet = append(s.questionsSet, newQuestions...)
}

func (s *Store) Shutdown(ctx context.Context) error {
	// snapshot first: each Stop calls RemoveGame, which deletes from the map
	games := s.GetOnGoingGames()

	var wg sync.WaitGroup
	errs := make(chan error, len(games))
	for _, og := range games {
		wg.Add(1)
		go func(og *game.Game) {
			defer wg.Done()
			errs <- og.Stop()
		}(og)
	}

	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
		return errors.New("failed to stop all games in time")
	}

	close(errs)
	var all []error
	for err := range errs {
		all = append(all, err)
	}
	all = append(all, s.db.Close())
	return errors.Join(all...)
}

func (s *Store) AddNewGame(g *game.Game) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ongoingGames[g.Id] = g
}
func (s *Store) RemoveGame(id string) {
	s.mu.Lock()
	delete(s.ongoingGames, id)
	n := len(s.ongoingGames)
	s.mu.Unlock()
	log.Printf("Removed game id=%s ongoing games=%d", id, n)
}
func (s *Store) FindGameByShortCode(code string) *game.Game {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, g := range s.ongoingGames {
		if g.Shortcode != code {
			continue
		}
		return g
	}
	return nil
}
func (s *Store) FindGameById(id string) *game.Game {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if g, ok := s.ongoingGames[id]; ok {
		return g
	}
	return nil
}

func NewStore(ctx context.Context, cfg config.AppConfig) (*Store, error) {
	questionsByCat, err := config.LoadDeck()
	if err != nil {
		return nil, fmt.Errorf("load questions: %w", err)
	}
	questions, err := sampleQuestions(*questionsByCat)
	if err != nil {
		return nil, err
	}
	db, err := NewDb(ctx, cfg.DATABASE_URL)
	if err != nil {
		return nil, err
	}
	return &Store{
		config:       cfg,
		questionsSet: questions,
		ongoingGames: map[string]*game.Game{},
		DeckStore:    newDeckStore(db),
		db:           db,
	}, nil
}
