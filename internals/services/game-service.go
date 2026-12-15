package services

import (
	"context"
	"encoding/json"
	"log"
	"math/rand"
	"sync"
	"time"

	"github.com/yomiAdenaike01/buzz-core/internals/config"
	"github.com/yomiAdenaike01/buzz-core/internals/game"
	serviceClients "github.com/yomiAdenaike01/buzz-core/internals/service-clients"
	"github.com/yomiAdenaike01/buzz-core/internals/store"
)

type GameService struct {
	store                     *store.Store
	notificationServiceClient *serviceClients.NotificationClient
	notificationChannel       chan map[string]string
	sw                        sync.Mutex
}

func (g *GameService) FindGameById(id string) *game.Game {
	return g.store.FindGameById(id)
}

func (g *GameService) FindGameByShortCode(shortcode string) *game.Game {
	return g.store.FindGameByShortCode(shortcode)
}

func (g *GameService) GetQuestions() []config.Question {
	return g.store.GetGameQuestions()
}

func (g *GameService) Shutdown() {
	close(g.notificationChannel)
	g.notificationChannel = nil
}

func shuffleQuestions(questions []config.Question) []config.Question {
	out := make([]config.Question, len(questions))
	copy(out, questions)
	r := rand.New(rand.NewSource(time.Now().UnixNano()))
	r.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	return out
}

// CreateGame starts a game with the given deck, or the default mix when deckId is empty.
func (g *GameService) CreateGame(ctx context.Context, input game.NewGameInput, deckId string) (*game.Game, error) {
	questions := g.store.GetGameQuestions()
	if deckId != "" {
		deck, err := g.store.DeckStore.GetDeck(ctx, deckId)
		if err != nil {
			return nil, err
		}
		if len(deck.Questions) == 0 {
			return nil, store.ErrDeckNotFound
		}
		questions = deck.Questions
	}
	input.Questions = shuffleQuestions(questions)
	newGame := game.NewGame(input, g.notificationChannel, func(gameId string) {
		g.store.RemoveGame(gameId)
	})
	go func() {
		for msg := range newGame.OnNotification() {
			select {
			case g.notificationChannel <- msg:
			default:
			}
		}
	}()

	g.store.AddNewGame(newGame)
	return newGame, nil
}

func NewGameService(store *store.Store, clients *serviceClients.ServiceClients) *GameService {
	service := &GameService{
		store:                     store,
		notificationServiceClient: clients.Notification,
		notificationChannel:       make(chan map[string]string),
		sw:                        sync.Mutex{},
	}
	go func() {
		for notification := range service.notificationChannel {
			notificationJSON, err := json.Marshal(notification)
			if err != nil {
				log.Println("Failed to send notification")
			}
			var notificationFormatted serviceClients.NotificationContent
			if err := json.Unmarshal(notificationJSON, &notification); err != nil {
				return
			}
			service.notificationServiceClient.SendNotification(notificationFormatted)
		}
	}()
	return service
}
