package game

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/yomiAdenaike01/buzz-core/internals/constants"
	"github.com/yomiAdenaike01/buzz-core/internals/question"
	"github.com/yomiAdenaike01/buzz-core/internals/utils"
)

type gameEventType string

func (g gameEventType) String() string {
	return string(g)
}

const (
	// the open question's time ran out
	EVENT_TYPE_QUESTION_TIMEOUT gameEventType = "QUESTION_TIMEOUT"
	// the countdown after a result finished, ask the next question
	EVENT_TYPE_NEXT_QUESTION gameEventType = "NEXT_QUESTION"
)

// gameEvent is posted by timers to the loop. turn is the round's turn number
// when the timer was armed, so a timer from an earlier turn can be ignored.
type gameEvent struct {
	kind gameEventType
	turn int
}
type Game struct {
	logger        *slog.Logger
	Name          string                 `json:"name"`
	pauseState    *pause                 `json:"-"`
	Id            string                 `json:"id"`
	Players       map[string]*Player     `json:"players"`
	CurrentRound  int                    `json:"current_round"`
	QuestionSet   []question.Question    `json:"questions"`
	DateCreated   time.Time              `json:"date_created"`
	Status        constants.GAME_STATUS  `json:"status"`
	Out           chan gameMessage       `json:"-"`
	mu            sync.RWMutex           `json:"-"`
	OwnerId       string                 `json:"owner_id"`
	Shortcode     string                 `json:"shortcode"`
	timer         *time.Timer            `json:"-"`
	loadOnce      sync.Once              `json:"-"`
	In            chan gameMessage       `json:"-"`
	events        chan gameEvent         `json:"-"`
	round         *Round                 `json:"-"`
	OnStopGame    func(gameId string)    `json:"-"`
	notifications chan map[string]string `json:"-"`
	ctx           context.Context        `json:"-"`
	cancel        context.CancelFunc     `json:"-"`
	removalQueue  map[string]bool        `json:"-"`
}

const (
	questionDuration  = 30 * time.Second
	nextQuestionDelay = 20 * time.Second
)

type NewGameInput struct {
	Name      string
	OwnerId   string
	Questions []question.Question
}

type GamePayload struct {
	Name         string                `json:"name"`
	Id           string                `json:"id"`
	Players      []PlayerDetails       `json:"players"`
	CurrentRound int                   `json:"current_round"`
	DateCreated  time.Time             `json:"date_created"`
	Status       constants.GAME_STATUS `json:"status"`
	OwnerId      string                `json:"owner_id"`
	Shortcode    string                `json:"short_code"`
}

func (g *Game) OnNotification() <-chan map[string]string {
	return g.notifications
}

func (g *Game) Stop() error {
	g.logger.Info("stopping game")

	g.mu.Lock()
	if g.Status == constants.GAMESTATUS_ENDED {
		g.mu.Unlock()
		g.logger.Debug("stop ignored, game already ended")
		return nil
	}
	g.Status = constants.GAMESTATUS_ENDED
	if g.timer != nil {
		g.timer.Stop()
	}
	g.timer = nil
	g.round = nil
	g.QuestionSet = nil
	players := g.Players
	g.Players = nil
	g.mu.Unlock()

	// loop and read exit on this. In and Out are never closed: players and
	// timers may still be sending, and a send on a closed channel panics.
	g.cancel()
	g.logger.Info("disconnecting players", slog.Int("player_count", len(players)))
	// sever all connections
	for _, player := range players {
		go player.RemoveConnection()
	}

	g.OnStopGame(g.Id)
	g.logger.Info("game stopped")
	return nil
}

type playersState struct {
	members map[string]*Player
}

func (p playersState) details() []PlayerDetails {
	playerArr := make([]PlayerDetails, 0, len(p.members))
	for _, playerDetail := range p.members {
		playerArr = append(playerArr, PlayerDetails{
			Id:   playerDetail.Id,
			Name: playerDetail.Name,
		})
	}
	return playerArr
}

func toGameJSON(g *Game) string {
	playersState := playersState{
		members: g.GetPlayers(),
	}
	return utils.MustJSON(GamePayload{
		Players:      playersState.details(),
		Id:           g.Id,
		Status:       g.Status,
		OwnerId:      g.OwnerId,
		DateCreated:  g.DateCreated,
		CurrentRound: g.CurrentRound,
		Name:         g.Name,
		Shortcode:    g.Shortcode,
	})
}

func (g *Game) getPlayerOrder() []string {
	return slices.Collect(maps.Keys(g.GetPlayers()))
}

func (g *Game) getRound() *Round {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.round
}

// closeQuestion ends the open question and shows its result, then counts down to the next one.
// Does nothing if the question was already closed, so it is safe to call from every path.
func (g *Game) closeQuestion() {
	round := g.getRound()
	if round == nil {
		g.logger.Debug("close question ignored, no active round")
		return
	}
	fq, ok := round.close()
	if !ok {
		g.logger.Debug("close question ignored, question already closed")
		return
	}
	g.logger.Info("question closed",
		slog.String("question_id", fq.question.GetId()),
		slog.Int("answer_count", len(fq.answers)),
	)
	g.emitQuestionResult(fq)
	g.advanceTurnAfterCountdown()
}

// onQuestionTimeout runs when the question's time runs out. If anyone answered,
// the question is closed with whatever answers it has; otherwise the game moves on.
func (g *Game) onQuestionTimeout() {
	round := g.getRound()
	if round == nil {
		g.logger.Debug("question timeout ignored, no active round")
		return
	}
	fq, ok := round.close()
	if !ok {
		g.logger.Debug("question timeout ignored, question already closed")
		return
	}
	logger := g.logger.With(
		slog.String("question_id", fq.question.GetId()),
		slog.Int("answer_count", len(fq.answers)),
	)
	if len(fq.answers) == 0 {
		logger.Info("question timed out with no answers, advancing turn")
		g.advanceTurn()
		return
	}
	logger.Info("question timed out, emitting result")
	g.emitQuestionResult(fq)
	g.advanceTurnAfterCountdown()
}

func (g *Game) nextQuestion() bool {
	g.logger.Debug("processing next question")
	round := g.getRound()
	if round == nil {
		g.logger.Warn("cannot ask next question, no active round")
		return false
	}
	t, ok, betweenTurnChanges := round.nextTurn()
	if !ok {
		g.logger.Warn("failed to iterate next turn", slog.Int("turn", round.turnNumber()))
	}
	playersToRemove, ok := betweenTurnChanges[actionKindRemove]
	playersList := g.GetPlayers()
	if ok && len(playersToRemove) > 0 {
		g.logger.Info("removing queued players between turns", slog.Any("player_ids", playersToRemove))
		g.emitLeaveConfirmations(playersToRemove)
		for _, playerId := range playersToRemove {
			player, ok := playersList[playerId]
			if !ok {
				continue
			}
			player.RemoveConnection()
			g.mu.Lock()
			delete(g.Players, player.Id)
			g.mu.Unlock()
		}

	}

	g.logger.Info("asking question",
		slog.Int("turn", round.turnNumber()),
		slog.String("asker_id", t.askerId),
		slog.String("question_id", t.question.GetId()),
		slog.String("question_type", string(t.question.GetQuestionType())),
		slog.Bool("timed", t.timed),
	)
	if t.timed {
		g.resetTimer(time.Until(t.endsAt), EVENT_TYPE_QUESTION_TIMEOUT)
	} else {
		g.stopTimer()
	}
	g.emitQuestion(t)
	return true
}

func (g *Game) stopTimer() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.timer != nil {
		g.timer.Stop()
		g.logger.Debug("timer stopped")
	}
}

// resetTimer replaces any pending timer with one that posts kind to the loop after d.
func (g *Game) resetTimer(d time.Duration, kind gameEventType) {
	ev := gameEvent{kind: kind, turn: -1}
	if round := g.getRound(); round != nil {
		ev.turn = round.turnNumber()
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	if g.Status == constants.GAMESTATUS_ENDED {
		g.logger.Debug("timer not armed, game ended", slog.String("event", kind.String()))
		return
	}
	if g.timer != nil {
		g.timer.Stop()
	}
	g.logger.Debug("timer armed",
		slog.String("event", kind.String()),
		slog.Int("turn", ev.turn),
		slog.Duration("fires_in", d),
	)
	g.timer = time.AfterFunc(d, func() {
		select {
		case g.events <- ev:
		case <-g.ctx.Done():
		}
	})
}

// questionResult works out a finished question's result. Only this differs between question types.
func questionResult(fq finishedQuestion) (messageType, any) {
	switch fq.question.GetQuestionType() {
	case question.TypeVote:
		return MessageTypeVoteResult, tallyVotes(fq.answers)
	case question.TypeGuessMyAnswer:
		return MessageTypeQuestionResult, map[string]any{
			"question_id":  fq.question.GetId(),
			"answers":      fq.answers,
			"same_answers": allAnswersMatch(fq.answers),
		}
	default:
		return MessageTypeQuestionResult, map[string]any{
			"question_id": fq.question.GetId(),
			"answers":     fq.answers,
		}
	}
}

// advanceTurn asks the next question, or stops the timer if the round is over.
func (g *Game) advanceTurn() {
	if !g.nextQuestion() {
		g.logger.Info("no further questions, round over")
		g.stopTimer()
		//TODO: end round give summary and start new round
	}
}

// advanceTurnAfterCountdown tells players when the next question starts and asks it then.
func (g *Game) advanceTurnAfterCountdown() {
	now := time.Now()
	g.logger.Info("next question countdown started", slog.Duration("delay", nextQuestionDelay))
	g.resetTimer(nextQuestionDelay, EVENT_TYPE_NEXT_QUESTION)

	g.emit(gameMessage{
		Dest:        DestAll,
		SentFrom:    SentFromGame,
		MessageType: MessageTypeTillNextRound,
		Content: utils.MustJSON(map[string]any{
			"game_now": now.UnixMilli(),
			"end":      now.Add(nextQuestionDelay).UnixMilli(),
		}),
	})
}

func (g *Game) start() {
	order := g.getPlayerOrder()
	g.logger.Info("starting game",
		slog.Int("player_count", len(order)),
		slog.Int("question_count", len(g.QuestionSet)),
	)

	g.mu.Lock()
	g.round = NewRound(g.ctx, g.QuestionSet, order, questionDuration)
	g.mu.Unlock()

	g.setGameStatus(constants.GAMESTATUS_STARTED)
	g.advanceTurn()
}

func (g *Game) setGameStatus(status constants.GAME_STATUS) {
	g.mu.Lock()
	previous := g.Status
	g.Status = status
	g.mu.Unlock()
	g.logger.Info("game status changed",
		slog.String("from", string(previous)),
		slog.String("to", string(status)),
	)
	g.emit(gameMessage{
		SentFrom: g.OwnerId,
		Content: utils.MustJSON(map[string]string{
			"status": status,
		}),
		Dest:        DestAll,
		MessageType: MessageTypeGameStateChange,
	})

}

func (g *Game) GetPlayers() map[string]*Player {
	g.mu.RLock()
	defer g.mu.RUnlock()
	snap := make(map[string]*Player, len(g.Players))
	maps.Copy(snap, g.Players)
	return snap
}

func (g *Game) Connect(input BaseNewPlayerInput) *Player {
	// create player
	p := NewPlayer(NewPlayerInput{
		Out: g.In,
		BaseNewPlayerInput: BaseNewPlayerInput{
			Connection: input.Connection,
			PlayerDetails: PlayerDetails{
				Name: input.Name,
				Id:   input.Id,
			},
		},
	})
	// assign new player
	g.mu.Lock()
	g.Players[p.Id] = p
	playerCount := len(g.Players)
	g.mu.Unlock()

	isOwner := p.Id == g.OwnerId
	g.logger.Info("player connected",
		slog.String("player_id", p.Id),
		slog.String("player_name", p.Name),
		slog.Bool("is_owner", isOwner),
		slog.Int("player_count", playerCount),
	)

	if !isOwner {
		// alert users on new user joined
		g.emitJoinSuccess(PlayerDetails{
			Id:   p.Id,
			Name: p.Name,
		})
	}

	g.sendJoinSuccess(p)
	g.syncPlayer(p)
	return p
}

func (g *Game) syncPlayer(p *Player) {
	round := g.getRound()
	if round == nil {
		g.logger.Debug("player sync skipped, no active round", slog.String("player_id", p.Id))
		return
	}
	untilRoundEnds := time.Until(round.active.turn.endsAt)
	if untilRoundEnds > time.Second*5 {
		// emit current players turn
		g.logger.Info("player joined mid-turn, sending catch-up question",
			slog.String("player_id", p.Id),
			slog.Duration("remaining", untilRoundEnds),
		)
		round.addPlayer(p.Id)
		sendCatchUpQuestion(p, round.active.turn)
		return
	}
	// emit waiting screen for the next round which stars in....
	g.logger.Info("player joined near turn end, waiting for next round",
		slog.String("player_id", p.Id),
		slog.Duration("remaining", untilRoundEnds),
	)
	sendWaitForNextRound(p, untilRoundEnds)
}

func (g *Game) answerQuestion(msg gameMessage) {
	a, err := parseAnswer(msg.Content)
	if err != nil {
		g.logger.Warn("invalid answer", slog.String("player_id", msg.SentFrom), slog.Any("error", err))
		return
	}
	g.recordAnswer(msg.SentFrom, a)
}

// submitVote records a vote as an answer on the active question.
func (g *Game) submitVote(msg gameMessage) {
	v, err := parseVote(msg.Content)
	if err != nil {
		g.logger.Warn("invalid vote", slog.String("player_id", msg.SentFrom), slog.Any("error", err))
		return
	}
	if _, ok := g.GetPlayers()[v.Candidate]; !ok {
		g.logger.Warn("vote for unknown candidate",
			slog.String("player_id", msg.SentFrom),
			slog.String("candidate_id", v.Candidate),
		)
		return
	}
	g.logger.Debug("vote received",
		slog.String("player_id", msg.SentFrom),
		slog.String("candidate_id", v.Candidate),
	)
	g.recordAnswer(msg.SentFrom, answer{Answer: v.Candidate})
}

func (g *Game) recordAnswer(playerId string, a answer) {
	// trust the connection, not the payload, for who answered
	a.PlayerId = playerId

	round := g.getRound()
	if round == nil {
		g.logger.Warn("answer ignored, no active round", slog.String("player_id", playerId))
		return
	}
	allAnswered, err := round.answer(a)
	switch {
	case err == nil:
		g.logger.Debug("answer recorded",
			slog.String("player_id", playerId),
			slog.Bool("all_answered", allAnswered),
		)
		if allAnswered {
			g.logger.Info("all players answered, closing question")
			g.closeQuestion()
		}
	case errors.Is(err, errQuestionExpired):
		g.logger.Info("answer arrived after question expired", slog.String("player_id", playerId))
		g.emitPlayerFails(playerId)
	default:
		g.logger.Warn("answer rejected", slog.String("player_id", playerId), slog.Any("error", err))
	}
}

// skip abandons the open question without a result and asks the next one.
func (g *Game) skip() {
	g.logger.Info("skipping current question")
	if round := g.getRound(); round != nil {
		round.close()
	}
	g.advanceTurn()
}

func (g *Game) disconnect(pid string) bool {
	logger := g.logger.With(slog.String("player_id", pid))
	logger.Info("player requested disconnect")
	players := g.GetPlayers()
	target, ok := players[pid]
	if !ok {
		logger.Warn("disconnect ignored, player not in game")
		return false
	}
	// is owner ?
	if g.OwnerId == pid {
		logger.Info("disconnect refused, player is owner")
		sendCannotLeaveOwner(target)
		return false
	}
	// has current round ?
	round := g.getRound()
	if round == nil {
		logger.Debug("disconnect ignored, no active round")
		return false
	}
	// add to queue if voting round or is currently being asked
	if round.active.turn.askerId == pid || round.active.question.CanVote() {
		logger.Info("player is active in current turn, queued for removal",
			slog.Bool("is_asker", round.active.turn.askerId == pid),
			slog.Bool("is_vote", round.active.question.CanVote()),
		)
		round.queueRemovePlayer(pid)
		sendCannotLeaveActive(target, round.active.turn.endsAt)
		return false
	}

	if ok := round.removePlayer(pid); !ok {
		logger.Error("failed to remove player from round")
		sendRemoveFailed(target)
		return false
	}
	g.mu.Lock()
	delete(g.Players, pid)
	remaining := len(g.Players)
	g.mu.Unlock()
	logger.Info("player removed", slog.Int("player_count", remaining))

	sendLeaveConfirmation(target)
	g.emitManyPlayersLeft([]string{pid})
	return true
}

func (g *Game) handleIncomingMessage(msg gameMessage) {
	g.logger.Debug("message received",
		slog.String("type", string(msg.MessageType)),
		slog.String("from", msg.SentFrom),
	)
	switch msg.MessageType {
	case MessageTypeAnswerQuestion:
		g.answerQuestion(msg)
	case MessageTypeGameStart:
		g.start()
	case MessageTypeGameNextTurn:
		g.mu.RLock()
		owner := g.OwnerId
		g.mu.RUnlock()
		if msg.SentFrom != owner {
			g.logger.Warn("next turn refused, sender is not owner", slog.String("player_id", msg.SentFrom))
			return
		}
		g.nextQuestion()
	case MessageTypeGameDisconnect:
		g.disconnect(msg.SentFrom)
	case MessageTypeGameSkip:
		g.skip()
	case MessageTypeQuestionComplete:
		g.advanceTurn()
	case MessageSubmitVote:
		g.submitVote(msg)
	case MessageStopGame:
		g.Stop()
	case MessagePauseGame:
		g.pause(msg.Content)
	case MessageResumeGame:
		g.resume(msg.Content)
	default:
		g.logger.Warn("unhandled message type",
			slog.String("type", string(msg.MessageType)),
			slog.String("from", msg.SentFrom),
		)
	}
}

func (g *Game) read() {
	g.logger.Debug("read loop started")
	for {
		select {
		case msg := <-g.In:
			g.handleIncomingMessage(msg)
		case ev := <-g.events:
			g.handleEvents(ev)
		case <-g.ctx.Done():
			g.logger.Debug("read loop exited")
			return
		}
	}
}

func (g *Game) handleEvents(ev gameEvent) {
	round := g.getRound()
	if round == nil || ev.turn != round.turnNumber() {
		// armed for a turn that has since moved on (skip, early finish), ignore
		g.logger.Debug("stale timer event ignored",
			slog.String("event", ev.kind.String()),
			slog.Int("event_turn", ev.turn),
		)
		return
	}
	g.logger.Debug("timer event fired", slog.String("event", ev.kind.String()), slog.Int("turn", ev.turn))
	switch ev.kind {
	case EVENT_TYPE_QUESTION_TIMEOUT:
		g.onQuestionTimeout()
	case EVENT_TYPE_NEXT_QUESTION:
		g.advanceTurn()
	}
}

func (g *Game) write() {
	g.logger.Debug("write loop started")
	for {
		select {
		case msg := <-g.Out:
			for _, p := range g.GetPlayers() {
				if msg.Dest == DestNotSender && p.Id == msg.SentFrom {
					continue
				}
				p.send(msg)
			}
		case <-g.ctx.Done():
			g.logger.Debug("write loop exited")
			return
		}
	}
}

func New(ctx context.Context, input NewGameInput, onStopGame func(gameId string)) *Game {
	id := uuid.NewString()
	code, err := generateShortCode()
	logger := slog.Default().With(slog.Group("game",
		slog.String("id", id),
		slog.String("shortcode", code),
	))
	if err != nil {
		logger.Error("failed to generate shortcode", slog.Any("error", err))
	}
	ctx, cancel := context.WithCancel(ctx)
	g := &Game{
		logger:       logger,
		Id:           id,
		Players:      make(map[string]*Player),
		DateCreated:  time.Now(),
		CurrentRound: 0,
		Name:         input.Name,
		Status:       constants.GAMESTATE_AWAITING_PLAYERS,
		mu:           sync.RWMutex{},
		Out:          make(chan gameMessage, 1025),
		OwnerId:      input.OwnerId,
		Shortcode:    code,
		timer:        nil,
		loadOnce:     sync.Once{},
		In:           make(chan gameMessage, 256),
		QuestionSet:  input.Questions,
		OnStopGame:   onStopGame,
		pauseState:   nil,
		events:       make(chan gameEvent, 8),
		ctx:          ctx,
		cancel:       cancel,
		removalQueue: make(map[string]bool, 20),
	}
	logger.Info("game created",
		slog.String("name", input.Name),
		slog.String("owner_id", input.OwnerId),
		slog.Int("question_count", len(input.Questions)),
	)
	go g.write()
	go g.read()
	return g
}
