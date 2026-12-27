package redis

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"

	"mfncanvas/internal/platform/config"
)

// TestAgentRunPubSubEventsAndDelta 验证 AgentRunPubSub 的检查点唤醒通道与按 runID 精确订阅的临时流式增量通道，
// 确认彻底废除 PSubscribe 通配模式订阅，验证引用计数 0->1 Subscribe、1->0 Unsubscribe 及 ctx 取消干净退出。
func TestAgentRunPubSubEventsAndDelta(t *testing.T) {
	mr := miniredis.RunT(t)

	prevAddr := config.Cfg.RedisAddr
	prevPass := config.Cfg.RedisPassword
	prevDB := config.Cfg.RedisDB
	prevPrefix := config.Cfg.RedisPrefix
	t.Cleanup(func() {
		config.Cfg.RedisAddr = prevAddr
		config.Cfg.RedisPassword = prevPass
		config.Cfg.RedisDB = prevDB
		config.Cfg.RedisPrefix = prevPrefix
	})
	config.Cfg.RedisAddr = mr.Addr()
	config.Cfg.RedisPassword = ""
	config.Cfg.RedisDB = 0
	config.Cfg.RedisPrefix = "testcanvas"

	manager := NewManager()
	defer manager.Close()

	pubsub := NewAgentRunPubSub(manager, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	gotRunIDs := make(chan string, 4)
	type deltaMsg struct {
		runID   string
		payload []byte
	}
	gotDeltas := make(chan deltaMsg, 8)

	evDone := make(chan error, 1)
	deltaDone := make(chan error, 1)
	go func() {
		evDone <- pubsub.Subscribe(ctx, func(runID string) {
			gotRunIDs <- runID
		})
	}()
	go func() {
		deltaDone <- pubsub.SubscribeDelta(ctx, func(runID string, payload []byte) {
			gotDeltas <- deltaMsg{runID: runID, payload: append([]byte(nil), payload...)}
		})
	}()

	// 等待检查点通道就绪，并确认绝不使用通配模式订阅（PubSubNumPat == 0）。
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if mr.PubSubNumSub(pubsub.eventChannel)[pubsub.eventChannel] > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if mr.PubSubNumSub(pubsub.eventChannel)[pubsub.eventChannel] == 0 {
		t.Fatalf("event subscription not ready: numsub=%v", mr.PubSubNumSub(pubsub.eventChannel))
	}
	if gotPat := mr.PubSubNumPat(); gotPat != 0 {
		t.Fatalf("must not use PSubscribe pattern subscription, got numpat=%d", gotPat)
	}

	if err := pubsub.Publish(ctx, "run-ev-1"); err != nil {
		t.Fatalf("Publish failed: %v", err)
	}
	select {
	case got := <-gotRunIDs:
		if got != "run-ev-1" {
			t.Fatalf("got runID=%q want run-ev-1", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for event wakeup")
	}

	// 未 WatchDeltaRun 的 run 不应被接收。
	unwatchedRaw, _ := json.Marshal(map[string]string{"runId": "run-unwatched", "delta": "ignored"})
	if err := pubsub.PublishDelta(ctx, "run-unwatched", unwatchedRaw); err != nil {
		t.Fatalf("PublishDelta unwatched failed: %v", err)
	}
	select {
	case extra := <-gotDeltas:
		t.Fatalf("unexpected delta for unwatched run: %+v", extra)
	case <-time.After(80 * time.Millisecond):
	}

	// 对 run-delta-42 递增两次引用计数（模拟 2 个并发 SSE 订阅者），并对 run-delta-99 递增一次。
	pubsub.WatchDeltaRun("run-delta-42")
	pubsub.WatchDeltaRun("run-delta-42")
	pubsub.WatchDeltaRun("run-delta-99")

	ch42 := pubsub.deltaChannel("run-delta-42")
	ch99 := pubsub.deltaChannel("run-delta-99")
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		ns := mr.PubSubNumSub(ch42, ch99)
		if ns[ch42] == 1 && ns[ch99] == 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if ns := mr.PubSubNumSub(ch42, ch99); ns[ch42] != 1 || ns[ch99] != 1 {
		t.Fatalf("expected exact 1 subscription per watched run, got %v", ns)
	}
	if gotPat := mr.PubSubNumPat(); gotPat != 0 {
		t.Fatalf("must remain zero pattern subscriptions after WatchDeltaRun, got numpat=%d", gotPat)
	}

	rawDelta42, _ := json.Marshal(map[string]string{
		"runId": "run-delta-42", "messageId": "m-1", "kind": "text", "delta": "你好",
	})
	if err := pubsub.PublishDelta(ctx, "run-delta-42", rawDelta42); err != nil {
		t.Fatalf("PublishDelta 42 failed: %v", err)
	}
	select {
	case got := <-gotDeltas:
		if got.runID != "run-delta-42" || string(got.payload) != string(rawDelta42) {
			t.Fatalf("unexpected delta msg: runID=%q payload=%s", got.runID, string(got.payload))
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for delta message 42")
	}

	// 第一次 UnwatchDeltaRun("run-delta-42")（ref 2->1）：频道必须维持订阅，仍可接收增量。
	pubsub.UnwatchDeltaRun("run-delta-42")
	time.Sleep(50 * time.Millisecond)
	if got := mr.PubSubNumSub(ch42)[ch42]; got != 1 {
		t.Fatalf("run-delta-42 should remain subscribed at ref=1, got numsub=%d", got)
	}
	if err := pubsub.PublishDelta(ctx, "run-delta-42", rawDelta42); err != nil {
		t.Fatalf("PublishDelta 42 second failed: %v", err)
	}
	select {
	case got := <-gotDeltas:
		if got.runID != "run-delta-42" {
			t.Fatalf("unexpected runID=%q", got.runID)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for second delta message 42")
	}

	// 第二次 UnwatchDeltaRun("run-delta-42")（ref 1->0）：必须精确 Unsubscribe，同时 run-delta-99 不受影响。
	pubsub.UnwatchDeltaRun("run-delta-42")
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && mr.PubSubNumSub(ch42)[ch42] != 0 {
		time.Sleep(10 * time.Millisecond)
	}
	if got := mr.PubSubNumSub(ch42)[ch42]; got != 0 {
		t.Fatalf("run-delta-42 should unsubscribe at ref=0, got numsub=%d", got)
	}
	if got := mr.PubSubNumSub(ch99)[ch99]; got != 1 {
		t.Fatalf("run-delta-99 should remain subscribed, got numsub=%d", got)
	}
	rawDelta99, _ := json.Marshal(map[string]string{
		"runId": "run-delta-99", "messageId": "m-2", "kind": "text", "delta": "精准路由",
	})
	if err := pubsub.PublishDelta(ctx, "run-delta-99", rawDelta99); err != nil {
		t.Fatalf("PublishDelta 99 failed: %v", err)
	}
	select {
	case got := <-gotDeltas:
		if got.runID != "run-delta-99" || string(got.payload) != string(rawDelta99) {
			t.Fatalf("unexpected delta msg 99: runID=%q payload=%s", got.runID, string(got.payload))
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for delta message 99")
	}

	cancel()
	for name, ch := range map[string]chan error{"Subscribe": evDone, "SubscribeDelta": deltaDone} {
		select {
		case err := <-ch:
			if err != nil {
				t.Fatalf("%s returned error on cancel: %v", name, err)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("%s did not exit after cancel", name)
		}
	}
}
