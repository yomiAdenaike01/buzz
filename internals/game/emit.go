package game

import (
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/yomiAdenaike01/buzz-core/internals/constants"
	"github.com/yomiAdenaike01/buzz-core/internals/utils"
)

func (g *Game) emitQuestion(t turn) {
	g.emit(gameMessage{
		SentFrom:    SentFromGame,
		Dest:        DestAll,
		MessageType: MessageTypeGameAskQuestion,
		Content: utils.MustJSON(map[string]any{
			"player_id":      t.askerId,
			"question":       t.question,
			"ends_at_ms":     t.endsAt.UnixMilli(),
			"game_now_ms":    time.Now().UnixMilli(),
			"question_index": t.index,
		})})
}

func (g *Game) emitQuestionResult(fq finishedQuestion) {
	msgType, result := questionResult(fq)
	g.emit(gameMessage{
		SentFrom:    SentFromGame,
		Dest:        DestAll,
		MessageType: msgType,
		Content:     utils.MustJSON(result),
	})
}

func (g *Game) emitPlayerDrinks(playerId string) {
	player, ok := g.GetPlayers()[playerId]
	if !ok {
		return
	}
	g.emit(gameMessage{
		SentFrom: SentFromGame,
		Dest:     DestAll,
		Content: utils.MustJSON(map[string]any{
			"player_id": player.Id,
			"message":   fmt.Sprintf("%s drinks", player.Name),
		}),
	})
}

func (g *Game) emitNewPlayerJoined(newPlayerDetails PlayerDetails) {
	g.emit(gameMessage{
		MessageType: MessageTypeUserJoined,
		Content:     utils.MustJSON(newPlayerDetails),
		SentFrom:    newPlayerDetails.Id,
		Dest:        DestNotSender,
	})

	g.sendNotification(map[string]string{
		"Message": fmt.Sprintf("%s has joined %s", newPlayerDetails.Name, g.Name),
		"Title":   "New player joined",
		"To":      g.OwnerId,
	})
}

func (g *Game) emit(msg gameMessage) {
	select {
	case g.Out <- msg:
	case <-time.After(constants.MAX_EMIT_TIMEOUT):
		log.Println("emit timeout; dropping message type:", msg.MessageType)
	default:
		log.Println("Failed to send message to game out")
	}

}

func (g *Game) emitPlayerLeft(pids []string) {
	g.emit(gameMessage{
		MessageType: MessageTypePlayerRemoved,
		Dest:        DestNotSender,
		SentFrom:    strings.Join(pids, ","),
		Content: utils.MustJSON(map[string]any{
			"players_removed": pids,
		}),
	})
}
