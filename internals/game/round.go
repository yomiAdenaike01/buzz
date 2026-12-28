package game

import (
	"context"
	"errors"
	"log"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/yomiAdenaike01/buzz-core/internals/question"
)

var (
	errNoActiveQuestion = errors.New("no active question")
	errQuestionExpired  = errors.New("question has expired")
	errQuestionClosed   = errors.New("question already completed")
	errNotParticipant   = errors.New("player is not a participant")
)

type turn struct {
	askerId      string
	question     question.Question
	endsAt       time.Time
	index        int
	timed        bool
	nextPlayerId string
}

type finishedQuestion struct {
	question question.Question
	answers  []answer
}

type activeQuestion struct {
	turn
	participants []string
	answers      []answer
	closed       bool
}

func (q *activeQuestion) allAnswered() bool {
	if len(q.participants) == 0 {
		return false
	}
	for _, p := range q.participants {
		if !slices.ContainsFunc(q.answers, func(a answer) bool { return a.PlayerId == p }) {
			return false
		}
	}
	return true
}

type Round struct {
	turnHistory       []turn
	logger            *slog.Logger
	mu                sync.Mutex
	questionsSet      []question.Question
	answeredQuestions map[string]struct{}
	answeredPlayers   map[string]struct{}
	order             []string
	turnIndex         int
	duration          time.Duration
	active            *activeQuestion
	leaveQueue        pendingQueue[string]
	ctx               context.Context
}

func NewRound(ctx context.Context, questionSet []question.Question, order []string, duration time.Duration) *Round {
	return &Round{
		turnHistory:       []turn{},
		logger:            slog.Default(),
		ctx:               ctx,
		leaveQueue:        newPendingQueue[string](),
		questionsSet:      questionSet,
		order:             slices.Clone(order),
		answeredPlayers:   make(map[string]struct{}, len(order)),
		answeredQuestions: make(map[string]struct{}, len(questionSet)),
		duration:          duration,
	}
}

func (r *Round) consolidateQueues() (evicted pendingActionsResult[string]) {
	r.mu.Lock()
	evicted = r.leaveQueue.evict()
	r.mu.Unlock()
	removeActions, ok := evicted[actionKindRemove]
	if len(evicted) == 0 || len(evicted[actionKindRemove]) == 0 || !ok {
		return
	}

	for _, playerId := range removeActions {
		r.removePlayer(playerId)
	}
	return
}

func getNextPlayerId(r *Round, currentAskerId string) (nextPlayerId string) {
	if len(r.order) < 3 {
		return
	}
	for _, player := range r.order {
		_, ok := r.answeredPlayers[player]
		if !ok {
			nextPlayerId = player
			return
		}
	}
	if nextPlayerId == "" {
		nextPlayerId = r.order[0]
	}
	return
}

func (r *Round) nextTurn() (turn, bool, pendingActionsResult[string]) {
	if r.ctx.Err() != nil {
		return turn{}, false, nil
	}
	if r.active != nil && r.active.turn.askerId != "" {
		r.turnHistory = append(r.turnHistory, r.active.turn)
	}
	evicted := r.consolidateQueues()

	r.mu.Lock()
	defer r.mu.Unlock()

	askerId := r.nextAsker()
	log.Println("askerId", askerId)
	if askerId == "" {
		return turn{}, false, nil
	}
	cfg := r.nextQuestion()
	if cfg == nil {
		return turn{}, false, nil
	}
	order := slices.Clone(r.order)
	nextPlayerId := getNextPlayerId(r, askerId)

	log.Println("nextPlayerId", nextPlayerId)
	r.active = &activeQuestion{
		turn: turn{
			askerId:      askerId,
			question:     cfg,
			endsAt:       time.Now().Add(r.duration),
			index:        r.turnIndex,
			timed:        !cfg.CanVote(),
			nextPlayerId: nextPlayerId,
		},
		participants: slices.Clone(order),
		answers:      make([]answer, 0, len(order)),
	}
	return r.active.turn, true, evicted
}

func (r *Round) current() (turn, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.active == nil || r.active.closed {
		return turn{}, false
	}
	return r.active.turn, true
}

func (r *Round) turnNumber() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.turnIndex
}

func (r *Round) setEndsAt(t time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.active != nil {
		r.active.endsAt = t
	}
}

func (r *Round) answer(a answer) (allAnswered bool, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	q := r.active
	switch {
	case q == nil:
		return false, errNoActiveQuestion
	case q.closed:
		return false, errQuestionClosed
	case q.timed && time.Now().After(q.endsAt):
		return false, errQuestionExpired
	case !slices.Contains(q.participants, a.PlayerId):
		return false, errNotParticipant
	}

	if i := slices.IndexFunc(q.answers, func(e answer) bool { return e.PlayerId == a.PlayerId }); i >= 0 {
		q.answers[i] = a
	} else {
		q.answers = append(q.answers, a)
	}
	return q.allAnswered(), nil
}

func (r *Round) close() (finishedQuestion, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.active == nil || r.active.closed {
		return finishedQuestion{}, false
	}
	r.active.closed = true
	return finishedQuestion{
		question: r.active.question,
		answers:  slices.Clone(r.active.answers),
	}, true
}

func (r *Round) addPlayer(playerId string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !slices.Contains(r.order, playerId) {
		r.order = append(r.order, playerId)
	}
}

func (r *Round) queueRemovePlayer(playerId string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.leaveQueue.enqueue(pendingAction[string]{
		value: playerId,
		kind:  actionKindRemove,
	})
}
func (r *Round) activeTurn() activeQuestion {
	r.mu.Lock()
	defer r.mu.Unlock()
	return *r.active
}
func (r *Round) removePlayer(playerId string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	isPlayer := func(id string) bool { return id == playerId }
	r.order = slices.DeleteFunc(r.order, isPlayer)
	delete(r.answeredPlayers, playerId)

	q := r.active
	if q == nil || q.closed {
		return false
	}
	q.participants = slices.DeleteFunc(q.participants, isPlayer)
	q.answers = slices.DeleteFunc(q.answers, func(a answer) bool { return a.PlayerId == playerId })
	return true
}

func (r *Round) nextAsker() string {
	if len(r.answeredPlayers) >= len(r.order) {
		r.answeredPlayers = make(map[string]struct{}, len(r.order))
	}
	for _, id := range r.order {
		if _, ok := r.answeredPlayers[id]; !ok {
			r.answeredPlayers[id] = struct{}{}
			r.turnIndex++
			return id
		}
	}
	return ""
}

func (r *Round) nextQuestion() question.Question {
	playersCount := len(r.order)
	for _, q := range r.questionsSet {
		id := q.GetId()
		if _, asked := r.answeredQuestions[id]; asked {
			continue
		}
		r.answeredQuestions[id] = struct{}{}
		if !q.CanPlayWith(playersCount) {
			r.logger.Debug("skipping question",
				slog.String("id", id),
				slog.Int("min-players", q.GetMinPlayers()),
				slog.Int("players-count", playersCount),
			)
			continue
		}
		return q
	}
	return nil
}
