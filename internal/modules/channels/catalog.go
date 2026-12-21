package channels

import (
	"fmt"
	"log/slog"
	"sync"
	"time"
)

const (
	routeCatalogTTL      = 30 * time.Second
	routeCatalogMaxStale = 5 * time.Minute
)

// 同一把锁串行化刷新和失效，保证失效返回后旧快照不会重新发布。
type Catalog[T any] struct {
	mu                sync.Mutex
	snapshot          *T
	loadedAt, retryAt time.Time
	failure           error
}

func (c *Catalog[T]) Invalidate() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.snapshot = nil
	c.failure = nil
}
func (c *Catalog[T]) Get(load func() (*T, error)) (*T, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	if c.snapshot != nil && now.Sub(c.loadedAt) < routeCatalogTTL {
		return c.snapshot, nil
	}
	if c.failure == nil || !now.Before(c.retryAt) {
		v, err := load()
		c.failure = err
		if err == nil {
			c.snapshot = v
			c.loadedAt = time.Now()
			return v, nil
		}
		slog.Warn(fmt.Sprintf("load route catalog failed err=%v", err))
		c.retryAt = time.Now().Add(2 * time.Second)
	}
	if c.snapshot != nil && time.Since(c.loadedAt) <= routeCatalogMaxStale {
		return c.snapshot, nil
	}
	return nil, c.failure
}
