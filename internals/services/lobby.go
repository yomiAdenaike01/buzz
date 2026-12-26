package services

import (
	"context"
	"math/rand"
	"sync"
	"time"

	"github.com/yomiAdenaike01/buzz-core/internals/game"
	"github.com/yomiAdenaike01/buzz-core/internals/question"
	serviceClients "github.com/yomiAdenaike01/buzz-core/internals/service-clients"
	"github.com/yomiAdenaike01/buzz-core/internals/store"
)

type Lobby struct {
	questions                 *store.Questions
	decks                     *store.Decks
	games                     *store.Games
	notificationServiceClient *serviceClients.NotificationClient
	notificationChannel       chan map[string]string
	sw                        sync.Mutex
	ctx                       context.Context
}

type FindLobbyInput struct {
	Code string
	Id   string
}

func (l *Lobby) Find(input FindLobbyInput) *game.Game {
	if input.Code == "" && input.Id == "" {
		return nil
	}
	if input.Code != "" {
		return l.games.FindByShortcode(input.Code)
	}
	return l.games.FindById(input.Id)
}

func (l *Lobby) FindGameByShortCode(shortcode string) *game.Game {
	return l.games.FindByShortcode(shortcode)
}

func (l *Lobby) GetQuestions() []question.Question {
	return l.questions.FindAll()
}

func (l *Lobby) Shutdown() {
	close(l.notificationChannel)
	l.notificationChannel = nil
}

func shuffleQuestions(questions []question.Question) []question.Question {
	out := make([]question.Question, len(questions))
	copy(out, questions)
	r := rand.New(rand.NewSource(time.Now().UnixNano()))
	r.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	return out
}

// CreateGame starts a game with the given deck, or the default mix when deckId is empty.
func (l *Lobby) NewGame(ctx context.Context, input game.NewGameInput, deckId string) (*game.Game, error) {
	questions := l.questions.FindAll()
	if deckId != "" {
		deck, err := l.decks.Find(ctx, deckId)
		if err != nil {
			return nil, err
		}
		if len(deck.Questions) == 0 {
			return nil, store.ErrDeckNotFound
		}
		questions = deck.Questions
	}
	input.Questions = shuffleQuestions(questions)
	newGame := game.New(ctx, input, func(gameId string) {
		l.games.Remove(gameId)
	})

	l.games.New(newGame)
	return newGame, nil
}

type NewLobbyInput struct {
	Questions *store.Questions
	Games     *store.Games
	Decks     *store.Decks
}

func NewLobby(ctx context.Context, input NewLobbyInput) *Lobby {
	lobby := &Lobby{
		questions: input.Questions,
		games:     input.Games,
		decks:     input.Decks,
		sw:        sync.Mutex{},
		ctx:       ctx,
	}
	return lobby
}
