package canvas

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func TestVideoReservationDuringPreparation(t *testing.T) {
	started, release := make(chan struct{}, 4), make(chan struct{})
	v := NewVideoAnalyses(func(context.Context) (string, error) {
		started <- struct{}{}
		<-release
		return "", errors.New("probe failed")
	}, nil)
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := v.Start(context.Background(), "u", nil, "", nil); !errors.Is(err, ErrCanvasVideoNoDecoder) {
				t.Errorf("准备失败: %v", err)
			}
		}()
	}
	for i := 0; i < 4; i++ {
		select {
		case <-started:
		case <-time.After(time.Second):
			t.Fatal("并发预留失败")
		}
	}
	if _, err := v.Start(context.Background(), "u", nil, "", nil); !errors.Is(err, ErrCanvasVideoAnalysisBusy) {
		t.Fatal("越过用户配额")
	}
	close(release)
	wg.Wait()
	if !v.reserve("u") {
		t.Fatal("失败未释放配额")
	}
	v.release("u")
	v.Close()
	if v.reserve("u") {
		t.Fatal("关停后仍接受任务")
	}
}
