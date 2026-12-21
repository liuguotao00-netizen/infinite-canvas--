package canvas

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"sync"
	"time"

	"mfncanvas/internal/platform/kernel"

	"github.com/redis/go-redis/v9"
)

type PresencePoint struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

type PresenceNode struct {
	ID string `json:"id"`
	PresencePoint
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

type CanvasPresence struct {
	ID        string         `json:"id"`
	Number    int            `json:"number"`
	Cursor    *PresencePoint `json:"cursor"`
	Drag      []PresenceNode `json:"drag"`
	UpdatedAt int64          `json:"updatedAt"`
}

type RealtimeEvent struct {
	Type   string          `json:"type"`
	Peer   *CanvasPresence `json:"peer,omitempty"`
	PeerID string          `json:"peerId,omitempty"`
}

type realtimeEnvelope struct {
	RealtimeEvent
	Source string `json:"source"`
}

// RealtimeHub 画布实时房间。光标与拖拽预览不入库。
type RealtimeHub struct {
	closed  bool
	readers sync.WaitGroup
	mu      sync.Mutex
	rooms   map[string]map[string]*RealtimeSession
	redis   *redis.Client
	id      string
}

type RealtimeSession struct {
	hub    *RealtimeHub
	room   string
	peer   CanvasPresence
	mu     sync.Mutex
	Events chan RealtimeEvent
	ctx    context.Context
	cancel context.CancelFunc
	pubsub *redis.PubSub
	once   sync.Once
}

// NewRealtimeHub 强制依赖 Redis：多实例房间订阅与设备编号租约都通过 Redis 协调，
// 不再保留单机内存兜底，避免集群部署时出现跨实例事件丢失。
func NewRealtimeHub(client *redis.Client) (*RealtimeHub, error) {
	if client == nil {
		return nil, errors.New("画布实时服务需要 Redis 客户端")
	}
	return &RealtimeHub{rooms: make(map[string]map[string]*RealtimeSession), redis: client, id: kernel.NewID()}, nil
}

func realtimeRoom(ownerKey, canvasID string) string {
	return "canvas:realtime:v1:" + base64.RawURLEncoding.EncodeToString([]byte(ownerKey)) + ":" + base64.RawURLEncoding.EncodeToString([]byte(canvasID))
}

func (h *RealtimeHub) Open(ctx context.Context, ownerKey, canvasID string) (*RealtimeSession, []CanvasPresence, error) {
	ctx, cancel := context.WithCancel(ctx)
	s := &RealtimeSession{hub: h, room: realtimeRoom(ownerKey, canvasID), peer: CanvasPresence{ID: kernel.NewID(), UpdatedAt: time.Now().UnixMilli()}, Events: make(chan RealtimeEvent, 128), ctx: ctx, cancel: cancel}
	// 先建立房间订阅并拿到 Redis 设备编号，失败时不把半初始化会话放进本地房间表。
	s.pubsub = h.redis.Subscribe(ctx, s.room)
	ready, stop := context.WithTimeout(ctx, 3*time.Second)
	_, err := s.pubsub.Receive(ready)
	stop()
	if err != nil {
		cancel()
		_ = s.pubsub.Close()
		return nil, nil, err
	}
	if err := s.claimDeviceNumber(); err != nil {
		cancel()
		_ = s.pubsub.Close()
		return nil, nil, err
	}
	h.mu.Lock()
	closed := h.closed
	if closed || len(h.rooms[s.room]) >= 64 {
		h.mu.Unlock()
		cancel()
		_ = s.pubsub.Close()
		s.releaseDeviceNumber()
		if closed {
			return nil, nil, context.Canceled
		}
		return nil, nil, errors.New("此画布打开的窗口过多")
	}
	if h.rooms[s.room] == nil {
		h.rooms[s.room] = make(map[string]*RealtimeSession)
	}
	peers := make([]CanvasPresence, 0, len(h.rooms[s.room])+1)
	for _, existing := range h.rooms[s.room] {
		peers = append(peers, existing.Snapshot())
	}
	h.rooms[s.room][s.peer.ID] = s
	peers = append(peers, s.Snapshot())
	h.readers.Add(1)
	h.mu.Unlock()
	go s.receive()
	peer := s.Snapshot()
	h.publish(s.room, RealtimeEvent{Type: "peer", Peer: &peer})
	h.publish(s.room, RealtimeEvent{Type: "hello", PeerID: peer.ID})
	return s, peers, nil
}

func (h *RealtimeHub) Changed(ownerKey, canvasID string) {
	h.publish(realtimeRoom(ownerKey, canvasID), RealtimeEvent{Type: "invalidate"})
}

func (h *RealtimeHub) deliver(room string, event RealtimeEvent) {
	if event.Type == "hello" {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, session := range h.rooms[room] {
		select {
		case session.Events <- event:
		default:
			session.cancel()
		}
	}
}

func (h *RealtimeHub) publish(room string, event RealtimeEvent) {
	// 本地会话立即投递；Redis 只负责把事件扇出到其他实例，避免重复消费本实例消息。
	h.deliver(room, event)
	data, err := json.Marshal(realtimeEnvelope{RealtimeEvent: event, Source: h.id})
	if err != nil {
		return
	}
	ctx, cancel := kernel.BoundedContext(time.Second)
	defer cancel()
	if err := h.redis.Publish(ctx, room, data).Err(); err != nil {
		slog.Warn("画布实时通知发送失败，客户端将通过状态校验恢复", "error", err)
	}
}

// Close 先封闭入会，再在锁外释放订阅和设备租约，最后等待所有接收协程。
func (h *RealtimeHub) Close() {
	h.mu.Lock()
	h.closed = true
	var sessions []*RealtimeSession
	for _, room := range h.rooms {
		for _, s := range room {
			sessions = append(sessions, s)
		}
	}
	h.mu.Unlock()
	for _, s := range sessions {
		s.Close()
	}
	h.readers.Wait()
}
func (s *RealtimeSession) receive() {
	defer s.hub.readers.Done()
	for {
		message, err := s.pubsub.ReceiveMessage(s.ctx)
		if err != nil {
			s.cancel()
			return
		}
		var event realtimeEnvelope
		if json.Unmarshal([]byte(message.Payload), &event) != nil || event.Source == s.hub.id {
			continue
		}
		if event.Type == "hello" {
			peer := s.Snapshot()
			s.hub.publish(s.room, RealtimeEvent{Type: "peer", Peer: &peer})
			continue
		}
		select {
		case s.Events <- event.RealtimeEvent:
		case <-s.ctx.Done():
			return
		default:
			s.cancel()
			return
		}
	}
}

func (s *RealtimeSession) ID() string               { return s.peer.ID }
func (s *RealtimeSession) Done() <-chan struct{}    { return s.ctx.Done() }
func (s *RealtimeSession) Snapshot() CanvasPresence { s.mu.Lock(); defer s.mu.Unlock(); return s.peer }

func validPresenceNumber(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0) && math.Abs(value) <= 1e8
}

func (s *RealtimeSession) Update(cursor *PresencePoint, drag []PresenceNode) error {
	if cursor != nil && (!validPresenceNumber(cursor.X) || !validPresenceNumber(cursor.Y)) {
		return errors.New("光标坐标无效")
	}
	if len(drag) > 100 {
		return errors.New("拖拽预览节点过多")
	}
	seen := make(map[string]bool, len(drag))
	for _, node := range drag {
		if node.ID == "" || len(node.ID) > 160 || seen[node.ID] || !validPresenceNumber(node.X) || !validPresenceNumber(node.Y) || !validPresenceNumber(node.Width) || !validPresenceNumber(node.Height) || node.Width <= 0 || node.Height <= 0 {
			return errors.New("拖拽预览无效")
		}
		seen[node.ID] = true
	}
	s.mu.Lock()
	s.peer.Cursor, s.peer.Drag, s.peer.UpdatedAt = cursor, drag, time.Now().UnixMilli()
	peer := s.peer
	s.mu.Unlock()
	s.hub.publish(s.room, RealtimeEvent{Type: "peer", Peer: &peer})
	return nil
}

func (s *RealtimeSession) Heartbeat() bool {
	if !s.renewDeviceNumber() {
		s.cancel()
		return false
	}
	s.mu.Lock()
	s.peer.UpdatedAt = time.Now().UnixMilli()
	peer := s.peer
	s.mu.Unlock()
	s.hub.publish(s.room, RealtimeEvent{Type: "peer", Peer: &peer})
	return true
}

func (s *RealtimeSession) Close() {
	s.once.Do(func() {
		s.cancel()
		if s.pubsub != nil {
			_ = s.pubsub.Close()
		}
		s.releaseDeviceNumber()
		s.hub.mu.Lock()
		delete(s.hub.rooms[s.room], s.peer.ID)
		if len(s.hub.rooms[s.room]) == 0 {
			delete(s.hub.rooms, s.room)
		}
		s.hub.mu.Unlock()
		s.hub.publish(s.room, RealtimeEvent{Type: "leave", PeerID: s.peer.ID})
	})
}
