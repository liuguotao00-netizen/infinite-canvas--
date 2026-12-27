package canvas

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/observability"
)

func newTestRealtimeHub(t *testing.T) *RealtimeHub {
	t.Helper()
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	hub, err := NewRealtimeHub(client)
	if err != nil {
		t.Fatal(err)
	}
	return hub
}

func TestRealtimeHubRoomKeyUsesOwnerKey(t *testing.T) {
	hub := newTestRealtimeHub(t)
	ctx := context.Background()
	personal, _, err := hub.Open(ctx, "user-a", "canvas-1")
	if err != nil {
		t.Fatal(err)
	}
	defer personal.Close()
	_, otherOwnerPeers, err := hub.Open(ctx, "user-b", "canvas-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(otherOwnerPeers) != 1 {
		t.Fatalf("other owner peers = %d", len(otherOwnerPeers))
	}
	same, samePeers, err := hub.Open(ctx, "user-a", "canvas-1")
	if err != nil {
		t.Fatal(err)
	}
	defer same.Close()
	if len(samePeers) != 2 {
		t.Fatalf("same owner peers = %d", len(samePeers))
	}
	hub.Changed("user-a", "canvas-1")
	deadline := time.After(time.Second)
	for {
		select {
		case event := <-personal.Events:
			if event.Type == "invalidate" {
				return
			}
		case <-deadline:
			t.Fatal("expected invalidate")
		}
	}
}

func TestRealtimeLeaseRenewCoalescesInvalidate(t *testing.T) {
	hub := newTestRealtimeHub(t)
	hub.invalidateWindow = time.Hour
	session, _, err := hub.Open(context.Background(), "u-coalesce", "c-coalesce")
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	for {
		select {
		case <-session.Events:
			continue
		default:
		}
		break
	}
	wait := func() bool {
		select {
		case event := <-session.Events:
			return event.Type == "invalidate"
		case <-time.After(time.Second):
			return false
		}
	}
	hub.LeaseRenewed("u-coalesce", "c-coalesce")
	if !wait() {
		t.Fatal("first renew outside window must broadcast invalidate")
	}
	hub.LeaseRenewed("u-coalesce", "c-coalesce")
	select {
	case event := <-session.Events:
		t.Fatalf("renew inside coalesce window must not broadcast: %+v", event)
	default:
	}
	// 直接回拨最近广播时间模拟合并窗口过期，避免依赖真实等待时长。
	room := realtimeRoom("u-coalesce", "c-coalesce")
	hub.mu.Lock()
	hub.invalidateAt[room] = time.Now().Add(-2 * time.Hour)
	hub.mu.Unlock()
	hub.LeaseRenewed("u-coalesce", "c-coalesce")
	if !wait() {
		t.Fatal("renew after coalesce window must broadcast invalidate")
	}
	// Changed（acquire/release/文档变更）始终立即广播，不受续期合并窗口影响。
	hub.Changed("u-coalesce", "c-coalesce")
	if !wait() {
		t.Fatal("Changed must broadcast immediately inside renew window")
	}
}

func TestRealtimeRoomIncludesOwnerKey(t *testing.T) {
	left := realtimeRoom("user-a", "canvas-1")
	right := realtimeRoom("t:team-1", "canvas-1")
	if left == right {
		t.Fatal("owner keys must isolate realtime rooms")
	}
}

func TestNewRealtimeHubRequiresRedis(t *testing.T) {
	if _, err := NewRealtimeHub(nil); err == nil {
		t.Fatal("expected nil redis client to be rejected")
	}
}

func TestRealtimeSlowConsumerCancelled(t *testing.T) {
	hub := newTestRealtimeHub(t)
	session, _, err := hub.Open(context.Background(), "u-slow", "c-slow")
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	for i := 0; i < 300; i++ {
		hub.deliver(session.room, RealtimeEvent{Type: "invalidate"})
	}
	select {
	case <-session.Done():
	case <-time.After(time.Second):
		t.Fatal("slow consumer session should be cancelled")
	}
}

func TestRealtimeMultiInstanceRoomSharesEvents(t *testing.T) {
	server := miniredis.RunT(t)
	clientA := redis.NewClient(&redis.Options{Addr: server.Addr()})
	clientB := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { _ = clientA.Close(); _ = clientB.Close() })
	hubA, err := NewRealtimeHub(clientA)
	if err != nil {
		t.Fatal(err)
	}
	hubB, err := NewRealtimeHub(clientB)
	if err != nil {
		t.Fatal(err)
	}
	defer hubA.Close()
	defer hubB.Close()
	sessionA, _, err := hubA.Open(context.Background(), "u-multi", "c-multi")
	if err != nil {
		t.Fatal(err)
	}
	defer sessionA.Close()
	sessionB, _, err := hubB.Open(context.Background(), "u-multi", "c-multi")
	if err != nil {
		t.Fatal(err)
	}
	defer sessionB.Close()
	hubA.Changed("u-multi", "c-multi")
	deadline := time.After(2 * time.Second)
	for {
		select {
		case event := <-sessionB.Events:
			if event.Type == "invalidate" {
				return
			}
		case <-deadline:
			t.Fatal("event from another instance was not delivered")
		}
	}
}

func TestRealtimeHeartbeatDeviceRenewFailsClosedOnRedisError(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	hub, err := NewRealtimeHub(client)
	if err != nil {
		t.Fatal(err)
	}
	defer hub.Close()
	session, _, err := hub.Open(context.Background(), "u-hb", "c-hb")
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	server.Close()
	if session.Heartbeat() {
		t.Fatal("heartbeat renew must fail-closed when Redis is unavailable")
	}
	select {
	case <-session.Done():
	case <-time.After(time.Second):
		t.Fatal("failed heartbeat should close session")
	}
}

// TestRealtimeHubInvalidateAtPrunesExpiredEntries 验证无本地 SSE 订阅的实例持续收到
// Changed/LeaseRenewed 广播时，过期条目会被惰性 TTL 清理，不会造成 invalidateAt 无界增长。
func TestRealtimeHubInvalidateAtPrunesExpiredEntries(t *testing.T) {
	hub := newTestRealtimeHub(t)
	now := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	hub.nowFn = func() time.Time { return now }
	hub.invalidateWindow = 15 * time.Second

	for i := 0; i < 50; i++ {
		hub.Changed("owner-prune", "canvas-"+string(rune('a'+(i%26)))+time.Duration(i).String())
	}
	hub.mu.Lock()
	initialCount := len(hub.invalidateAt)
	hub.mu.Unlock()
	if initialCount != 50 {
		t.Fatalf("initial invalidateAt len = %d, want 50", initialCount)
	}

	// 时间推进超过 invalidateWindow 且达到清理周期，再次写入新房间时旧条目应被清理。
	now = now.Add(2 * time.Minute)
	hub.Changed("owner-prune", "canvas-fresh")
	hub.mu.Lock()
	afterPrune := len(hub.invalidateAt)
	hub.mu.Unlock()
	if afterPrune != 1 {
		t.Fatalf("expired invalidateAt entries must be pruned, got len=%d want 1", afterPrune)
	}

	// 突发超高基数超过硬上限时，无本地活跃会话的条目立即被淘汰保持有界。
	for i := 0; i < realtimeInvalidateMaxEntries+200; i++ {
		hub.recordInvalidate("room-burst-"+time.Duration(i).String(), true)
	}
	hub.mu.Lock()
	burstLen := len(hub.invalidateAt)
	hub.mu.Unlock()
	if burstLen > realtimeInvalidateMaxEntries {
		t.Fatalf("invalidateAt exceeded hard bound: len=%d max=%d", burstLen, realtimeInvalidateMaxEntries)
	}
}

// TestRealtimeHubDispatchPanicRecoversAndReleasesWaitGroup 验证单一分派协程发生 panic 时
// 被 observability.RecoverGoroutine 安全捕获、上报 panic 指标并释放 readers WaitGroup，确保 hub.Close 不会永久挂起。
func TestRealtimeHubDispatchPanicRecoversAndReleasesWaitGroup(t *testing.T) {
	metrics := observability.NewMetrics()
	hub := newTestRealtimeHub(t)

	panicked := make(chan struct{})
	var calls atomic.Int32
	hub.dispatchFn = func() {
		if calls.Add(1) == 1 {
			close(panicked)
			panic("canvas realtime dispatch boom")
		}
		<-hub.hubCtx.Done()
	}
	hub.subMu.Lock()
	hub.dispatcherStarted = true
	hub.readers.Add(1)
	hub.subMu.Unlock()
	go hub.dispatchLoop()

	select {
	case <-panicked:
	case <-time.After(time.Second):
		t.Fatal("dispatch goroutine did not execute")
	}

	closed := make(chan struct{})
	go func() {
		hub.Close()
		close(closed)
	}()
	select {
	case <-closed:
	case <-time.After(2 * time.Second):
		t.Fatal("hub.Close deadlocked waiting for panicking dispatcher")
	}
	if got := metrics.SampleValue("mfncanvas_goroutine_panics_total", map[string]string{"component": "canvas_realtime"}); got != 1 {
		t.Fatalf("mfncanvas_goroutine_panics_total{canvas_realtime} = %v, want 1", got)
	}
}

// TestRealtimeHubMultiplexesRoomsOnSinglePubSubAndHashPresence 验证：
//  1. 全进程多房间、多会话共享 1 条 *redis.PubSub 连接，房间订阅按引用计数 0->1 Subscribe、1->0 Unsubscribe；
//  2. 在线列表统一通过 Redis Hash (canvas:presence:v1:<room>) HSET/EXPIRE/HGETALL/HDEL 同步，
//     跨实例新窗口上线直接返回全房间在线列表，仅广播轻量 peer 加入/离开事件，绝无 hello 回波风暴。
func TestRealtimeHubMultiplexesRoomsOnSinglePubSubAndHashPresence(t *testing.T) {
	mr := miniredis.RunT(t)
	clientA := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	clientB := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = clientA.Close(); _ = clientB.Close() })

	hubA, err := NewRealtimeHub(clientA)
	if err != nil {
		t.Fatal(err)
	}
	hubB, err := NewRealtimeHub(clientB)
	if err != nil {
		t.Fatal(err)
	}
	defer hubA.Close()
	defer hubB.Close()

	ctx := context.Background()
	sA1, _, err := hubA.Open(ctx, "owner-1", "canvas-1")
	if err != nil {
		t.Fatal(err)
	}
	hubA.subMu.Lock()
	sharedPubSub := hubA.pubsub
	hubA.subMu.Unlock()
	if sharedPubSub == nil {
		t.Fatal("expected shared pubsub to be initialized on first Open")
	}

	sA2, peersA2, err := hubA.Open(ctx, "owner-1", "canvas-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(peersA2) != 2 {
		t.Fatalf("room1 peers = %d, want 2", len(peersA2))
	}
	sA3, _, err := hubA.Open(ctx, "owner-1", "canvas-2")
	if err != nil {
		t.Fatal(err)
	}
	defer sA3.Close()
	sA4, _, err := hubA.Open(ctx, "owner-2", "canvas-3")
	if err != nil {
		t.Fatal(err)
	}
	defer sA4.Close()

	// 验证所有房间复用同一条 *redis.PubSub 实例，且每个频道在 Redis 侧仅有 1 个订阅者（而非按会话数 2/1/1）。
	hubA.subMu.Lock()
	samePubSub := hubA.pubsub == sharedPubSub
	ref1 := hubA.subscribedRooms[sA1.room]
	ref2 := hubA.subscribedRooms[sA3.room]
	ref3 := hubA.subscribedRooms[sA4.room]
	hubA.subMu.Unlock()
	if !samePubSub {
		t.Fatal("expected single shared *redis.PubSub across all rooms")
	}
	if ref1 != 2 || ref2 != 1 || ref3 != 1 {
		t.Fatalf("unexpected room refcounts: room1=%d room2=%d room3=%d", ref1, ref2, ref3)
	}
	numSub := mr.PubSubNumSub(sA1.room, sA3.room, sA4.room)
	if numSub[sA1.room] != 1 || numSub[sA3.room] != 1 || numSub[sA4.room] != 1 {
		t.Fatalf("expected 1 redis subscription per active room on hubA, got %v", numSub)
	}

	// 关闭 room1 的第 1 个会话（ref 2->1）：不得退订 room1。
	sA1.Close()
	if got := mr.PubSubNumSub(sA1.room)[sA1.room]; got != 1 {
		t.Fatalf("room1 should remain subscribed at ref=1, got numsub=%d", got)
	}
	// 关闭 room1 的第 2 个会话（ref 1->0）：必须立即 Unsubscribe room1，同时不影响 room2/room3。
	sA2.Close()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) && mr.PubSubNumSub(sA1.room)[sA1.room] != 0 {
		time.Sleep(10 * time.Millisecond)
	}
	if got := mr.PubSubNumSub(sA1.room)[sA1.room]; got != 0 {
		t.Fatalf("room1 should unsubscribe when ref drops to 0, got numsub=%d", got)
	}
	if mr.PubSubNumSub(sA3.room)[sA3.room] != 1 || mr.PubSubNumSub(sA4.room)[sA4.room] != 1 {
		t.Fatalf("other rooms should remain subscribed: %v", mr.PubSubNumSub(sA3.room, sA4.room))
	}

	// 清空 sA3 上已有事件，准备验证跨实例 Redis Hash Presence 与无 hello 广播。
	for {
		select {
		case <-sA3.Events:
		default:
			goto drained
		}
	}
drained:

	// 实例 B 加入 room2 (owner-1, canvas-2)：Open 必须直接从 Redis Hash 返回包含 sA3 与 sB 的完整在线列表。
	sB, peersB, err := hubB.Open(ctx, "owner-1", "canvas-2")
	if err != nil {
		t.Fatal(err)
	}
	peerIDs := map[string]bool{}
	for _, p := range peersB {
		peerIDs[p.ID] = true
	}
	if len(peersB) != 2 || !peerIDs[sA3.ID()] || !peerIDs[sB.ID()] {
		t.Fatalf("hubB Open peers = %+v, want both %s and %s via Redis Hash", peersB, sA3.ID(), sB.ID())
	}
	presenceKey := realtimePresenceKey(sA3.room)
	if !mr.Exists(presenceKey) || mr.TTL(presenceKey) <= 0 {
		t.Fatalf("expected Redis Hash presence key %s with positive TTL", presenceKey)
	}

	// 实例 A 应仅收到实例 B 的 1 条轻量 peer 事件，绝无 hello 或重复回波。
	select {
	case ev := <-sA3.Events:
		if ev.Type != "peer" || ev.Peer == nil || ev.Peer.ID != sB.ID() {
			t.Fatalf("unexpected event on hubA: %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("hubA did not receive cross-instance peer join event")
	}
	select {
	case extra := <-sA3.Events:
		t.Fatalf("unexpected extra event (hello storm must be eliminated): %+v", extra)
	case <-time.After(80 * time.Millisecond):
	}

	// 实例 B 更新光标与触发 invalidate，实例 A 正常接收跨实例路由消息。
	if err := sB.Update(&PresencePoint{X: 12, Y: 34}, nil); err != nil {
		t.Fatalf("sB.Update failed: %v", err)
	}
	select {
	case ev := <-sA3.Events:
		if ev.Type != "peer" || ev.Peer == nil || ev.Peer.Cursor == nil || ev.Peer.Cursor.X != 12 {
			t.Fatalf("unexpected cursor update event on hubA: %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("hubA did not receive cross-instance cursor update")
	}

	// 实例 B 下线：Redis Hash 中立即 HDEL，且实例 A 收到 leave 事件。
	sB.Close()
	if got := mr.HGet(presenceKey, sB.ID()); got != "" {
		t.Fatalf("expected sB removed from Redis Hash on close, still got %q", got)
	}
	if got := mr.HGet(presenceKey, sA3.ID()); got == "" {
		t.Fatal("expected sA3 to remain in Redis Hash after sB closed")
	}
	select {
	case ev := <-sA3.Events:
		if ev.Type != "leave" || ev.PeerID != sB.ID() {
			t.Fatalf("expected leave event for sB, got %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("hubA did not receive cross-instance leave event")
	}
}

func TestRealtimeHubTracksActiveConnectionsAndObserver(t *testing.T) {
	hub := newTestRealtimeHub(t)
	defer hub.Close()
	metrics := observability.NewMetrics()
	hub.SetConnectionObserver(metrics.ObserveWSConnectionDelta)

	ctx := context.Background()
	s1, _, err := hub.Open(ctx, "user-ws", "canvas-1")
	if err != nil {
		t.Fatal(err)
	}
	s2, _, err := hub.Open(ctx, "user-ws", "canvas-2")
	if err != nil {
		t.Fatal(err)
	}
	if hub.ActiveConnectionCount() != 2 {
		t.Fatalf("ActiveConnectionCount = %d, want 2", hub.ActiveConnectionCount())
	}
	if got := metrics.SampleValue("mfncanvas_ws_active_connections", nil); got != 2 {
		t.Fatalf("mfncanvas_ws_active_connections = %v, want 2", got)
	}
	s1.Close()
	s1.Close() // 幂等重复 Close 不得双减。
	if hub.ActiveConnectionCount() != 1 || metrics.SampleValue("mfncanvas_ws_active_connections", nil) != 1 {
		t.Fatalf("after single close: count=%d metric=%v", hub.ActiveConnectionCount(), metrics.SampleValue("mfncanvas_ws_active_connections", nil))
	}
	s2.Close()
	if hub.ActiveConnectionCount() != 0 || metrics.SampleValue("mfncanvas_ws_active_connections", nil) != 0 {
		t.Fatalf("after all close: count=%d metric=%v", hub.ActiveConnectionCount(), metrics.SampleValue("mfncanvas_ws_active_connections", nil))
	}
}

// TestRealtimeHubConcurrentUnsubscribeResubscribeNoRoomDrop 对抗测试：
// 高并发交替制造 1->0 退订与 0->1 重新订阅，验证锁内退订彻底消除退订误杀新订阅竞态，
// 并发压测结束后留存会话仍能收到来自另一实例的跨实例 invalidate 通知，且所有 Redis key 遵守统一前缀。
func TestRealtimeHubConcurrentUnsubscribeResubscribeNoRoomDrop(t *testing.T) {
	mr := miniredis.RunT(t)
	clientA := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	clientB := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() {
		_ = clientA.Close()
		_ = clientB.Close()
	})
	hubA, err := NewRealtimeHub(clientA)
	if err != nil {
		t.Fatal(err)
	}
	defer hubA.Close()
	hubB, err := NewRealtimeHub(clientB)
	if err != nil {
		t.Fatal(err)
	}
	defer hubB.Close()

	const (
		ownerKey = "u-race"
		canvasID = "c-race"
	)
	room := realtimeRoom(ownerKey, canvasID)
	wantPrefix := config.Cfg.RedisPrefix + ":"
	for name, key := range map[string]string{
		"room":     room,
		"presence": realtimePresenceKey(room),
		"devices":  realtimeDevicesKey(room),
	} {
		if !strings.HasPrefix(key, wantPrefix) {
			t.Fatalf("%s key %q missing unified prefix %q", name, key, wantPrefix)
		}
	}

	ctx := context.Background()
	for round := 0; round < 40; round++ {
		s1, _, err := hubA.Open(ctx, ownerKey, canvasID)
		if err != nil {
			t.Fatalf("round %d open s1: %v", round, err)
		}
		var (
			wg sync.WaitGroup
			s2 *RealtimeSession
			o2 error
		)
		wg.Add(2)
		go func() {
			defer wg.Done()
			s1.Close()
		}()
		go func() {
			defer wg.Done()
			s2, _, o2 = hubA.Open(ctx, ownerKey, canvasID)
		}()
		wg.Wait()
		if o2 != nil {
			t.Fatalf("round %d concurrent open s2: %v", round, o2)
		}
		// 排空历史 peer/leave 事件，验证跨实例 Changed 通知必达。
		for {
			select {
			case <-s2.Events:
			default:
				goto drained
			}
		}
	drained:
		hubB.Changed(ownerKey, canvasID)
		deadline := time.After(2 * time.Second)
		gotInvalidate := false
		for !gotInvalidate {
			select {
			case ev := <-s2.Events:
				if ev.Type == "invalidate" {
					gotInvalidate = true
				}
			case <-deadline:
				t.Fatalf("round %d: room dropped after concurrent 1->0/0->1 transition (no cross-instance invalidate received)", round)
			}
		}
		s2.Close()
	}
}
