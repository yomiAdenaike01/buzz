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
	ctx         context.Context
	connections map[string]*peer
	in          chan gameMessage
	out         chan gameMessage
	once        sync.Once
	disconnect  chan string
	mu          sync.Mutex
}

func (h *hub) broadcast(msg gameMessage) error {
	h.logger.Debug("broadcasting message", slog.Any("destination", msg.Dest))
	h.mu.Lock()
	defer h.mu.Unlock()

	for _, peer := range h.connections {
		if msg.Dest == DestNotSender && peer.id == msg.SentFrom {
			h.logger.Debug("skipping send",
				slog.String("dest", msg.Dest),
				slog.String("peer-id", peer.id),
				slog.String("sent-from", msg.SentFrom),
			)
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
	if h.ctx.Err() != nil {
		return h.ctx.Err()
	}
	if msg.Dest == DestAll || msg.Dest == DestNotSender {
		return h.broadcast(msg)
	}
	h.mu.Lock()
	peer, ok := h.connections[msg.Dest]
	defer h.mu.Unlock()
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
	if peer, ok := h.connections[pid]; ok {
		peer.cancel()
	}
	delete(h.connections, pid)
	h.mu.Unlock()
	select {
	case h.out <- gameMessage{
		MessageType: MessageTypePlayerRemoved,
	}:
	default:
		return false
	}

	return true
}

func (h *hub) read() {
	h.logger.Debug("starting read loop")
	for {
		select {
		case peerid, ok := <-h.disconnect:
			if !ok {
				return
			}
			if ok := h.remove(peerid); !ok {
				h.logger.Error("failed to remove peer", slog.String("peer-id", peerid))
			}
		case <-h.ctx.Done():
			return
		case peerId, ok := <-h.disconnect:
			if !ok {
				return
			}
			h.remove(peerId)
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

func (h *hub) findOrCreatePeer(deviceId string, connection *websocket.Conn) (p *peer, exists bool) {
	if connection == nil {
		return nil, false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, peer := range h.connections {
		if peer.deviceId != deviceId {
			continue
		}
		ok := peer.reattach(connection)
		if !ok {
			break
		}
		return peer, true

	}
	if p == nil {
		p = newPeer(newPeerInput{
			logger:     h.logger,
			ctx:        h.ctx,
			disconnect: h.disconnect,
			connection: connection,
			outbox:     h.out,
			deviceId:   deviceId,
		})
		return p, false
	}
	return
}
func (h *hub) subscribe(deviceId string, connection *websocket.Conn) (*peer, bool) {
	peer, exists := h.findOrCreatePeer(deviceId, connection)
	if !exists {
		h.mu.Lock()
		h.connections[peer.id] = peer
		h.mu.Unlock()
		h.logger.Debug("successfully registered peer", slog.String("peer-id", peer.id))
		return peer, false
	}

	h.logger.Debug("reonnected peer", slog.String("peer-id", peer.id))
	return peer, true
}
func (h *hub) destory() bool {
	h.once.Do(func() {
		timeout, cancel := context.WithTimeout(context.Background(), time.Second*30)
		defer cancel()
		group, _ := errgroup.WithContext(timeout)
		errors := sync.Map{}
		group.SetLimit(20)
		h.mu.Lock()
		peers := h.connections
		h.connections = map[string]*peer{}
		h.mu.Unlock()
		for _, peer := range peers {
			group.Go(func() error {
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
		ctx:         ctx,
		connections: map[string]*peer{},
		out:         out,
		once:        sync.Once{},
		in:          make(chan gameMessage, 256),
		id:          id,
		disconnect:  make(chan string, 250),
	}

	go h.read()
	go h.waitForDestory()
	return
}
