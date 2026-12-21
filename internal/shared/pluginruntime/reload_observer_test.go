package pluginruntime

import (
	"sync"
	"testing"
)

func TestReloadObserverReportsReloadResult(t *testing.T) {
	dir := t.TempDir()
	var mu sync.Mutex
	results := []string{}
	_, err := New(dir, WithReloadObserver(func(result string) {
		mu.Lock()
		defer mu.Unlock()
		results = append(results, result)
	}))
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(results) == 0 || results[len(results)-1] != "ok" {
		t.Fatalf("reload observer results=%v", results)
	}
}
