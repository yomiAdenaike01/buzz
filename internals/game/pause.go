package game

import (
	"encoding/json"
	"log"
	"time"

	"github.com/yomiAdenaike01/buzz-core/internals/constants"
)

type pause struct {
	pausedAt   time.Time `json:"-"`
	questionId string    `json:"-"`
	askerId    string    `json:"-"`
}

func (g *Game) pause(msg string) {
	log.Println("gameId: g.Id", g.Id)
	var pausedMessage struct {
		PlayerId   string    `json:"player_id"`
		EndsAt     time.Time `json:"ends_at"`
		AskerId    string    `json:"asker_id"`
		QuestionId string    `json:"question_id"`
		PausedAt   time.Time `json:"paused_at"`
	}
	if g.pauseState != nil {
		return
	}
	if err := json.Unmarshal([]byte(msg), &pausedMessage); err != nil {
		panic(err)
	}
	log.Printf("%+v", pausedMessage)
	g.pauseState = &pause{
		pausedAt:   pausedMessage.PausedAt,
		askerId:    pausedMessage.AskerId,
		questionId: pausedMessage.QuestionId,
	}
	g.setGameStatus(constants.GAMESTATUS_PAUSED)
	g.stopTimer()
}

func (p pause) getNextEndsAt(questionEndsAt time.Time) time.Time {
	log.Println("paused_at", p.pausedAt, "questionEndsAt", questionEndsAt)
	endsAt := questionEndsAt.Sub(p.pausedAt)
	return time.Now().Add(endsAt)
}
