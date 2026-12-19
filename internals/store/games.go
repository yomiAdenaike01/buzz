package store

import (
	"context"
	"errors"
	"log"
	"maps"
	"sync"

	"github.com/yomiAdenaike01/buzz-core/internals/game"
)

type Games struct {
	mu           sync.RWMutex
	ongoingGames map[string]*game.Game
}

func NewGames() *Games {
	return &Games{
		mu:           sync.RWMutex{},
		ongoingGames: map[string]*game.Game{},
	}
}

func (s *Games) FindAll() map[string]*game.Game {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return maps.Clone(s.ongoingGames)
}

func (s *Games) EndAll(ctx context.Context) error {
	// snapshot first: each Stop calls RemoveGame, which deletes from the map
	games := s.FindAll()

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
	return errors.Join(all...)
}

func (s *Games) New(g *game.Game) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ongoingGames[g.Id] = g
}

func (s *Games) Remove(id string) {
	s.mu.Lock()
	delete(s.ongoingGames, id)
	n := len(s.ongoingGames)
	s.mu.Unlock()
	log.Printf("Removed game id=%s ongoing games=%d", id, n)
}

func (s *Games) FindByShortcode(code string) *game.Game {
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
func (s *Games) FindById(id string) *game.Game {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if g, ok := s.ongoingGames[id]; ok {
		return g
	}
	return nil
}
