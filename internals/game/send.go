package game

import (
	"time"
)

// Messages for a single player. Messages for many players go through g.emit (see emit.go).

func (g *Game) sendJoinSuccess(playerId string) {
	msgType := MessageGameCreatedSuccess
	if playerId != g.OwnerId {
		msgType = MessageGameConnectSuccess
	}
	g.hub.in <- gameMessage{
		SentFrom:    SentFromGame,
		Dest:        g.getPeerId(playerId),
		MessageType: msgType,
		Content:     toGameJSON(g),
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
