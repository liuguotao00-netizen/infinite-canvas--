package storage

import (
	"container/list"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	goredis "github.com/redis/go-redis/v9"
)

const (
	storageStatusCacheTTL        = 15 * time.Second
	storageStatusCacheMaxEntries = 4096
)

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
	key     string
	value   AccountFileStorageUsage
	expires time.Time
}

// Runtime 封装账号存储用量状态的有界 LRU 缓存、配额锁、写入熔断器与可选 Redis 跨实例缓存失效广播。
type Runtime struct {
	quota      storageQuotaLockTable
	breaker    *storageBreaker
	epoch      uint64
	mu         sync.Mutex
	cache      map[string]*list.Element
	order      *list.List
	maxEntries int

	pubsubMu   sync.RWMutex
	redis      *goredis.Client
	instanceID string
}

func NewRuntime() *Runtime {
	return newRuntimeWithCap(storageStatusCacheMaxEntries)
}

func newRuntimeWithCap(maxEntries int) *Runtime {
	if maxEntries <= 0 {
		maxEntries = storageStatusCacheMaxEntries
	}
	return &Runtime{
		breaker:    newStorageBreaker(storageBreakerOpenFor),
		cache:      make(map[string]*list.Element),
		order:      list.New(),
		maxEntries: maxEntries,
		instanceID: uuid.NewString(),
	}
}

func (r *Runtime) Write(key string, fn func() error) error { return r.breaker.Execute(key, fn) }

// Lookup 查询账号存储用量状态；命中未过期条目时将其移至 LRU 头部，已过期条目立即回收。
// 失效可能发生在读库期间，返回当前 epoch 防止旧请求回填过期只读状态。
func (r *Runtime) Lookup(id string) (AccountFileStorageUsage, uint64, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	elem, ok := r.cache[id]
	if !ok {
		return AccountFileStorageUsage{}, r.epoch, false
	}
	entry := elem.Value.(*storageStatusEntry)
	if !time.Now().Before(entry.expires) {
		r.order.Remove(elem)
		delete(r.cache, id)
		return AccountFileStorageUsage{}, r.epoch, false
	}
	r.order.MoveToFront(elem)
	return entry.value, r.epoch, true
}

// Store 按有界 LRU 写入缓存；超容量时仅淘汰队尾最久未访问项，避免全量清零引发缓存雪崩。
func (r *Runtime) Store(id string, v AccountFileStorageUsage, epoch uint64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if epoch != r.epoch {
		return
	}
	if r.cache == nil {
		r.cache = make(map[string]*list.Element)
	}
	if r.order == nil {
		r.order = list.New()
	}
	expires := time.Now().Add(storageStatusCacheTTL)
	if elem, ok := r.cache[id]; ok {
		entry := elem.Value.(*storageStatusEntry)
		entry.value = v
		entry.expires = expires
		r.order.MoveToFront(elem)
		return
	}
	elem := r.order.PushFront(&storageStatusEntry{key: id, value: v, expires: expires})
	r.cache[id] = elem
	limit := r.maxEntries
	if limit <= 0 {
		limit = storageStatusCacheMaxEntries
	}
	for r.order.Len() > limit {
		back := r.order.Back()
		if back == nil {
			break
		}
		r.order.Remove(back)
		evicted := back.Value.(*storageStatusEntry)
		delete(r.cache, evicted.key)
	}
}

// InvalidateLocal 仅失效本机缓存并推进代次；传入空串或 "*" 时清空本机全部账号用量缓存。
func (r *Runtime) InvalidateLocal(id string) {
	id = strings.TrimSpace(id)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.epoch++
	if id == "" || id == "*" {
		r.cache = make(map[string]*list.Element)
		r.order = list.New()
		return
	}
	if elem, ok := r.cache[id]; ok {
		if r.order != nil {
			r.order.Remove(elem)
		}
		delete(r.cache, id)
	}
}

// Invalidate 失效本机指定账号用量缓存，并在接入 Redis 时通过 PubSub 广播至全集群其他实例。
func (r *Runtime) Invalidate(id string) {
	id = strings.TrimSpace(id)
	r.InvalidateLocal(id)
	r.publishCacheInvalidation(id)
}

// InvalidateAll 清空本机全部存储用量缓存，并广播至全集群所有实例（配置变更等全局场景使用）。
func (r *Runtime) InvalidateAll() {
	r.Invalidate("*")
}
