package service

import (
	"math"
	"testing"
)

func TestApplyVideoTokenHoldBufferRejectsOverflow(t *testing.T) {
	buffered, err := ApplyVideoTokenHoldBuffer(100)
	if err != nil || buffered != 110 {
		t.Fatalf("buffer=%d err=%v", buffered, err)
	}
	if _, err := ApplyVideoTokenHoldBuffer(math.MaxInt64 - 1); err == nil {
		t.Fatal("expected overflow error instead of silent fallback")
	}
	if _, err := ApplyVideoTokenHoldBuffer(-1); err == nil {
		t.Fatal("negative amount must be rejected")
	}
}
