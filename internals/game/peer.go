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

type newPeerInput struct {
	logger     *slog.Logger
	outbox     chan gameMessage
	ctx        context.Context
	deviceId   string
	connection *websocket.Conn
	disconnect chan<- string
}

type peer struct {
	gracePeriod     *time.Timer
	logger          *slog.Logger
	in              chan gameMessage
	out             chan gameMessage
	connection      *websocket.Conn
	id              string
	cancel          context.CancelFunc
	ctx             context.Context
	once            sync.Once
	mu              sync.RWMutex
	ticker          *time.Ticker
	pingAt          *time.Time
	pong            chan struct{}
	deviceId        string
	cancelReadWrite context.CancelFunc
	disconnect      chan<- string
	disonnectedAt   time.Time
}

const (
	WRITE_WAIT   = 10 * time.Second
	PING_PERIOD  = 30 * time.Second
	PONG_WAIT    = 3 * PING_PERIOD
	GRACE_PERIOD = time.Minute * 2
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
func (p *peer) write(ctx context.Context, cancel context.CancelFunc, conn *websocket.Conn) {
	defer conn.Close()
	defer cancel()
	logger := p.logger.With(slog.String("pump", "write"))
	if conn == nil {
		return
	}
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
			p.mu.Lock()
			p.pingAt = new(time.Now())
			p.mu.Unlock()
		case <-ctx.Done():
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

func (p *peer) reattach(conn *websocket.Conn) bool {
	if conn == nil {
		return false
	}

	if err := p.ctx.Err(); err != nil {
		p.logger.Debug("peer already killed")
		return false
	}

	p.cancelReadWrite()
	p.mu.Lock()
	if p.gracePeriod != nil {
		p.gracePeriod.Stop()
		p.gracePeriod = nil
	}
	if p.connection != nil {
		if err := p.connection.Close(); err != nil {
			p.logger.Error("failed to close connection", slog.Any("err", err))
		}
		p.connection = nil
	}
	p.mu.Unlock()

	p.attach(conn)
	return true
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

	if msg.MessageType == MessageTypeBumpTimeout {
		ok := p.bumpGracePeriod(time.Minute * 2)
		if !ok {
			p.cancel()
		}
		return nil
	}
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
		p.cancelReadWrite()
		return errors.New("failed to send message in timeout time")
	default:
		// failed to send message ?
		return nil
	}
}

func (p *peer) getConn() (conn *websocket.Conn) {
	p.mu.Lock()
	defer p.mu.Unlock()
	conn = p.connection
	return
}

func (p *peer) close() error {
	var err error
	p.once.Do(func() {
		defer func() {
			if p.disconnect == nil {
				return
			}

			disconnectTimer := time.NewTimer(time.Second * 10)
			select {
			case p.disconnect <- p.id:
				p.disconnect = nil
				p.id = ""
			case <-disconnectTimer.C:
				return
			default:
				log.Println("failed to disconnect from hub")
			}
		}()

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

func (p *peer) read(ctx context.Context, cancel context.CancelFunc, conn *websocket.Conn) {
	if conn == nil {
		return
	}
	defer p.connectionLost(conn)
	defer cancel()

	logger := p.logger.With(slog.String("pump", "read"))
	conn.SetReadDeadline(time.Now().Add(PONG_WAIT))
	conn.SetPongHandler(func(appData string) error {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.pong <- struct{}{}
		return conn.SetReadDeadline(time.Now().Add(PONG_WAIT))
	})
	for {
		if ctx.Err() != nil {
			logger.Error("context already cancelled")
			return
		}

		kind, rwMsg, err := conn.ReadMessage()
		if err != nil {
			return

		}
		if kind != websocket.TextMessage {
			continue
		}
		var msg gameMessage
		if err := json.Unmarshal(rwMsg, &msg); err != nil {
			p.logger.Error("malfored message", slog.Any("message", rwMsg))
			continue
		}
		msg.SentFrom = p.id
		select {
		case <-ctx.Done():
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
			p.mu.Lock()
			pingAt := p.pingAt
			p.mu.Unlock()
			if pingAt == nil {
				return
			}
			latency := time.Since(*pingAt)
			if latency.Milliseconds() >= 150 {
				if ok := p.sendTo(MessageLatency, map[string]any{
					"rtt": latency.Milliseconds(),
				}); !ok {
					continue
				}
			}
			p.logger.Debug("rtt-latency", slog.Float64("latency", latency.Seconds()))

		}
	}

}

func (p *peer) bumpGracePeriod(duration time.Duration) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.ctx.Err(); err != nil {
		return false
	}

	if p.gracePeriod == nil {
		return false
	}

	if !p.gracePeriod.Stop() {
		return false
	}
	p.gracePeriod.Reset(duration)
	return true
}

func (p *peer) attach(connection *websocket.Conn) {
	p.mu.Lock()
	p.connection = connection

	ctx, cancel := context.WithCancel(p.ctx)
	p.cancelReadWrite = cancel
	p.mu.Unlock()

	go p.read(ctx, cancel, connection)
	go p.write(ctx, cancel, connection)
}

func (p *peer) connectionLost(conn *websocket.Conn) {
	p.mu.Lock()
	if err := p.ctx.Err(); err != nil || p.connection != conn || p.gracePeriod != nil {
		p.mu.Unlock()
		return
	}
	lostConnMsg := gameMessage{
		MessageType: MessageTypeLostConnection,
		Dest:        "*",
		SentFrom:    p.id,
		Content: utils.MustJSON(map[string]any{
			"sent_at":       time.Now(),
			"disconnect_at": time.Now().Add(GRACE_PERIOD).UnixMilli(),
		}),
	}
	p.gracePeriod = time.AfterFunc(GRACE_PERIOD, func() {
		p.mu.Lock()
		defer p.mu.Unlock()

		if err := p.ctx.Err(); err != nil {
			return
		}
		// after two minutes if the connection hasn't been replaced then drop the peer
		if p.connection == conn {
			p.cancel()
			return
		}

	})
	p.mu.Unlock()
	select {
	case p.out <- lostConnMsg:
	case <-p.ctx.Done():
	}

}

func newPeer(input newPeerInput) *peer {
	id := uuid.NewString()
	logger := input.logger.With(slog.String("peer-id", id))
	cancelCtx, cancel := context.WithCancel(input.ctx)
	p := &peer{
		gracePeriod:     nil,
		logger:          logger,
		connection:      nil,
		cancel:          cancel,
		ctx:             cancelCtx,
		mu:              sync.RWMutex{},
		once:            sync.Once{},
		id:              id,
		out:             input.outbox,
		in:              make(chan gameMessage, 1025),
		pong:            make(chan struct{}),
		deviceId:        input.deviceId,
		cancelReadWrite: nil,
		disconnect:      input.disconnect,
	}
	p.attach(input.connection)
	go p.waitTillClose()
	go p.measureLatency()
	return p
}
