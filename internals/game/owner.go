package game

import (
	"log/slog"

	"github.com/yomiAdenaike01/buzz-core/internals/utils"
)

type decideOwner struct {
	existing map[string]PlayerDetails
	remove   []string
}

func (g *Game) setOwnerAndNotify(playerId string) {
	g.mu.Lock()
	g.OwnerId = playerId
	g.mu.Unlock()
	g.emit(gameMessage{
		MessageType: MessageTypeOwnerChange,
		Dest:        "*",
		SentFrom:    SentFromGame,
		Content: utils.MustJSON(map[string]string{
			"player_id": playerId,
		}),
	})
}

func (n decideOwner) next() string {
	logger := slog.Default()
	removeLen := len(n.remove)
	removeMap := map[string]struct{}{}
	for _, player := range n.remove {
		_, ok := removeMap[player]
		if !ok {
			removeMap[player] = struct{}{}
		}
	}
	if len(n.existing)-removeLen < 2 {
		// stop the game
		logger.Error("Must close the game")
		return ""
	}
	logger.Info("removing queued players between turns", slog.Any("player_ids", n.existing))
	// decide next owner
	var nextOwner string
	for playerId := range n.existing {
		if _, ok := removeMap[playerId]; !ok {
			nextOwner = playerId
			break
		}
		continue
	}
	return nextOwner

}
