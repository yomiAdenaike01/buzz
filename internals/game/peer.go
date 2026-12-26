package game

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/yomiAdenaike01/buzz-core/internals/utils"
)

type peer struct {
	logger     *slog.Logger
	in         chan gameMessage
	out        chan gameMessage
	connection *websocket.Conn
	id         string
	cancel     context.CancelFunc
	ctx        context.Context
	once       sync.Once
	mu         sync.RWMutex
	ticker     *time.Ticker
	pingAt     time.Time
	pong       chan struct{}
	deviceId   string
}

const (
	WRITE_WAIT  = 10 * time.Second
	PING_PERIOD = 30 * time.Second
	PONG_WAIT   = 3 * PING_PERIOD
)

func (p *peer) startTicker() *time.Ticker {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ticker != nil {
		p.ticker.Stop()
	}
	ticker := time.NewTicker(PING_PERIOD)
	p.ticker = ticker
	return ticker

}
func (p *peer) write() {

	logger := p.logger.With(slog.String("pump", "write"))
	conn := p.getConn()
	if conn == nil {
		return
	}
	defer p.cancel()
	ticker := p.startTicker()
	conn.SetPingHandler(func(appData string) error {
		deadline := time.Now().Add(WRITE_WAIT)
		if err := conn.WriteControl(websocket.PongMessage, nil, deadline); err != nil {
			return err
		}
		return conn.SetWriteDeadline(deadline)
	})

	for {
		select {
		case <-ticker.C:
			logger.Debug("PING")
			if err := conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(WRITE_WAIT)); err != nil {
				return
			}
			p.pingAt = time.Now()
		case <-p.ctx.Done():
			logger.Debug("context is already cancelled")
			return
		case msg, ok := <-p.in:
			if !ok {
				return
			}
			if err := conn.WriteJSON(&msg); err != nil {
				return
			}
		}

	}
}

func (p *peer) sendTo(msgType messageType, content any) bool {
	log.Printf("sending message_type=%s to player=%s", msgType, p.id)
	if err := p.send(gameMessage{
		SentFrom:    SentFromGame,
		Dest:        p.id,
		MessageType: msgType,
		Content:     utils.MustJSON(content),
	}); err != nil {
		return false
	}
	return true
}
func (p *peer) send(msg gameMessage) error {
	p.logger.Debug("sending message to peer", slog.String("message-type", msg.MessageType))
	timeout, cancel := context.WithTimeout(p.ctx, time.Second*10)
	defer cancel()

	if p.in == nil {
		return nil
	}
	defer cancel()
	select {
	case <-p.ctx.Done():
		return nil
	case p.in <- msg:
		return nil
	case <-timeout.Done():
		p.cancel()
		return errors.New("failed to send message in timeout time")
	default:
		// failed to send message ?
		return nil
	}
}

func (p *peer) getConn() (conn *websocket.Conn) {
	p.mu.Lock()
	conn = p.connection
	defer p.mu.Unlock()
	return
}

func (p *peer) close() error {
	var err error
	p.once.Do(func() {
		p.cancel()
		log.Println("closing peer")
		conn := p.getConn()
		if conn == nil {
			return
		}
		if err = p.connection.WriteControl(websocket.CloseMessage, nil, time.Now().Add(WRITE_WAIT)); err != nil {
			p.logger.Error("failed to write close message", slog.Any("err", err))
			return
		}
		if err = conn.Close(); err != nil {
			p.logger.Error("failed to close connection", slog.Any("err", err))
			return
		}
		p.mu.Lock()
		if p.pong != nil {
			close(p.pong)
			p.pong = nil
		}
		if p.out != nil {
			p.out = nil
		}
		if p.ticker != nil {
			p.ticker.Stop()
			p.ticker = nil
		}
		p.mu.Unlock()
	})
	return err

}

func (p *peer) read() {
	conn := p.getConn()
	if conn == nil {
		return
	}
	logger := p.logger.With(slog.String("pump", "read"))
	conn.SetReadDeadline(time.Now().Add(PONG_WAIT))
	conn.SetPongHandler(func(appData string) error {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.pong <- struct{}{}
		return conn.SetReadDeadline(time.Now().Add(PONG_WAIT))
	})
	for {
		if p.ctx.Err() != nil {
			logger.Error("context already cancelled")
			return
		}

		kind, rwMsg, err := conn.ReadMessage()
		if err != nil {
			p.cancel()
			return
		}
		if kind == websocket.CloseMessage {
			p.cancel()
			return
		}
		var msg gameMessage
		if err := json.Unmarshal(rwMsg, &msg); err != nil {
			p.cancel()
			return
		}
		msg.SentFrom = p.id
		select {
		case <-p.ctx.Done():
			logger.Error("context already cancelled")
			return
		case p.out <- msg:
		default:
			logger.Debug("failed to send message to peer")
		}
	}
}

func (p *peer) waitTillClose() {
	<-p.ctx.Done()
	p.out <- gameMessage{
		MessageType: MessageTypeGameDisconnect,
		SentFrom:    p.id,
	}
	p.logger.Debug("awaited cancellation, closing peer")
	if err := p.close(); err != nil {
		p.logger.Error("failed to close peer", slog.Any("err", err))
	}
}

func (p *peer) measureLatency() {
	for {
		select {
		case <-p.ctx.Done():
			return
		case _, ok := <-p.pong:
			if !ok {
				return
			}
			latency := time.Now().Sub(p.pingAt)
			if latency.Milliseconds() >= 150 {
				// send a message about the latency
				if ok := p.sendTo(MessageLatency, map[string]any{
					"rtt": latency.Milliseconds(),
				}); !ok {
					continue
				}
			}
			log.Println("diff", latency.Seconds())

		}
	}

}

type newPeerInput struct {
	logger     *slog.Logger
	outbox     chan gameMessage
	ctx        context.Context
	deviceId   string
	connection *websocket.Conn
}

func newPeer(input newPeerInput) *peer {

	id := uuid.NewString()
	logger := input.logger.With(slog.String("peer-id", id))
	cancelCtx, cancel := context.WithCancel(input.ctx)
	p := &peer{
		logger:     logger,
		connection: input.connection,
		cancel:     cancel,
		ctx:        cancelCtx,
		mu:         sync.RWMutex{},
		once:       sync.Once{},
		id:         id,
		out:        input.outbox,
		in:         make(chan gameMessage, 1025),
		pong:       make(chan struct{}),
		deviceId:   input.deviceId,
	}
	go p.read()
	go p.write()
	go p.waitTillClose()
	go p.measureLatency()
	return p
}
