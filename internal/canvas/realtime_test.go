package canvas

import (
	"context"
	"testing"
	"time"
)

func TestRealtimeHubRoomKeyUsesOwnerKey(t *testing.T) {
	hub := NewRealtimeHub(nil)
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
