package game

import (
	"time"
)

// Messages for a single player. Messages for many players go through g.emit (see emit.go).

func (g *Game) sendConnectSuccess(p *Player) {
	msgType := MessageGameCreatedSuccess
	if p.Id != g.OwnerId {
		msgType = MessageGameConnectSuccess
	}
	p.send(gameMessage{
		SentFrom:    SentFromGame,
		Dest:        p.Id,
		MessageType: msgType,
		Content:     toGameJSON(g),
	})
}

func sendCatchUpQuestion(p *Player, t turn) {
	p.sendTo(MessageTypeGameAskQuestion, map[string]any{
		"player_id":      t.askerId,
		"question":       t.question,
		"ends_at_ms":     t.endsAt.UnixMilli(),
		"game_now_ms":    time.Now().UnixMilli(),
		"question_index": t.index,
	})
}

func sendWaitForNextRound(p *Player, until time.Duration) {
	p.sendTo(MessageGameWaitTillNextRound, map[string]any{
		"type":  "WAITING",
		"until": until.Milliseconds(),
	})
}

func sendCannotLeaveOwner(p *Player) {
	p.sendTo(MessageCannotLeave, map[string]any{
		"message": "You are an owner",
		"suggested_action": map[string]any{
			"action": "stop",
		},
	})
}

func sendCannotLeaveActive(p *Player, roundEndsAt time.Time) {
	p.sendTo(MessageCannotLeave, map[string]any{
		"message": "you cannot leave as your are active in a round",
		"suggested_action": map[string]any{
			"round_ends_at": roundEndsAt.UnixMilli(),
			"action":        "will_join",
		},
	})
}

func sendRemoveFailed(p *Player) {
	p.sendTo(MessageTypeFailedToRemove, map[string]any{
		"message": "failed to remove, please try again later",
	})
}

func sendLeaveConfirmation(p *Player) {
	p.sendTo(MessageTypeLeave, map[string]any{
		"success": true,
	})
}
