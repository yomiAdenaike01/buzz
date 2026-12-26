package game

import (
	"encoding/json"
	"log"
	"time"

	"github.com/yomiAdenaike01/buzz-core/internals/constants"
)

func (g *Game) resume(content string) {
	if g.pauseState == nil {
		// game wasn't paused
		log.Println("[resume]: failed to resume, was not paused")
		return
	}
	var resumePayload struct {
		PlayerId string `json:"player_id"`
	}
	if err := json.Unmarshal([]byte(content), &resumePayload); err != nil {
		panic(err)
	}

	if resumePayload.PlayerId != g.OwnerId {
		log.Printf("[resume] Player id: %s is not owner id", resumePayload.PlayerId)
		return
	}
	// to carry on we need to know how long was left before and add set that difference to game now and ends at
	round := g.getRound()
	if round == nil {
		return
	}
	pauseState := g.pauseState
	g.pauseState = nil
	g.setGameStatus(constants.GAMESTATUS_RESUME)

	t, ok := round.current()
	if !ok {
		g.advanceTurn()
		return
	}
	t.endsAt = pauseState.getNextEndsAt(t.endsAt)
	log.Println("questionEndsAt", t.endsAt)
	round.setEndsAt(t.endsAt)
	g.emitQuestion(t)

	if t.timed {
		g.resetTimer(time.Until(t.endsAt), EVENT_TYPE_QUESTION_TIMEOUT)
	}
}
