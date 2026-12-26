package game

import (
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

type PlayerDetails struct {
	Name     string    `json:"name"`
	Id       string    `json:"id"`
	PeerId   string    `json:"-"`
	DeviceId string    `json:"-"`
	JoinedAt time.Time `json:"joined_at"`
}
type BaseNewPlayerInput struct {
	Connection *websocket.Conn `json:"-"`
	PlayerDetails
}
type NewPlayerInput struct {
	Out chan<- gameMessage `json:"-"`
	BaseNewPlayerInput
}
type Player struct {
	Id         string             `json:"id"`
	connection *websocket.Conn    `json:"-"`
	MsgIn      chan gameMessage   `json:"-"`
	MsgOut     chan<- gameMessage `json:"-"`
	once       sync.Once          `json:"-"`
	sw         sync.RWMutex       `json:"-"`
	Name       string             `json:"name"`
	ticker     *time.Ticker       `json:"-"`
}

func NewPlayer(input NewPlayerInput) *Player {
	if input.Id == "" {
		input.Id = uuid.NewString()
	}
	p := &Player{
		Id:         input.Id,
		MsgIn:      make(chan gameMessage, 1025),
		MsgOut:     input.Out,
		connection: input.Connection,
		once:       sync.Once{},
		sw:         sync.RWMutex{},
		Name:       input.Name,
	}
	// go p.listen()
	// go p.write()
	return p
}
