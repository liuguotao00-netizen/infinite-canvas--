package application

import (
	"context"
	"testing"
	"time"

	"mfncanvas/internal/platform/database"
)

// TestPaymentWorkerStopsOnContextCancel 验证 worker 在根 ctx 取消后及时退出，不泄漏 goroutine。
func TestPaymentWorkerStopsOnContextCancel(t *testing.T) {
	store := database.OpenTestDB(t)
	svc := New(store, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	done := make(chan error, 1)
	go func() { done <- svc.RunWorker(ctx) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("RunWorker returned error: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("payment worker did not stop after context cancel")
	}
}
