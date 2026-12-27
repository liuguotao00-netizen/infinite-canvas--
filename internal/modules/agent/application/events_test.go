package application

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	agentdto "mfncanvas/internal/modules/agent/dto"
)

type fakeRunEventBus struct {
	mu             sync.Mutex
	listeners      []chan string
	deltaListeners []chan fakeDeltaPacket
	watchedRuns    map[string]int
	watchCalls     int
	unwatchCalls   int
	publishes      atomic.Int32
	deltaPublishes atomic.Int32
	publishDelay   time.Duration
	blockPublish   chan struct{}
}

type fakeDeltaPacket struct {
	runID   string
	payload []byte
}

func (b *fakeRunEventBus) Publish(ctx context.Context, runID string) error {
	if b.blockPublish != nil {
		select {
		case <-b.blockPublish:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if b.publishDelay > 0 {
		select {
		case <-time.After(b.publishDelay):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	b.publishes.Add(1)
	b.mu.Lock()
	targets := append([]chan string(nil), b.listeners...)
	b.mu.Unlock()
	for _, ch := range targets {
		select {
		case ch <- runID:
		default:
		}
	}
	return nil
}

func (b *fakeRunEventBus) Subscribe(ctx context.Context, onRunID func(runID string)) error {
	ch := make(chan string, 16)
	b.mu.Lock()
	b.listeners = append(b.listeners, ch)
	b.mu.Unlock()
	for {
		select {
		case <-ctx.Done():
			return nil
		case runID := <-ch:
			onRunID(runID)
		}
	}
}

func (b *fakeRunEventBus) WatchDeltaRun(runID string) {
	b.mu.Lock()
	if b.watchedRuns == nil {
		b.watchedRuns = map[string]int{}
	}
	b.watchedRuns[runID]++
	b.watchCalls++
	b.mu.Unlock()
}

func (b *fakeRunEventBus) UnwatchDeltaRun(runID string) {
	b.mu.Lock()
	if b.watchedRuns != nil {
		b.watchedRuns[runID]--
		if b.watchedRuns[runID] <= 0 {
			delete(b.watchedRuns, runID)
		}
	}
	b.unwatchCalls++
	b.mu.Unlock()
}

func (b *fakeRunEventBus) PublishDelta(_ context.Context, runID string, payload []byte) error {
	b.deltaPublishes.Add(1)
	b.mu.Lock()
	watched := b.watchedRuns[runID] > 0
	targets := append([]chan fakeDeltaPacket(nil), b.deltaListeners...)
	b.mu.Unlock()
	if !watched {
		return nil
	}
	pkt := fakeDeltaPacket{runID: runID, payload: append([]byte(nil), payload...)}
	for _, ch := range targets {
		select {
		case ch <- pkt:
		default:
		}
	}
	return nil
}

func (b *fakeRunEventBus) SubscribeDelta(ctx context.Context, onDelta func(runID string, payload []byte)) error {
	ch := make(chan fakeDeltaPacket, 32)
	b.mu.Lock()
	b.deltaListeners = append(b.deltaListeners, ch)
	b.mu.Unlock()
	for {
		select {
		case <-ctx.Done():
			return nil
		case pkt := <-ch:
			onDelta(pkt.runID, pkt.payload)
		}
	}
}

func TestEventBrokerPollIntervalAndDistributedWakeup(t *testing.T) {
	localBroker := NewEventBroker()
	if got := localBroker.PollInterval(); got != time.Second {
		t.Fatalf("local PollInterval() = %v, want 1s", got)
	}

	bus := &fakeRunEventBus{}
	brokerA := NewEventBroker()
	brokerB := NewEventBroker()
	brokerA.AttachRemote(bus)
	brokerB.AttachRemote(bus)

	if got := brokerA.PollInterval(); got != 5*time.Second {
		t.Fatalf("distributed PollInterval() = %v, want 5s", got)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	doneA := make(chan error, 1)
	doneB := make(chan error, 1)
	go func() { doneA <- brokerA.RunRemoteListener(ctx) }()
	go func() { doneB <- brokerB.RunRemoteListener(ctx) }()

	// 等待两个监听协程完成注册
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		bus.mu.Lock()
		count := len(bus.listeners)
		deltaCount := len(bus.deltaListeners)
		bus.mu.Unlock()
		if count == 2 && deltaCount == 2 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	chB, unsubB := brokerB.Subscribe("run-cross-1")
	defer unsubB()

	brokerA.Publish("run-cross-1")

	select {
	case <-chB:
	case <-time.After(time.Second):
		t.Fatal("brokerB did not receive cross-instance wakeup from brokerA")
	}

	// 验证不会因收到远端消息而再次 Publish 造成广播回环
	time.Sleep(30 * time.Millisecond)
	if got := bus.publishes.Load(); got != 1 {
		t.Fatalf("remote publishes = %d, want 1 (no feedback loop)", got)
	}

	// 验证跨实例临时流式 delta 广播：brokerA 与 brokerB 各只收到 1 份（brokerA 过滤自身 originID 防双倍回环）。
	deltaA, unsubDeltaA := brokerA.SubscribeDelta("run-cross-delta")
	defer unsubDeltaA()
	deltaB, unsubDeltaB := brokerB.SubscribeDelta("run-cross-delta")
	defer unsubDeltaB()

	want := agentdto.EphemeralDelta{RunID: "run-cross-delta", MessageID: "msg-1", Kind: "text", Delta: "实时片段"}
	brokerA.PublishDelta(want)

	select {
	case gotA := <-deltaA:
		if gotA != want {
			t.Fatalf("brokerA delta=%+v want=%+v", gotA, want)
		}
	case <-time.After(time.Second):
		t.Fatal("brokerA did not receive local delta")
	}
	select {
	case gotB := <-deltaB:
		if gotB != want {
			t.Fatalf("brokerB delta=%+v want=%+v", gotB, want)
		}
	case <-time.After(time.Second):
		t.Fatal("brokerB did not receive cross-instance delta")
	}
	select {
	case dup := <-deltaA:
		t.Fatalf("brokerA received duplicate self-echo delta: %+v", dup)
	case <-time.After(40 * time.Millisecond):
	}

	// 验证精确引用计数：同 runID 多个本地订阅者仅触发 0->1 一次 WatchDeltaRun，重复 unsub 幂等且仅 1->0 触发一次 UnwatchDeltaRun。
	unsubDeltaA()
	unsubDeltaA() // 重复调用必须幂等
	deltaB2, unsubDeltaB2 := brokerB.SubscribeDelta("run-cross-delta")
	_ = deltaB2
	unsubDeltaB()
	bus.mu.Lock()
	stillWatched := bus.watchedRuns["run-cross-delta"]
	bus.mu.Unlock()
	if stillWatched != 1 {
		t.Fatalf("expected run-cross-delta still watched by brokerB's second subscriber, got %d", stillWatched)
	}
	unsubDeltaB2()
	unsubDeltaB2()
	bus.mu.Lock()
	afterAll := bus.watchedRuns["run-cross-delta"]
	bus.mu.Unlock()
	if afterAll != 0 {
		t.Fatalf("expected run-cross-delta unwatched after all subscribers closed, got %d", afterAll)
	}

	cancel()
	select {
	case err := <-doneA:
		if err != nil {
			t.Fatalf("brokerA listener error = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("brokerA listener did not stop after ctx cancel")
	}
	select {
	case err := <-doneB:
		if err != nil {
			t.Fatalf("brokerB listener error = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("brokerB listener did not stop after ctx cancel")
	}
}

func TestEventBrokerAsyncDeduplicatedPublishAndSlowDeltaConsumer(t *testing.T) {
	release := make(chan struct{})
	bus := &fakeRunEventBus{blockPublish: release}
	broker := NewEventBroker()
	broker.AttachRemote(bus)

	// 即使远端完全阻塞，高频 Publish 也不阻塞调用线程且按 runID 合并去重。
	start := time.Now()
	for range 200 {
		broker.Publish("run-coalesce")
	}
	if elapsed := time.Since(start); elapsed > 100*time.Millisecond {
		t.Fatalf("Publish blocked caller: %v", elapsed)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- broker.RunRemoteListener(ctx) }()

	// 放行远端后，200 次重复唤醒应被合并为 1 次远端 Publish。
	close(release)
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) && bus.publishes.Load() == 0 {
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(30 * time.Millisecond)
	if got := bus.publishes.Load(); got != 1 {
		t.Fatalf("coalesced remote publishes = %d, want 1", got)
	}

	// 慢消费订阅者超出 64 帧缓冲时应非阻塞丢弃临时帧，绝不阻塞模型回调线程。
	slowCh, unsub := broker.SubscribeDelta("run-slow")
	defer unsub()
	deltaStart := time.Now()
	for i := range 200 {
		broker.PublishDelta(agentdto.EphemeralDelta{
			RunID: "run-slow", MessageID: "m1", Kind: "text", Delta: "x",
		})
		_ = i
	}
	if elapsed := time.Since(deltaStart); elapsed > 100*time.Millisecond {
		t.Fatalf("PublishDelta blocked on slow consumer: %v", elapsed)
	}
	if len(slowCh) != deltaSubscriberBuffer {
		t.Fatalf("slow consumer buffered=%d want=%d", len(slowCh), deltaSubscriberBuffer)
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("RunRemoteListener error = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("RunRemoteListener did not exit")
	}
}
