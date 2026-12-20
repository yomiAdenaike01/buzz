package game

import (
	"errors"
	"log/slog"
	"maps"
	"sync"

	"github.com/google/uuid"
)

type players struct {
	mu    sync.Mutex
	store map[string]PlayerDetails
}

func (p *players) close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.store = nil
}

func (p *players) remove(id string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, ok := p.store[id]; !ok {
		return false
	}
	delete(p.store, id)
	return true
}
func (p *players) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.store)
}

type newPlayerInput struct {
	PeerId   string
	Name     string
	PlayerId string
}

func (p *players) New(input newPlayerInput) (PlayerDetails, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	id := input.PlayerId

	for _, details := range p.store {
		if details.Name != input.Name {
			continue
		}
		return PlayerDetails{}, errors.New("duplicate player")
	}
	if id == "" {
		slog.Debug("id not set creating player id")
		id = uuid.NewString()
	}
	player := PlayerDetails{
		Id:     id,
		Name:   input.Name,
		PeerId: input.PeerId,
	}
	p.store[id] = player
	return player, nil
}
func (p *players) get(id string) (PlayerDetails, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	player, ok := p.store[id]
	if !ok {
		return PlayerDetails{}, false
	}
	return player, true
}
func (p *players) GetAll() map[string]PlayerDetails {
	p.mu.Lock()
	defer p.mu.Unlock()
	snap := make(map[string]PlayerDetails, len(p.store))
	maps.Copy(snap, p.store)
	return snap
}

func newPlayers() *players {
	return &players{
		store: map[string]PlayerDetails{},
	}
}
