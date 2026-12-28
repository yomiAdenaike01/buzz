package game

import (
	"encoding/json"
	"time"
)

func (g *Game) sendJoinSuccess(playerId string, reconnecting bool) {
	msgType := MessageGameCreatedSuccess
	gameJSON := toGameJSON(g)
	if playerId != g.OwnerId || reconnecting {
		msgType = MessageGameConnectSuccess

		rawGameJSON := []byte(toGameJSON(g))
		gameMap := map[string]any{}
		if err := json.Unmarshal(rawGameJSON, &gameMap); err != nil {
			panic(err)
		}
		gameMap["current_player_id"] = playerId
		rawGame, err := json.Marshal(gameMap)
		if err != nil {
			panic(err)
		}
		gameJSON = string(rawGame)

	}

	g.hub.in <- gameMessage{
		SentFrom:    SentFromGame,
		Dest:        g.getPeer(playerId).id,
		MessageType: msgType,
		Content:     gameJSON,
	}
}

func sendCatchUpQuestion(p *peer, t turn) {

	p.sendTo(MessageTypeGameAskQuestion, map[string]any{
		"player_id":      t.askerId,
		"question":       t.question,
		"ends_at_ms":     t.endsAt.UnixMilli(),
		"game_now_ms":    time.Now().UnixMilli(),
		"question_index": t.index,
	})
}

func sendWaitForNextRound(p *peer, until time.Duration) {
	p.sendTo(MessageGameWaitTillNextRound, map[string]any{
		"type":  "WAITING",
		"until": until.Milliseconds(),
	})
}

func sendCannotLeaveOwner(p *peer) {
	p.sendTo(MessageCannotLeave, map[string]any{
		"message": "You are an owner",
		"suggested_action": map[string]any{
			"action": "stop",
		},
	})
}

func sendCannotLeaveActive(p *peer, roundEndsAt time.Time) {
	p.sendTo(MessageCannotLeave, map[string]any{
		"message": "you cannot leave as your are active in a round",
		"suggested_action": map[string]any{
			"round_ends_at": roundEndsAt.UnixMilli(),
			"action":        "will_join",
		},
	})
}

func sendRemoveFailed(p *peer) {
	p.sendTo(MessageTypeFailedToRemove, map[string]any{
		"message": "failed to remove, please try again later",
	})
}

func sendLeaveConfirmation(p *peer) {
	p.sendTo(MessageTypeLeave, map[string]any{
		"success": true,
	})
}
