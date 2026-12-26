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
			"next_player_id": utils.NonNilStr(t.nextPlayerId),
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

func (g *Game) emitPlayerFails(playerId string) {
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

func (g *Game) emitJoinSuccess(newPlayerDetails PlayerDetails) {
	g.emit(gameMessage{
		MessageType: MessageTypeUserJoined,
		Content:     utils.MustJSON(newPlayerDetails),
		SentFrom:    newPlayerDetails.Id,
		Dest:        DestNotSender,
	})
}

func (g *Game) emit(msg gameMessage) {
	select {
	case g.out <- msg:
	case <-time.After(constants.MAX_EMIT_TIMEOUT):
		log.Println("emit timeout; dropping message type:", msg.MessageType)
	}

}

func (g *Game) emitManyPlayersLeft(pids []string) {
	g.emit(gameMessage{
		MessageType: MessageTypePlayerRemoved,
		Dest:        DestNotSender,
		SentFrom:    strings.Join(pids, ","),
		Content: utils.MustJSON(map[string]any{
			"players_removed": pids,
		}),
	})
}

func (g *Game) emitLeaveConfirmations(removedPlayers []string) {
	playersMap := g.GetPlayers()
	log.Printf("removed players,  %+v", removedPlayers)
	for _, player := range removedPlayers {
		if _, ok := playersMap[player]; !ok {
			continue
		}
		sendLeaveConfirmation(g.getPeer(player))

	}
	g.emitManyPlayersLeft(removedPlayers)
}
