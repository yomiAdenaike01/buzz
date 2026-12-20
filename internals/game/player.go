package game

import (
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

// func (p *Player) sendTo(msgType messageType, content any) bool {
// 	log.Printf("sending message_type=%s to player=%s", msgType, p.Id)
// 	return p.send(gameMessage{
// 		SentFrom:    SentFromGame,
// 		Dest:        p.Id,
// 		MessageType: msgType,
// 		Content:     utils.MustJSON(content),
// 	})
// }

type PlayerDetails struct {
	Name   string `json:"name"`
	Id     string `json:"id"`
	PeerId string `json:"-"`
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

// func (p *Player) send(msg gameMessage) bool {
// 	timer := time.NewTimer(constants.MAX_EMIT_TIMEOUT)
// 	defer timer.Stop()
// 	select {
// 	case <-timer.C:
// 		log.Println("[Player.Send]: Failed to send message in duration, dropping player")
// 		p.RemoveConnection()
// 		return false
// 	case p.MsgIn <- msg:
// 		return true
// 	}
// }

// func (p *Player) listen() {
// 	p.sw.RLock()
// 	c := p.connection
// 	p.sw.RUnlock()

// 	c.SetReadDeadline(time.Now().Add(PONG_WAIT))
// 	c.SetPongHandler(func(appData string) error {
// 		return c.SetReadDeadline(time.Now().Add(PONG_WAIT))
// 	})
// 	for {

// 		_, content, err := c.ReadMessage()
// 		if err != nil {
// 			// remove connection
// 			p.RemoveConnection()
// 			return
// 		}
// 		if len(content) == 0 {
// 			continue
// 		}
// 		var g gameMessage
// 		if err := json.Unmarshal(content, &g); err != nil {
// 			log.Printf("Failed to handle game message err=%s", err.Error())
// 			continue
// 		}
// 		g.SentFrom = p.Id
// 		// send to other participants
// 		select {
// 		case p.MsgOut <- g:
// 		default:
// 			log.Println("[listen]: Failed to send message")
// 		}
// 	}
// }

// func (p *Player) RemoveConnection() {
// 	p.once.Do(func() {
// 		p.sw.Lock()
// 		log.Printf("Attempting to remove connection for participantId=%s", p.Id)
// 		if p.ticker != nil {
// 			p.ticker.Stop()
// 			p.ticker = nil
// 		}
// 		c := p.connection
// 		p.connection = nil
// 		if c == nil {
// 			return
// 		}
// 		p.sw.Unlock()
// 		msg := websocket.FormatCloseMessage(websocket.CloseNormalClosure, "Normal closure")
// 		c.WriteControl(
// 			websocket.CloseMessage,
// 			msg,
// 			time.Now().Add(WRITE_WAIT),
// 		)
// 		c.Close()
// 	})

// }

// func (p *Player) write() {
// 	t := time.NewTicker(PING_PERIOD)
// 	p.sw.Lock()
// 	p.ticker = t
// 	p.sw.Unlock()
// 	defer func() {
// 		t.Stop()
// 		if p.connection != nil {
// 			p.connection.Close()
// 		}
// 	}()
// 	for {
// 		select {
// 		case msg, ok := <-p.MsgIn:
// 			p.sw.RLock()
// 			c := p.connection
// 			p.sw.RUnlock()

// 			if !ok {
// 				p.RemoveConnection()
// 				return
// 			}
// 			if c == nil {
// 				return
// 			}
// 			d, err := json.Marshal(msg)
// 			if err != nil {
// 				panic(err)
// 			}

// 			err = c.WriteMessage(websocket.TextMessage, d)
// 			if err != nil && !websocket.IsCloseError(err, websocket.CloseNormalClosure) {
// 				// remove connection
// 				p.RemoveConnection()
// 				return
// 			}
// 		case <-t.C:
// 			p.sw.RLock()
// 			c := p.connection
// 			p.sw.RUnlock()
// 			if c == nil {
// 				return
// 			}
// 			if err := c.WriteControl(
// 				websocket.PingMessage,
// 				nil,
// 				time.Now().Add(WRITE_WAIT),
// 			); err != nil {
// 				p.RemoveConnection()
// 				t.Stop()
// 			}
// 			log.Printf("Sending ping to participant pid=%s", p.Id)
// 		}
// 	}

// }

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
