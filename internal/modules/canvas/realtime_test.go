package canvas

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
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
