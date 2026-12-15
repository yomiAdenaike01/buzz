package game

import (
	"errors"
	"log"
	"slices"
	"sync"
	"time"

	"github.com/yomiAdenaike01/buzz-core/internals/config"
)

var (
	errNoActiveQuestion = errors.New("no active question")
	errQuestionExpired  = errors.New("question has expired")
	errQuestionClosed   = errors.New("question already completed")
	errNotParticipant   = errors.New("player is not a participant")
)

// turn is a read-only snapshot of the question currently being asked.
type turn struct {
	askerId  string
	question config.Question
	endsAt   time.Time
	index    int
	// timed is false for questions that wait until everyone has answered (votes)
	timed bool
}

// finishedQuestion is what a question ended with, used to build its result.
type finishedQuestion struct {
	question config.Question
	answers  []answer
}

// activeQuestion is the state of the question being played. Only Round touches it, under r.mu.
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

// Round decides who asks next, which question comes next, and collects answers.
// It never calls back into Game: every method returns what happened and Game decides what to do.
type Round struct {
	mu                sync.Mutex
	questionsSet      []config.Question
	answeredQuestions map[string]struct{}
	answeredPlayers   map[string]struct{}
	waitingPlayers    map[string]struct{}
	order             []string
	turnIndex         int
	duration          time.Duration
	active            *activeQuestion
}

func NewRound(questionSet []config.Question, order []string, duration time.Duration) *Round {
	return &Round{
		questionsSet:      questionSet,
		order:             slices.Clone(order),
		answeredPlayers:   make(map[string]struct{}, len(order)),
		answeredQuestions: make(map[string]struct{}, len(questionSet)),
		duration:          duration,
	}
}

// nextTurn picks the next asker and question and makes that question active.
// It returns false when the round has no more askers or questions.
func (r *Round) nextTurn() (turn, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	askerId := r.nextAsker()
	if askerId == "" {
		return turn{}, false
	}
	cfg := r.nextQuestion()
	if cfg == nil {
		return turn{}, false
	}

	r.active = &activeQuestion{
		turn: turn{
			askerId:  askerId,
			question: cfg,
			endsAt:   time.Now().Add(r.duration),
			index:    r.turnIndex,
			timed:    !cfg.CanVote(),
		},
		participants: slices.Clone(r.order),
		answers:      make([]answer, 0, len(r.order)),
	}
	return r.active.turn, true
}

// current returns the question being played, if it is still open.
func (r *Round) current() (turn, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.active == nil || r.active.closed {
		return turn{}, false
	}
	return r.active.turn, true
}

// turnNumber identifies the current turn, so stale timers can be told apart.
func (r *Round) turnNumber() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.turnIndex
}

// setEndsAt moves the open question's deadline, e.g. after a pause.
func (r *Round) setEndsAt(t time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.active != nil {
		r.active.endsAt = t
	}
}

// answer records a player's answer, replacing any earlier answer from them.
// allAnswered is true once every participant has answered; the question stays open until close.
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

// close ends the open question and returns what it finished with.
// It returns false if there is no open question, so only one caller ever finishes a question.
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

// removePlayer drops the player from the rotation and the open question.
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

// nextAsker must be called with r.mu held.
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

// nextQuestion must be called with r.mu held.
func (r *Round) nextQuestion() config.Question {
	playersCount := len(r.order)
	for _, q := range r.questionsSet {
		id := q.GetId()
		if _, asked := r.answeredQuestions[id]; asked {
			continue
		}
		r.answeredQuestions[id] = struct{}{}
		if !q.CanPlayWith(playersCount) {
			log.Printf("[Round.nextQuestion] skipping questionId=%s minPlayers=%d players=%d", id, q.GetMinPlayers(), playersCount)
			continue
		}
		return q
	}
	return nil
}
