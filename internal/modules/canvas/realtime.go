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
	"mfncanvas/internal/platform/observability"
	platformredis "mfncanvas/internal/platform/redis"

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
// 全进程共享单一 *redis.PubSub 连接按房间引用计数动态 Subscribe/Unsubscribe，
// 配合 Redis Hash 维护跨实例在线 Presence，消除每会话建连与上线 hello->peer O(N^2) 广播风暴。
type RealtimeHub struct {
	closed   bool
	readers  sync.WaitGroup
	handlers sync.WaitGroup
	mu       sync.Mutex
	rooms    map[string]map[string]*RealtimeSession
	// invalidateAt 记录每个房间最近一次 invalidate 广播时间，用于合并租约续期通知。
	invalidateAt     map[string]time.Time
	invalidateWindow time.Duration
	lastPruneAt      time.Time
	nowFn            func() time.Time
	redis            *redis.Client
	id               string
	connObserver     func(delta int)

	// subMu 串行化共享 PubSub 的 Subscribe/Unsubscribe 与初始化/关闭；严禁在持有 h.mu 时申请 subMu。
	subMu             sync.Mutex
	pubsub            *redis.PubSub
	subscribedRooms   map[string]int
	roomReady         map[string]chan struct{}
	dispatcherStarted bool
	hubCtx            context.Context
	hubCancel         context.CancelFunc
	// dispatchFn 仅用于白盒单测注入自定义分派函数（如模拟 panic 恢复），生产恒为 nil。
	dispatchFn func()
}

type RealtimeSession struct {
	hub    *RealtimeHub
	room   string
	peer   CanvasPresence
	mu     sync.Mutex
	Events chan RealtimeEvent
	ctx    context.Context
	cancel context.CancelFunc
	once   sync.Once
}

// realtimeLeaseRenewCoalesce 是租约续期通知的最小广播间隔：续期本身不改变所有权，
// 但长期编辑需要让其他窗口的租约有效期投影保持新鲜；窗口内的多次续期合并为一次 invalidate。
const (
	realtimeLeaseRenewCoalesce      = 15 * time.Second
	realtimeInvalidatePruneInterval = time.Minute
	realtimeInvalidateMaxEntries    = 4096
	realtimePresenceHashTTL         = 120 * time.Second
	realtimePresenceStaleThreshold  = 90 * time.Second
	realtimeDispatchRetryDelay      = 100 * time.Millisecond
)

// NewRealtimeHub 强制依赖 Redis：多实例房间订阅、在线状态 Hash 与设备编号租约均通过 Redis 协调，
// 不再保留单机内存兜底，避免集群部署时出现跨实例事件丢失。
func NewRealtimeHub(client *redis.Client) (*RealtimeHub, error) {
	if client == nil {
		return nil, errors.New("画布实时服务需要 Redis 客户端")
	}
	hubCtx, hubCancel := context.WithCancel(context.Background())
	return &RealtimeHub{
		rooms:            make(map[string]map[string]*RealtimeSession),
		invalidateAt:     make(map[string]time.Time),
		invalidateWindow: realtimeLeaseRenewCoalesce,
		nowFn:            time.Now,
		redis:            client,
		id:               kernel.NewID(),
		subscribedRooms:  make(map[string]int),
		roomReady:        make(map[string]chan struct{}),
		hubCtx:           hubCtx,
		hubCancel:        hubCancel,
	}, nil
}

func realtimeRoom(ownerKey, canvasID string) string {
	return platformredis.Key(
		"canvas",
		"realtime",
		"v1",
		base64.RawURLEncoding.EncodeToString([]byte(ownerKey)),
		base64.RawURLEncoding.EncodeToString([]byte(canvasID)),
	)
}

func realtimePresenceKey(room string) string {
	return platformredis.Key("canvas", "presence", "v1", room)
}

// SetConnectionObserver 注册活跃实时连接增减观察者（+1 建立，-1 关闭），供 Prometheus 指标实时采集。
func (h *RealtimeHub) SetConnectionObserver(fn func(delta int)) {
	if h == nil {
		return
	}
	h.mu.Lock()
	h.connObserver = fn
	h.mu.Unlock()
}

// ActiveConnectionCount 返回本实例当前活跃的实时房间连接总数。
func (h *RealtimeHub) ActiveConnectionCount() int {
	if h == nil {
		return 0
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	total := 0
	for _, room := range h.rooms {
		total += len(room)
	}
	return total
}

func (h *RealtimeHub) isClosed() bool {
	h.mu.Lock()
	closed := h.closed
	h.mu.Unlock()
	return closed
}

// acquireRoomSubscription 为 room 增加订阅引用计数，0->1 时在全进程共享 PubSub 上执行 Subscribe。
// 返回值 needStartDispatcher 指示调用方（Open）是否需要启动唯一分派协程，readyCh 用于等待 Redis 订阅确认帧。
func (h *RealtimeHub) acquireRoomSubscription(ctx context.Context, room string) (readyCh <-chan struct{}, needStartDispatcher bool, err error) {
	h.subMu.Lock()
	defer h.subMu.Unlock()
	if h.isClosed() || h.hubCtx.Err() != nil {
		return nil, false, context.Canceled
	}
	if h.pubsub == nil {
		h.pubsub = h.redis.Subscribe(h.hubCtx)
	}
	if h.subscribedRooms[room] == 0 {
		ch := make(chan struct{})
		h.roomReady[room] = ch
		subCtx, stop := context.WithTimeout(ctx, 3*time.Second)
		subErr := h.pubsub.Subscribe(subCtx, room)
		stop()
		if subErr != nil {
			delete(h.roomReady, room)
			return nil, false, subErr
		}
		h.subscribedRooms[room] = 1
		readyCh = ch
	} else {
		h.subscribedRooms[room]++
		readyCh = h.roomReady[room]
	}
	if !h.dispatcherStarted {
		h.dispatcherStarted = true
		needStartDispatcher = true
		h.readers.Add(1)
	}
	return readyCh, needStartDispatcher, nil
}

// releaseRoomSubscription 为 room 减少订阅引用计数，1->0 时在 h.subMu 锁内对共享 PubSub 执行 Unsubscribe（1s 上限），
// 与 acquireRoomSubscription 的 0->1 Subscribe 严格串行化，彻底消除退订误杀并发新订阅的竞态。
func (h *RealtimeHub) releaseRoomSubscription(room string) {
	h.subMu.Lock()
	defer h.subMu.Unlock()
	count := h.subscribedRooms[room]
	if count <= 0 {
		return
	}
	if count > 1 {
		h.subscribedRooms[room] = count - 1
		return
	}
	delete(h.subscribedRooms, room)
	delete(h.roomReady, room)
	if h.pubsub != nil {
		unsubCtx, cancel := kernel.BoundedContext(time.Second)
		_ = h.pubsub.Unsubscribe(unsubCtx, room)
		cancel()
	}
}

func (h *RealtimeHub) markRoomSubscribed(room string) {
	h.subMu.Lock()
	ch, ok := h.roomReady[room]
	if ok {
		delete(h.roomReady, room)
	}
	h.subMu.Unlock()
	if ok && ch != nil {
		close(ch)
	}
}

func (h *RealtimeHub) Open(ctx context.Context, ownerKey, canvasID string) (*RealtimeSession, []CanvasPresence, error) {
	sessionCtx, cancel := context.WithCancel(ctx)
	s := &RealtimeSession{
		hub:    h,
		room:   realtimeRoom(ownerKey, canvasID),
		peer:   CanvasPresence{ID: kernel.NewID(), UpdatedAt: h.now().UnixMilli()},
		Events: make(chan RealtimeEvent, 128),
		ctx:    sessionCtx,
		cancel: cancel,
	}
	// 先确保共享 PubSub 订阅就绪并拿到 Redis 设备编号，失败时不把半初始化会话放进本地房间表。
	readyCh, needStartDispatcher, err := h.acquireRoomSubscription(sessionCtx, s.room)
	if err != nil {
		cancel()
		return nil, nil, err
	}
	if needStartDispatcher {
		go h.dispatchLoop()
	}
	if readyCh != nil {
		waitCtx, stop := context.WithTimeout(sessionCtx, 3*time.Second)
		select {
		case <-readyCh:
			stop()
		case <-h.hubCtx.Done():
			stop()
			cancel()
			h.releaseRoomSubscription(s.room)
			return nil, nil, context.Canceled
		case <-waitCtx.Done():
			stop()
			cancel()
			h.releaseRoomSubscription(s.room)
			return nil, nil, waitCtx.Err()
		}
	}
	if err := s.claimDeviceNumber(); err != nil {
		cancel()
		h.releaseRoomSubscription(s.room)
		return nil, nil, err
	}
	h.mu.Lock()
	closed := h.closed
	if closed || len(h.rooms[s.room]) >= 64 {
		h.mu.Unlock()
		cancel()
		s.releaseDeviceNumber()
		h.releaseRoomSubscription(s.room)
		if closed {
			return nil, nil, context.Canceled
		}
		return nil, nil, errors.New("此画布打开的窗口过多")
	}
	if h.rooms[s.room] == nil {
		h.rooms[s.room] = make(map[string]*RealtimeSession)
	}
	h.rooms[s.room][s.peer.ID] = s
	observer := h.connObserver
	h.mu.Unlock()
	if observer != nil {
		observer(1)
	}

	peer := s.Snapshot()
	if err := s.savePresence(peer); err != nil {
		slog.Warn("写入画布在线状态 Hash 失败，将回退本地快照", "error", err)
	}
	peers := h.loadRoomPresence(s.room, peer)
	// 仅广播单条轻量 peer 加入事件，彻底取消上线 hello->peer 全员回波风暴。
	h.publish(s.room, RealtimeEvent{Type: "peer", Peer: &peer})
	return s, peers, nil
}

// loadRoomPresence 从 Redis Hash（canvas:presence:v1:<room>）读取跨实例在线列表，
// 自动过滤并清理已超时的僵尸条目，始终包含当前刚加入的 self 快照。
func (h *RealtimeHub) loadRoomPresence(room string, self CanvasPresence) []CanvasPresence {
	ctx, cancel := kernel.BoundedContext(2 * time.Second)
	defer cancel()
	key := realtimePresenceKey(room)
	entries, err := h.redis.HGetAll(ctx, key).Result()
	if err != nil {
		slog.Warn("读取画布在线状态 Hash 失败，回退本地房间快照", "error", err)
		return h.localRoomPeers(room, self)
	}
	cutoffMs := h.now().Add(-realtimePresenceStaleThreshold).UnixMilli()
	peers := make([]CanvasPresence, 0, len(entries)+1)
	var staleFields []string
	seenSelf := false
	for field, raw := range entries {
		if field == self.ID {
			peers = append(peers, self)
			seenSelf = true
			continue
		}
		var item CanvasPresence
		if json.Unmarshal([]byte(raw), &item) != nil || item.ID == "" || (item.UpdatedAt > 0 && item.UpdatedAt < cutoffMs) {
			staleFields = append(staleFields, field)
			continue
		}
		peers = append(peers, item)
	}
	if !seenSelf {
		peers = append(peers, self)
	}
	if len(staleFields) > 0 {
		cleanCtx, cleanCancel := kernel.BoundedContext(time.Second)
		_ = h.redis.HDel(cleanCtx, key, staleFields...).Err()
		cleanCancel()
	}
	return peers
}

func (h *RealtimeHub) localRoomPeers(room string, self CanvasPresence) []CanvasPresence {
	h.mu.Lock()
	defer h.mu.Unlock()
	peers := make([]CanvasPresence, 0, len(h.rooms[room])+1)
	seenSelf := false
	for _, existing := range h.rooms[room] {
		snap := existing.Snapshot()
		if snap.ID == self.ID {
			seenSelf = true
		}
		peers = append(peers, snap)
	}
	if !seenSelf {
		peers = append(peers, self)
	}
	return peers
}

// Changed 立即广播 invalidate（文档写入、acquire/release 等需要其他窗口刷新状态）。
func (h *RealtimeHub) Changed(ownerKey, canvasID string) {
	room := realtimeRoom(ownerKey, canvasID)
	h.recordInvalidate(room, true)
	h.publish(room, RealtimeEvent{Type: "invalidate"})
}

// LeaseRenewed 广播可合并的租约续期 invalidate：同一房间在合并窗口内最多广播一次，避免 5 秒心跳放大轮询。
func (h *RealtimeHub) LeaseRenewed(ownerKey, canvasID string) {
	room := realtimeRoom(ownerKey, canvasID)
	if !h.recordInvalidate(room, false) {
		return
	}
	h.publish(room, RealtimeEvent{Type: "invalidate"})
}

func (h *RealtimeHub) now() time.Time {
	if h.nowFn != nil {
		return h.nowFn()
	}
	return time.Now()
}

func (h *RealtimeHub) recordInvalidate(room string, force bool) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	now := h.now()
	h.pruneInvalidateAtLocked(now)
	if !force && h.invalidateWindow > 0 {
		if last, ok := h.invalidateAt[room]; ok && now.Sub(last) < h.invalidateWindow {
			return false
		}
	}
	if h.invalidateWindow > 0 {
		h.invalidateAt[room] = now
	}
	return true
}

// pruneInvalidateAtLocked 惰性回收已过期的 invalidateAt 条目：多实例部署下 HTTP 写入可能落到
// 无本地 SSE 订阅的实例，通过 TTL + 上限淘汰确保内存严格有界。
func (h *RealtimeHub) pruneInvalidateAtLocked(now time.Time) {
	if len(h.invalidateAt) == 0 {
		return
	}
	ttl := h.invalidateWindow
	if ttl <= 0 {
		clear(h.invalidateAt)
		h.lastPruneAt = now
		return
	}
	needPrune := len(h.invalidateAt) >= realtimeInvalidateMaxEntries ||
		h.lastPruneAt.IsZero() || now.Sub(h.lastPruneAt) >= realtimeInvalidatePruneInterval
	if !needPrune {
		return
	}
	for key, recordedAt := range h.invalidateAt {
		if now.Sub(recordedAt) >= ttl {
			delete(h.invalidateAt, key)
		}
	}
	h.lastPruneAt = now
	// 突发超高基数时仍超过上限：优先清理无本地活跃会话的条目，防止 map 无界增长。
	if len(h.invalidateAt) >= realtimeInvalidateMaxEntries {
		for key := range h.invalidateAt {
			if len(h.rooms[key]) == 0 {
				delete(h.invalidateAt, key)
				if len(h.invalidateAt) < realtimeInvalidateMaxEntries {
					break
				}
			}
		}
	}
}

func (h *RealtimeHub) deliver(room string, event RealtimeEvent) {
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

// dispatchLoop 在单一分派协程中消费全进程共享 PubSub 消息并路由到本地对应房间的全部会话；
// 发生意外 panic 时由 observability.RecoverGoroutine 安全捕获并按短退避自愈直至 hubCtx 取消。
func (h *RealtimeHub) dispatchLoop() {
	defer h.readers.Done()
	for h.hubCtx.Err() == nil {
		func() {
			defer observability.RecoverGoroutine("canvas_realtime", nil)
			if h.dispatchFn != nil {
				h.dispatchFn()
				return
			}
			h.runDispatchOnce()
		}()
		if h.hubCtx.Err() != nil {
			return
		}
		timer := time.NewTimer(realtimeDispatchRetryDelay)
		select {
		case <-h.hubCtx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func (h *RealtimeHub) runDispatchOnce() {
	h.subMu.Lock()
	ps := h.pubsub
	h.subMu.Unlock()
	if ps == nil {
		return
	}
	for h.hubCtx.Err() == nil {
		raw, err := ps.Receive(h.hubCtx)
		if err != nil {
			return
		}
		switch msg := raw.(type) {
		case *redis.Subscription:
			if msg.Kind == "subscribe" {
				h.markRoomSubscribed(msg.Channel)
			}
		case *redis.Message:
			var event realtimeEnvelope
			if json.Unmarshal([]byte(msg.Payload), &event) != nil || event.Source == h.id {
				continue
			}
			h.deliver(msg.Channel, event.RealtimeEvent)
		}
	}
}

// Close 先封闭入会、释放全部会话并等待所有活跃 WS handler 协程完全退出，
// 再关闭共享 PubSub 连接并等待单一分派协程退出，确保关停时绝不在 WS handler 仍访问 Redis/DB 前释放底层连接。
func (h *RealtimeHub) Close() {
	h.mu.Lock()
	h.closed = true
	clear(h.invalidateAt)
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
	h.handlers.Wait()
	h.subMu.Lock()
	h.hubCancel()
	ps := h.pubsub
	h.pubsub = nil
	clear(h.subscribedRooms)
	clear(h.roomReady)
	h.subMu.Unlock()
	if ps != nil {
		_ = ps.Close()
	}
	h.readers.Wait()
}

// TrackHandler 在 hub 未关闭时登记一个活跃 WebSocket handler 协程并返回幂等释放函数；
// 若 hub 已进入关闭状态则返回 nil，调用方应立即中止建连并关闭会话。
func (s *RealtimeSession) TrackHandler() func() {
	if s == nil || s.hub == nil {
		return nil
	}
	h := s.hub
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return nil
	}
	h.handlers.Add(1)
	h.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(h.handlers.Done)
	}
}

func (s *RealtimeSession) ID() string               { return s.peer.ID }
func (s *RealtimeSession) Done() <-chan struct{}    { return s.ctx.Done() }
func (s *RealtimeSession) Snapshot() CanvasPresence { s.mu.Lock(); defer s.mu.Unlock(); return s.peer }

func (s *RealtimeSession) savePresence(peer CanvasPresence) error {
	raw, err := json.Marshal(peer)
	if err != nil {
		return err
	}
	ctx, cancel := kernel.BoundedContext(time.Second)
	defer cancel()
	key := realtimePresenceKey(s.room)
	pipe := s.hub.redis.Pipeline()
	pipe.HSet(ctx, key, peer.ID, raw)
	pipe.Expire(ctx, key, realtimePresenceHashTTL)
	_, err = pipe.Exec(ctx)
	return err
}

func (s *RealtimeSession) deletePresence() {
	ctx, cancel := kernel.BoundedContext(time.Second)
	defer cancel()
	if err := s.hub.redis.HDel(ctx, realtimePresenceKey(s.room), s.peer.ID).Err(); err != nil {
		slog.Warn("删除画布在线状态 Hash 失败，将随 TTL 自动过期", "error", err)
	}
}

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
	s.peer.Cursor, s.peer.Drag, s.peer.UpdatedAt = cursor, drag, s.hub.now().UnixMilli()
	peer := s.peer
	s.mu.Unlock()
	_ = s.savePresence(peer)
	s.hub.publish(s.room, RealtimeEvent{Type: "peer", Peer: &peer})
	return nil
}

func (s *RealtimeSession) Heartbeat() bool {
	if !s.renewDeviceNumber() {
		s.cancel()
		return false
	}
	s.mu.Lock()
	s.peer.UpdatedAt = s.hub.now().UnixMilli()
	peer := s.peer
	s.mu.Unlock()
	_ = s.savePresence(peer)
	s.hub.publish(s.room, RealtimeEvent{Type: "peer", Peer: &peer})
	return true
}

func (s *RealtimeSession) Close() {
	s.once.Do(func() {
		s.cancel()
		s.deletePresence()
		s.releaseDeviceNumber()
		s.hub.mu.Lock()
		delete(s.hub.rooms[s.room], s.peer.ID)
		if len(s.hub.rooms[s.room]) == 0 {
			delete(s.hub.rooms, s.room)
			delete(s.hub.invalidateAt, s.room)
		}
		observer := s.hub.connObserver
		s.hub.mu.Unlock()
		if observer != nil {
			observer(-1)
		}
		s.hub.releaseRoomSubscription(s.room)
		s.hub.publish(s.room, RealtimeEvent{Type: "leave", PeerID: s.peer.ID})
	})
}
