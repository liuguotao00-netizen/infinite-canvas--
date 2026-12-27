package service

import (
	"testing"
	"time"
)

// TestTaskTextStreamPublisherAfterFuncPanicRecoversWithoutDeadlock 验证 time.AfterFunc 刷盘回调
// 遇到 panic（例如 Store 为空）时被 RecoverGoroutine 安全捕获、解锁并降级，后续 Close 不会死锁。
func TestTaskTextStreamPublisherAfterFuncPanicRecoversWithoutDeadlock(t *testing.T) {
	pub := NewTaskTextStreamPublisher(nil, "u1", "t1", nil)
	pub.Publish("text", "hello")

	deadline := time.Now().Add(2 * time.Second)
	for !pub.Degraded() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if !pub.Degraded() {
		t.Fatal("expected publisher to recover from timer panic and mark degraded")
	}

	closed := make(chan struct{})
	go func() {
		pub.Close()
		close(closed)
	}()
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("Close deadlocked after timer panic")
	}
}
