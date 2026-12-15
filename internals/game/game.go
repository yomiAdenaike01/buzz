package game

import (
	"context"
	"errors"
	"log"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/yomiAdenaike01/buzz-core/internals/config"
	"github.com/yomiAdenaike01/buzz-core/internals/constants"
	"github.com/yomiAdenaike01/buzz-core/internals/utils"
)

type gameEventType string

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
	Name          string                 `json:"name"`
	pauseState    *pause                 `json:"-"`
	Id            string                 `json:"id"`
	Players       map[string]*Player     `json:"players"`
	CurrentRound  int                    `json:"current_round"`
	QuestionSet   []config.Question      `json:"questions"`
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
	Questions []config.Question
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
	log.Println("[Game.Stop]: Stopping game")

	g.mu.Lock()
	if g.Status == constants.GAMESTATUS_ENDED {
		g.mu.Unlock()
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
	wg := sync.WaitGroup{}
	// sever all connections
	for _, player := range players {
		wg.Add(1)
		go player.RemoveConnection()
	}

	g.OnStopGame(g.Id)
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
		return
	}
	fq, ok := round.close()
	if !ok {
		return
	}
	log.Printf("[Game.closeQuestion]: questionId=%s complete", fq.question.GetId())
	g.emitQuestionResult(fq)
	g.scheduleAfterCountdown()
}

// onQuestionTimeout runs when the question's time runs out. If anyone answered,
// the question is closed with whatever answers it has; otherwise the game moves on.
func (g *Game) onQuestionTimeout() {
	round := g.getRound()
	if round == nil {
		return
	}
	fq, ok := round.close()
	if !ok {
		return
	}
	if len(fq.answers) == 0 {
		g.schedule()
		return
	}
	g.emitQuestionResult(fq)
	g.scheduleAfterCountdown()
}

// askQuestion starts the next turn. It returns false when the round is over.
// Timed questions arm the timeout; untimed ones (votes) wait until everyone has answered.
func (g *Game) askQuestion() bool {
	log.Println("[askQuestion]: Processing next question..")
	round := g.getRound()
	if round == nil {
		return false
	}
	t, ok := round.nextTurn()
	if !ok {
		log.Println("[askQuestion]: Round complete")
		return false
	}
	log.Printf("[askQuestion]: askerId=%s questionId=%s timed=%t", t.askerId, t.question.GetId(), t.timed)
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
		return
	}
	if g.timer != nil {
		g.timer.Stop()
	}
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
	case config.QuestionTypeVote:
		return MessageTypeVoteResult, tallyVotes(fq.answers)
	case config.QuestionTypeGuessMyAnswer:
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

// schedule asks the next question, or stops the timer if the round is over.
func (g *Game) schedule() {
	if !g.askQuestion() {
		g.stopTimer()
		//TODO: end round give summary and start new round
	}
}

// scheduleAfterCountdown tells players when the next question starts and asks it then.
func (g *Game) scheduleAfterCountdown() {
	now := time.Now()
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
func (g *Game) drainRemovalQueue() {
	if len(g.removalQueue) == 0 {
		return
	}
	log.Println("DRAIN-REMOVAL-QUEUE")
	toRemove := slices.Collect(maps.Keys(g.removalQueue))
	currentPlayers := g.GetPlayers()
	for _, playerId := range toRemove {
		delete(currentPlayers, playerId)
	}
	g.mu.Lock()
	g.Players = currentPlayers
	g.mu.Unlock()

	g.emitPlayerLeft(toRemove)
}
func (g *Game) startNewRound() {
	// drain waiting to remove
	g.drainRemovalQueue()
	g.round = NewRound(g.QuestionSet, g.getPlayerOrder(), questionDuration)
}

func (g *Game) start() {
	// must finish before schedule, or there is no round to ask from
	g.startNewRound()
	g.setGameStatus(constants.GAMESTATUS_STARTED)
	g.schedule()
}

func (g *Game) setGameStatus(status constants.GAME_STATUS) {
	g.mu.Lock()
	g.Status = status
	g.mu.Unlock()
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

func (g *Game) CreatePlayer(input BaseNewPlayerInput) *Player {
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
	g.mu.Unlock()

	if p.Id != g.OwnerId {
		// alert users on new user joined
		g.emitNewPlayerJoined(PlayerDetails{
			Id:   p.Id,
			Name: p.Name,
		})
	}

	// decide message type for after creating game
	messageType := MessageGameCreatedSuccess

	if p.Id != g.OwnerId {
		messageType = MessageGameConnectSuccess
	}
	p.Send(gameMessage{
		MessageType: messageType,
		Content:     toGameJSON(g),
		Dest:        p.Id,
		SentFrom:    SentFromGame,
	})
	g.syncPlayer(p)
	return p
}

func (g *Game) syncPlayer(p *Player) {
	round := g.getRound()
	if round == nil {
		return
	}
	untilRoundEnds := time.Until(round.active.turn.endsAt)
	if untilRoundEnds > time.Second*5 {
		// emit current players turn
		round.addPlayer(p.Id)
		t := round.active.turn
		p.Send(gameMessage{
			SentFrom:    SentFromGame,
			Dest:        p.Id,
			MessageType: MessageTypeGameAskQuestion,
			Content: utils.MustJSON(map[string]any{
				"player_id":      t.askerId,
				"question":       t.question,
				"ends_at_ms":     t.endsAt.UnixMilli(),
				"game_now_ms":    time.Now().UnixMilli(),
				"question_index": t.index,
			})})
		return
	}
	// emit waiting screen for the next round which stars in....
	p.Send(gameMessage{
		MessageType: MessageGameWaitTillNextRound,
		Content: utils.MustJSON(map[string]any{
			"type":  "WAITING",
			"until": time.Until(round.active.turn.endsAt).Milliseconds(),
		}),
	})
}

func (g *Game) sendNotification(notificationContent map[string]string) {
	g.notifications <- notificationContent
	// err := g.notificationClient.SendNotification(notificationContent)
	// if err != nil {
	// 	log.Printf("[Game.emitNewPlayerJoined] Failed to send notification to %s", notificationContent.To)
	// }
}

func (g *Game) answerQuestion(msg gameMessage) {
	a, err := parseAnswer(msg.Content)
	if err != nil {
		log.Printf("[Game.answerQuestion]: invalid answer from playerId=%s err=%s", msg.SentFrom, err)
		return
	}
	g.recordAnswer(msg.SentFrom, a)
}

// submitVote records a vote as an answer on the active question.
func (g *Game) submitVote(msg gameMessage) {
	v, err := parseVote(msg.Content)
	if err != nil {
		log.Printf("[Game.submitVote]: invalid vote from playerId=%s err=%s", msg.SentFrom, err)
		return
	}
	if _, ok := g.GetPlayers()[v.Candidate]; !ok {
		log.Printf("[Game.submitVote]: unknown candidate=%s from playerId=%s", v.Candidate, msg.SentFrom)
		return
	}
	g.recordAnswer(msg.SentFrom, answer{Answer: v.Candidate})
}

func (g *Game) recordAnswer(playerId string, a answer) {
	// trust the connection, not the payload, for who answered
	a.PlayerId = playerId

	round := g.getRound()
	if round == nil {
		return
	}
	allAnswered, err := round.answer(a)
	switch {
	case err == nil:
		if allAnswered {
			g.closeQuestion()
		}
	case errors.Is(err, errQuestionExpired):
		g.emitPlayerDrinks(playerId)
	default:
		log.Printf("[Game.recordAnswer]: rejected answer from playerId=%s err=%s", playerId, err)
	}
}

// skip abandons the open question without a result and asks the next one.
func (g *Game) skip() {
	if round := g.getRound(); round != nil {
		round.close()
	}
	g.schedule()
}
func (g *Game) disconnectPlayer(pid string) bool {
	log.Printf("disconnecting player=%s", pid)
	players := g.GetPlayers()
	target, ok := players[pid]
	if !ok {
		return false
	}
	// is owner ?
	if g.OwnerId == pid {
		log.Printf("cannot remove player=%s is owner", pid)
		target.Send(gameMessage{
			MessageType: MessageCannotLeave,
			Content: utils.MustJSON(map[string]any{
				"message": "You are an owner",
				"suggested_action": map[string]any{
					"action": "stop",
				},
			}),
		})
		return false
	}
	// has current round ?
	round := g.getRound()
	if round == nil {
		return false
	}
	// add to queue if voting round or is currently being asked
	if round.active.turn.askerId == pid || round.active.question.CanVote() {
		_, ok := g.removalQueue[pid]
		if ok {
			log.Println("User has already left")
			return false
		}
		g.removalQueue[pid] = true

		target.Send(gameMessage{
			SentFrom:    SentFromGame,
			Dest:        target.Id,
			MessageType: MessageCannotLeave,
			Content: utils.MustJSON(map[string]any{
				"message": "you cannot leave as your are active in a round",
				"suggested_action": map[string]any{
					"round_ends_at": round.active.turn.endsAt.UnixMilli(),
					"action":        "will_join",
				},
			}),
		})
		return false
	}

	if ok := round.removePlayer(pid); !ok {
		log.Printf("failed to remove player id=%s", pid)
		target.Send(gameMessage{
			MessageType: MessageTypeFailedToRemove,
			Content: utils.MustJSON(map[string]any{
				"message": "failed to remove, please try again later",
			}),
		})
		return false
	}
	g.mu.Lock()
	log.Println("before", len(g.Players))
	delete(g.Players, pid)
	log.Println("after", len(g.Players))
	g.mu.Unlock()
	target.Send(gameMessage{
		MessageType: "LEAVE",
		Dest:        pid,
		SentFrom:    SentFromGame,
		Content: utils.MustJSON(map[string]any{
			"success": true,
		}),
	})
	g.emitPlayerLeft([]string{pid})
	return true
}
func (g *Game) handleIncomingMessage(msg gameMessage) {
	switch msg.MessageType {
	case MessageTypeAnswerQuestion:
		g.answerQuestion(msg)
	case MessageTypeGameStart:
		g.start()
	case MessageTypeGameDisconnect:
		g.disconnectPlayer(msg.SentFrom)
	case MessageTypeGameSkip:
		g.skip()
	case MessageTypeQuestionComplete:
		g.schedule()
	case MessageSubmitVote:
		g.submitVote(msg)
	case MessageStopGame:
		g.Stop()
	case MessagePauseGame:
		g.pause(msg.Content)
	case MessageResumeGame:
		g.resume(msg.Content)
	default:
		return
	}
}
func (g *Game) read() {
	for {
		select {
		case msg := <-g.In:
			g.handleIncomingMessage(msg)
		case ev := <-g.events:
			g.handleEvents(ev)
		case <-g.ctx.Done():
			return
		}

	}

}

func (g *Game) handleEvents(ev gameEvent) {
	round := g.getRound()
	if round == nil || ev.turn != round.turnNumber() {
		// armed for a turn that has since moved on (skip, early finish), ignore
		return
	}
	switch ev.kind {
	case EVENT_TYPE_QUESTION_TIMEOUT:
		g.onQuestionTimeout()
	case EVENT_TYPE_NEXT_QUESTION:
		g.schedule()
	}
}

func (g *Game) write() {
	for {
		select {
		case msg := <-g.Out:
			for _, p := range g.GetPlayers() {
				if msg.Dest == DestNotSender && p.Id == msg.SentFrom {
					continue
				}
				p.Send(msg)
			}
		case <-g.ctx.Done():
			return
		}
	}
}

func NewGame(input NewGameInput, notificationChannel chan map[string]string, onStopGame func(gameId string)) *Game {
	code, err := generateShortCode()
	if err != nil {
		log.Println("[Game.NewGame]: Failed to generate shortcode")
	}
	ctx, cancel := context.WithCancel(context.Background())
	g := &Game{
		Id:            uuid.NewString(),
		Players:       make(map[string]*Player),
		DateCreated:   time.Now(),
		CurrentRound:  0,
		Name:          input.Name,
		Status:        constants.GAMESTATE_AWAITING_PLAYERS,
		mu:            sync.RWMutex{},
		Out:           make(chan gameMessage, 1025),
		OwnerId:       input.OwnerId,
		Shortcode:     code,
		timer:         nil,
		loadOnce:      sync.Once{},
		In:            make(chan gameMessage, 256),
		QuestionSet:   input.Questions,
		OnStopGame:    onStopGame,
		notifications: notificationChannel,
		pauseState:    nil,
		events:        make(chan gameEvent, 8),
		ctx:           ctx,
		cancel:        cancel,
		removalQueue:  make(map[string]bool, 20),
	}
	go g.write()
	go g.read()
	return g
}
