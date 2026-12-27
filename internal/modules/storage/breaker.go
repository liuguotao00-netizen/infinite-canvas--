package storage

import (
	"container/list"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/sony/gobreaker/v2"
)

const (
	storageBreakerWindow       = 5 * time.Minute
	storageBreakerBucketPeriod = time.Minute
	storageBreakerThreshold    = 3
	storageBreakerOpenFor      = 5 * time.Minute
	storageBreakerMaxEntries   = 256
)

type storageBreakerEntry struct {
	key     string
	breaker *gobreaker.CircuitBreaker[struct{}]
}

// storageBreaker 按 provider+bucket 维度隔离对象存储写入熔断。
// 状态机与计数统一交给 gobreaker，注册表采用有界 LRU 防止动态目标键无限增长。
type storageBreaker struct {
	mu         sync.Mutex
	openFor    time.Duration
	maxEntries int
	entries    map[string]*list.Element
	order      *list.List
}

type storageQuotaLockEntry struct {
	lock sync.Mutex
	refs int
}

type storageQuotaLockTable struct {
	mu        sync.Mutex
	locks     map[string]*storageQuotaLockEntry
	hookSeq   uint64
	onAcquire func(key string)
}

func newStorageBreaker(openFor time.Duration) *storageBreaker {
	return newStorageBreakerWithCap(openFor, storageBreakerMaxEntries)
}

func newStorageBreakerWithCap(openFor time.Duration, maxEntries int) *storageBreaker {
	if maxEntries <= 0 {
		maxEntries = storageBreakerMaxEntries
	}
	return &storageBreaker{
		openFor:    openFor,
		maxEntries: maxEntries,
		entries:    make(map[string]*list.Element),
		order:      list.New(),
	}
}

func storageQuotaLockKey(userID string) string {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return "__global__"
	}
	return userID
}

// acquire 返回按 key 的互斥锁与释放函数；引用计数归零时从表里删除，避免 per-user 锁无限增长。
func (t *storageQuotaLockTable) acquire(key string) (*sync.Mutex, func()) {
	lock, release, _ := t.acquireWithHook(key)
	return lock, release
}

func (t *storageQuotaLockTable) acquireWithHook(key string) (*sync.Mutex, func(), func(string)) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.locks == nil {
		t.locks = map[string]*storageQuotaLockEntry{}
	}
	entry, ok := t.locks[key]
	if !ok {
		entry = &storageQuotaLockEntry{}
		t.locks[key] = entry
	}
	entry.refs++
	hook := t.onAcquire
	release := func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		entry.refs--
		if entry.refs <= 0 && t.locks[key] == entry {
			delete(t.locks, key)
		}
	}
	return &entry.lock, release, hook
}

// OnQuotaAcquire 注册在 WithQuota 尝试加锁前触发的观察钩子并返回注销函数，供并发锁序测试做确定性握手。
func (r *Runtime) OnQuotaAcquire(fn func(userID string)) func() {
	r.quota.mu.Lock()
	r.quota.hookSeq++
	seq := r.quota.hookSeq
	r.quota.onAcquire = fn
	r.quota.mu.Unlock()
	return func() {
		r.quota.mu.Lock()
		if r.quota.hookSeq == seq {
			r.quota.onAcquire = nil
		}
		r.quota.mu.Unlock()
	}
}

func (r *Runtime) WithQuota(userID string, fn func() error) error {
	key := storageQuotaLockKey(userID)
	lock, release, hook := r.quota.acquireWithHook(key)
	if hook != nil {
		hook(key)
	}
	lock.Lock()
	defer func() {
		lock.Unlock()
		release()
	}()
	return fn()
}

func (b *storageBreaker) breakerForKey(key string) *gobreaker.CircuitBreaker[struct{}] {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.entries == nil {
		b.entries = make(map[string]*list.Element)
	}
	if b.order == nil {
		b.order = list.New()
	}
	if elem, ok := b.entries[key]; ok {
		b.order.MoveToFront(elem)
		return elem.Value.(*storageBreakerEntry).breaker
	}
	provider, _, _ := strings.Cut(key, "\x00")
	breaker := gobreaker.NewCircuitBreaker[struct{}](gobreaker.Settings{
		Name:         "object-storage:" + provider,
		MaxRequests:  1,
		Interval:     storageBreakerWindow,
		BucketPeriod: storageBreakerBucketPeriod,
		Timeout:      b.openFor,
		ReadyToTrip: func(counts gobreaker.Counts) bool {
			return counts.ConsecutiveFailures >= storageBreakerThreshold
		},
		// 用户主动取消或 worker 退出不属于存储故障，不计入成功/失败统计。
		IsExcluded: func(err error) bool { return errors.Is(err, context.Canceled) },
		OnStateChange: func(name string, from, to gobreaker.State) {
			if to == gobreaker.StateOpen {
				slog.Warn(fmt.Sprintf("object storage circuit opened provider=%s from=%s openUntil=%s", provider, from, time.Now().UTC().Add(b.openFor).Format(time.RFC3339)))
			}
		},
	})
	elem := b.order.PushFront(&storageBreakerEntry{key: key, breaker: breaker})
	b.entries[key] = elem
	limit := b.maxEntries
	if limit <= 0 {
		limit = storageBreakerMaxEntries
	}
	for b.order.Len() > limit {
		back := b.order.Back()
		if back == nil {
			break
		}
		b.order.Remove(back)
		evicted := back.Value.(*storageBreakerEntry)
		delete(b.entries, evicted.key)
	}
	return breaker
}

func (b *storageBreaker) Execute(key string, fn func() error) error {
	_, err := b.breakerForKey(key).Execute(func() (struct{}, error) {
		return struct{}{}, fn()
	})
	return err
}

func IsCircuitOpen(err error) bool {
	return errors.Is(err, gobreaker.ErrOpenState) || errors.Is(err, gobreaker.ErrTooManyRequests)
}
