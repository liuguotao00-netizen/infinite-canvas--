package storage

import (
	"sync"
	"time"
)

const storageStatusCacheTTL = 15 * time.Second

type AccountFileStorageUsage struct {
	UsedBytes      int64      `json:"usedBytes"`
	BaseBytes      int64      `json:"baseBytes"`
	GrantedBytes   int64      `json:"grantedBytes"`
	TotalBytes     int64      `json:"totalBytes"`
	Unlimited      bool       `json:"unlimited"`
	OverLimit      bool       `json:"overLimit"`
	OverLimitSince *time.Time `json:"overLimitSince,omitempty"`
	ReadOnlyAt     *time.Time `json:"readOnlyAt,omitempty"`
	ReadOnly       bool       `json:"readOnly"`
	NextExpiresAt  *time.Time `json:"nextExpiresAt,omitempty"`
}

type storageStatusEntry struct {
	value   AccountFileStorageUsage
	expires time.Time
}

// Runtime 封装账号存储用量状态缓存。
type Runtime struct {
	quota   storageQuotaLockTable
	breaker *storageBreaker
	epoch   uint64
	mu      sync.Mutex
	cache   map[string]storageStatusEntry
}

func NewRuntime() *Runtime {
	return &Runtime{breaker: newStorageBreaker(storageBreakerOpenFor), cache: make(map[string]storageStatusEntry)}
}
func (r *Runtime) Write(key string, fn func() error) error { return r.breaker.Execute(key, fn) }

// 失效可能发生在读库期间；旧请求不得把刚失效的只读状态重新写回。
func (r *Runtime) Lookup(id string) (AccountFileStorageUsage, uint64, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	e, ok := r.cache[id]
	return e.value, r.epoch, ok && time.Now().Before(e.expires)
}
func (r *Runtime) Store(id string, v AccountFileStorageUsage, epoch uint64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if epoch != r.epoch {
		return
	}
	if len(r.cache) >= 4096 {
		clear(r.cache)
	}
	r.cache[id] = storageStatusEntry{v, time.Now().Add(storageStatusCacheTTL)}
}
func (r *Runtime) Invalidate(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.epoch++
	delete(r.cache, id)
}
