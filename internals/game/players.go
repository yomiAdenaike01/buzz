package game

import (
	"maps"
	"sync"

	"github.com/google/uuid"
)

type players struct {
	mu    sync.Mutex
	store map[string]*Player
}

func (p *players) New(name string) string {
	id := uuid.NewString()
	return id
}
func (p *players) GetAll() map[string]*Player {
	p.mu.Lock()
	defer p.mu.Unlock()
	snap := make(map[string]*Player, len(p.store))
	maps.Copy(snap, p.store)
	return snap
}

func newPlayers() *players {
	return &players{
		store: map[string]*Player{},
	}
}
