package channels

import (
	"errors"
	"sync"
	"testing"
	"time"
)

func TestCatalogConcurrentInvalidation(t *testing.T) {
	var a, b Catalog[int]
	v, w := 1, 2
	load := func() (*int, error) { return &v, nil }
	a.Get(load)
	b.Get(load)
	var wg sync.WaitGroup
	for range 32 {
		wg.Add(1)
		go func() { defer wg.Done(); a.Invalidate(); a.Get(load) }()
	}
	wg.Wait()
	a.Invalidate()
	next := func() (*int, error) { return &w, nil }
	x, _ := a.Get(next)
	y, _ := b.Get(next)
	if x != &w || y != &v {
		t.Fatal("目录跨实例失效")
	}
	a.loadedAt = time.Now().Add(-time.Minute)
	failed := func() (*int, error) { return nil, errors.New("offline") }
	if x, err := a.Get(failed); err != nil || x != &w {
		t.Fatal("未使用旧快照")
	}
	if x, _ := a.Get(load); x != &w {
		t.Fatal("退避期重复刷新")
	}
	a.Invalidate()
	if x, _ := a.Get(load); x != &v {
		t.Fatal("失效未清除退避")
	}
}
func TestHealthIsolation(t *testing.T) {
	var a, b Health
	now := time.Now()
	load := func(from, to time.Time) ([]Sample, bool, error) {
		return []Sample{{ChannelID: "test", Model: "a", Succeeded: true, CreatedAt: now}}, false, nil
	}
	x, _ := a.Report(now, load)
	y, _ := b.Report(now, load)
	z, _ := a.Report(now, load)
	if x == y || x != z || len(x.Items) != 1 || x.Items[0].Succeeded24h != 1 {
		t.Fatal("健康报告缓存异常")
	}
}
