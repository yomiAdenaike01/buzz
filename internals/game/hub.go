package game

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"golang.org/x/sync/errgroup"
)

type hub struct {
	logger      *slog.Logger
	id          string
	handler     func(msg gameMessage)
	ctx         context.Context
	connections map[string]*peer
	in          chan gameMessage
	out         chan gameMessage
	once        sync.Once
	mu          sync.Mutex
}

func (h *hub) broadcast(msg gameMessage) error {
	for _, peer := range h.connections {
		if msg.Dest == DestNotSender && peer.id == msg.SentFrom {
			continue
		}
		if err := peer.send(msg); err != nil {
			if err := peer.close(); err != nil {
				return err
			}
		}
	}
	return nil
}

func (h *hub) getPeer(id string) *peer {
	h.mu.Lock()
	peer, ok := h.connections[id]
	h.mu.Unlock()
	if !ok {
		return nil
	}
	return peer
}
func (h *hub) foward(msg gameMessage) error {
	h.logger.Debug("fowarding message", slog.Any("message", msg))
	if h.ctx.Err() != nil {
		return h.ctx.Err()
	}
	h.mu.Lock()
	connections := h.connections
	h.mu.Unlock()
	if msg.Dest == DestAll || msg.Dest == DestNotSender {
		return h.broadcast(msg)
	}
	peer, ok := connections[msg.Dest]
	if !ok {
		return nil
	}
	if err := peer.send(msg); err != nil {
		return err
	}
	return nil
}

func (h *hub) remove(pid string) bool {
	h.logger.Debug("removing peer", slog.String("id", pid))
	h.mu.Lock()
	delete(h.connections, pid)
	h.mu.Unlock()
	return true
}

func (h *hub) read() {
	h.logger.Debug("starting read loop")
	for {
		select {
		case <-h.ctx.Done():
			return
		case msg, ok := <-h.in:
			if !ok {
				return
			}
			if err := h.foward(msg); err != nil {
				h.logger.Error("failed to foward message", slog.Any("err", err))
			}
		}
	}
}

func (h *hub) write() {
	h.logger.Debug("starting write loop")
	for {
		select {
		case <-h.ctx.Done():
			return
		case msg := <-h.out:
			h.handler(msg)
		}
	}
}

func (h *hub) subscribe(connection *websocket.Conn) *peer {
	peer := newPeer(h.logger, h.in, h.ctx, connection)
	h.mu.Lock()
	h.connections[peer.id] = peer
	h.mu.Unlock()
	h.logger.Debug("successfully registered peer", slog.String("peer-id", peer.id))
	return peer
}
func (h *hub) Handler(handler func(g gameMessage)) {
	h.handler = handler
}

func (h *hub) destory() bool {
	h.once.Do(func() {
		timeout, cancel := context.WithTimeout(context.Background(), time.Second*30)
		defer cancel()
		h.mu.Lock()
		defer h.mu.Unlock()
		group, _ := errgroup.WithContext(timeout)
		errors := sync.Map{}
		group.SetLimit(20)
		for _, peer := range h.connections {
			group.Go(func() error {
				defer func() {
					delete(h.connections, peer.id)
				}()
				if err := peer.close(); err != nil {
					errors.Store(peer.id, err)
				}
				return nil
			})

		}
		group.Wait()
		errors.Range(func(key, value any) bool {
			peerId, ok := key.(string)
			if !ok {
				return true
			}
			h.logger.Error("failed to close peer connection", slog.String("peer-id", peerId), slog.Any("err", value))
			return true
		})
		errors.Clear()
	})
	return true

}

func (h *hub) waitForDestory() {
	<-h.ctx.Done()
	h.destory()

}

func newHub(ctx context.Context, out chan gameMessage) (h *hub) {
	id := uuid.NewString()
	logger := slog.Default().With(slog.String("hub-id", id))
	logger.Debug("creating new hub")
	h = &hub{
		logger:      logger,
		handler:     nil,
		ctx:         ctx,
		connections: map[string]*peer{},
		out:         out,
		once:        sync.Once{},
		in:          make(chan gameMessage, 256),
		id:          id,
	}

	go h.read()
	go h.write()
	go h.waitForDestory()
	return
}
