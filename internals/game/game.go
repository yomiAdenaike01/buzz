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
	EVENT_TYPE_QUESTION_TIMEOUT gameEventType = "QUESTION_TIMEOUT"
	EVENT_TYPE_NEXT_QUESTION    gameEventType = "NEXT_QUESTION"
)

// gameEvent is posted by timers to the loop. turn is the round's turn number
// when the timer was armed, so a timer from an earlier turn can be ignored.
type gameEvent struct {
	kind gameEventType
	turn int
}
type Game struct {
	hub          *hub                  `json:"-"`
	players      *players              `json:"-"`
	logger       *slog.Logger          `json:"-"`
	Name         string                `json:"name"`
	pauseState   *pause                `json:"-"`
	Id           string                `json:"id"`
	CurrentRound int                   `json:"current_round"`
	QuestionSet  []question.Question   `json:"questions"`
	DateCreated  time.Time             `json:"date_created"`
	Status       constants.GAME_STATUS `json:"status"`
	out          chan gameMessage      `json:"-"`
	mu           sync.RWMutex          `json:"-"`
	OwnerId      string                `json:"owner_id"`
	Shortcode    string                `json:"shortcode"`
	timer        *time.Timer           `json:"-"`
	In           chan gameMessage      `json:"-"`
	events       chan gameEvent        `json:"-"`
	round        *Round                `json:"-"`
	ctx          context.Context       `json:"-"`
	cancel       context.CancelFunc    `json:"-"`
	once         sync.Once             `json:"-"`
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

func (g *Game) Stop() error {
	g.once.Do(func() {
		g.logger.Info("stopping game")
		g.mu.Lock()
		if g.Status == constants.GAMESTATUS_ENDED {
			g.mu.Unlock()
			g.logger.Debug("stop ignored, game already ended")
			return
		}
		g.Status = constants.GAMESTATUS_ENDED
		if g.timer != nil {
			g.timer.Stop()
		}
		g.timer = nil
		g.round = nil
		g.QuestionSet = nil
		players := g.players
		g.players = nil
		g.mu.Unlock()
		if g.cancel != nil {
			g.cancel()
		}
		g.logger.Info("disconnecting players", slog.Int("player_count", players.count()))
		// sever all connections
		if ok := g.hub.destory(); !ok {
			g.logger.Error("failed to destroy hub")
		}

		g.logger.Info("game stopped")
	})
	return nil

}

type playersState struct {
	members map[string]PlayerDetails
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

func (g *Game) removePlayersOrEnd(players []string) {
	existingPlayers := g.GetPlayers()
	nextOwner := decideOwner{
		remove:   players,
		existing: existingPlayers,
	}
	newOwner, err := nextOwner.next()

	g.emitLeaveConfirmations(players)

	if len(newOwner) > 0 {
		g.setOwnerAndNotify(newOwner)
	} else if errors.Is(err, errNoPlayersLeft) {
		g.cancel()
		return
	}
	r := g.getRound()
	for _, playerId := range players {
		r.removePlayer(playerId)
	}
	for _, playerId := range players {
		g.hub.remove(g.getPeer(playerId).id)
		g.players.remove(playerId)
	}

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
		return false
	}
	playersToRemove, ok := betweenTurnChanges[actionKindRemove]
	if ok {
		g.removePlayersOrEnd(playersToRemove)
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

func (g *Game) advanceTurn() {
	if !g.nextQuestion() {
		g.logger.Info("no further questions, round over")
		g.stopTimer()
		//TODO: end round give summary and start new round
	}
}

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

func (g *Game) GetPlayers() map[string]PlayerDetails {
	g.mu.Lock()
	if g.players == nil {
		g.mu.Unlock()
		return nil
	}
	g.mu.Unlock()
	return g.players.GetAll()
}

func (g *Game) Connect(input BaseNewPlayerInput) (PlayerDetails, bool) {
	peer, exists := g.hub.subscribe(input.DeviceId, input.Connection)
	player, err := g.players.findOrCreate(inputFindOrCreate{
		PeerId:   peer.id,
		Name:     input.Name,
		PlayerId: input.PlayerDetails.Id,
		DeviceId: input.DeviceId,
	})
	if err != nil {
		g.logger.Error("failed to add new player", slog.Any("err", err))
		return PlayerDetails{}, false
	}

	isOwner := player.Id == g.OwnerId

	g.logger.Info("player connected",
		slog.String("player_id", player.Id),
		slog.String("player_name", input.Name),
		slog.Bool("is_owner", isOwner),
		slog.Int("player_count", g.players.count()),
	)

	if !isOwner {
		g.emitJoinSuccess(player)
	}

	g.sendJoinSuccess(player.Id, exists)
	g.syncPlayer(player.Id)
	return player, true
}

func (g *Game) getPeer(playerId string) *peer {
	player, ok := g.players.get(playerId)
	if !ok {
		return nil
	}
	return g.hub.getPeer(player.PeerId)
}

func (g *Game) syncPlayer(playerId string) {
	round := g.getRound()
	if round == nil {
		g.logger.Debug("player sync skipped, no active round", slog.String("player_id", playerId))
		return
	}
	peer := g.getPeer(playerId)
	active := round.activeTurn()
	if !active.timed {
		sendCatchUpQuestion(peer, active.turn)
		return
	}
	untilRoundEnds := time.Until(active.turn.endsAt)
	if untilRoundEnds > time.Second*5 {
		g.logger.Info("player joined mid-turn, sending catch-up question",
			slog.String("player_id", playerId),
			slog.Duration("remaining", untilRoundEnds),
		)
		round.addPlayer(playerId)
		sendCatchUpQuestion(peer, active.turn)
		return
	}
	g.logger.Info("player joined near turn end, waiting for next round",
		slog.String("player_id", playerId),
		slog.Duration("remaining", untilRoundEnds),
	)
	sendWaitForNextRound(peer, untilRoundEnds)
}

func (g *Game) answerQuestion(msg gameMessage) {
	a, err := parseAnswer(msg.Content)
	if err != nil {
		g.logger.Warn("invalid answer", slog.String("peer-id", msg.SentFrom), slog.Any("error", err))
		return
	}
	g.recordAnswer(msg.SentFrom, a)
}

func (g *Game) submitVote(msg gameMessage) {
	v, err := parseVote(msg.Content)
	if err != nil {
		g.logger.Warn("invalid vote", slog.String("peer-id", msg.SentFrom), slog.Any("error", err))
		return
	}
	if _, ok := g.GetPlayers()[v.Candidate]; !ok {
		g.logger.Warn("vote for unknown candidate",
			slog.String("peer-id", msg.SentFrom),
			slog.String("candidate_id", v.Candidate),
		)
		return
	}
	g.logger.Debug("vote received",
		slog.String("peer-id", msg.SentFrom),
		slog.String("candidate_id", v.Candidate),
	)
	g.recordAnswer(msg.SentFrom, answer{Answer: v.Candidate})
}

func (g *Game) recordAnswer(peerId string, a answer) {
	// trust the connection, not the payload, for who answered
	playerId := g.peerIdToPlayer(peerId).Id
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

func (g *Game) skip() {
	g.logger.Info("skipping current question")
	if round := g.getRound(); round != nil {
		round.close()
	}
	g.advanceTurn()
}

func (g *Game) tryDisconnect(peerId string) bool {
	logger := g.logger.With(slog.String("peer-id", peerId))
	player := g.peerIdToPlayer(peerId)

	pid := player.Id
	logger.Info("player requested disconnect")
	peer := g.hub.getPeer(peerId)

	round := g.getRound()
	if round == nil {
		g.removePlayersOrEnd([]string{pid})
		logger.Info("player removed", slog.Int("player_count", g.players.count()))
		return false
	}
	activeTurn := round.activeTurn()
	// add to queue if voting round or is currently being asked
	if activeTurn.turn.askerId == pid || activeTurn.question.CanVote() {
		logger.Info("player is active in current turn, queued for removal",
			slog.Bool("is_asker", activeTurn.turn.askerId == pid),
			slog.Bool("is_vote", activeTurn.question.CanVote()),
		)
		round.queueRemovePlayer(pid)
		sendCannotLeaveActive(peer, activeTurn.turn.endsAt)
		return false
	}

	if ok := round.removePlayer(pid); !ok {
		logger.Error("failed to remove player from round")
		sendRemoveFailed(peer)
		return false
	}
	g.removePlayersOrEnd([]string{pid})
	logger.Info("player removed", slog.Int("player_count", g.players.count()))
	return true
}

func (g *Game) peerIdToPlayer(peerId string) (d PlayerDetails) {
	players := g.GetPlayers()
	for _, details := range players {
		if details.PeerId == peerId {
			d = details
			return
		}
		continue
	}
	return
}
func (g *Game) handleIncomingMessage(msg gameMessage) {
	g.logger.Debug("message received",
		slog.String("type", string(msg.MessageType)),
		slog.String("from peer-id", msg.SentFrom),
	)
	switch msg.MessageType {
	case MessageTypeLostConnection:
		gm := msg
		gm.SentFrom = g.peerIdToPlayer(msg.SentFrom).Id
		g.emit(gm)
	case MessageTypeAnswerQuestion:
		g.answerQuestion(msg)
	case MessageTypeGameStart:
		g.start()
	case MessageTypeGameNextTurn:
		g.mu.RLock()
		owner := g.OwnerId
		g.mu.RUnlock()
		if g.peerIdToPlayer(msg.SentFrom).Id != owner {
			g.logger.Warn("next turn refused, sender is not owner", slog.String("player_id", msg.SentFrom))
			return
		}
		g.nextQuestion()
	case MessageTypeGameDisconnect:
		g.tryDisconnect(msg.SentFrom)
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
		return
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

	inbox := make(chan gameMessage, 256)
	hub := newHub(ctx, inbox)

	g := &Game{
		logger:       logger,
		players:      newPlayers(),
		Id:           id,
		DateCreated:  time.Now(),
		CurrentRound: 0,
		Name:         input.Name,
		Status:       constants.GAMESTATE_AWAITING_PLAYERS,
		mu:           sync.RWMutex{},
		out:          hub.in,
		OwnerId:      input.OwnerId,
		Shortcode:    code,
		timer:        nil,
		In:           inbox,
		hub:          hub,
		QuestionSet:  input.Questions,
		pauseState:   nil,
		events:       make(chan gameEvent, 8),
		ctx:          ctx,
		cancel:       cancel,
		once:         sync.Once{},
	}

	logger.Info("game created",
		slog.String("name", input.Name),
		slog.String("owner_id", input.OwnerId),
		slog.Int("question_count", len(input.Questions)),
	)
	go g.read()
	go func() {
		<-g.ctx.Done()
		g.Stop()
	}()
	return g
}
