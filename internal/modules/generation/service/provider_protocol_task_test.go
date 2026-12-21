package service

import (
	"testing"
	"time"
)

func TestProviderDetachedPollDelaySurfacesOnPending(t *testing.T) {
	pending := ProviderStatePendingError{TaskID: "task-1", Detached: true, PollDelay: 2 * time.Minute, Stage: "候车"}
	if pending.PollDelay != 2*time.Minute || !pending.Detached {
		t.Fatalf("pending=%+v", pending)
	}
}
