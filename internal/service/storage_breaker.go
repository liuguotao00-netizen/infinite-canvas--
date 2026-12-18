package service

import (
	"context"
	"errors"
	"log"
	"strings"
	"sync"
	"time"

	"mfncanvas/internal/model"
)

const (
	storageBreakerWindow    = 5 * time.Minute
	storageBreakerThreshold = 3
	storageBreakerOpenFor   = 5 * time.Minute
)

var errStorageCircuitOpen = errors.New("对象存储连续写入失败，已暂停直传")

type storageBreakerState struct {
	failures  []time.Time
	openUntil time.Time
}

type storageBreaker struct {
	mu     sync.Mutex
	states map[string]*storageBreakerState
}

var mediaStorageBreaker = &storageBreaker{states: map[string]*storageBreakerState{}}

type storageQuotaLockTable struct {
	mu    sync.Mutex
	locks map[string]*sync.Mutex
}

var storageQuotaLocks storageQuotaLockTable

func storageQuotaLockKey(userID string) string {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return "__global__"
	}
	return userID
}

func (t *storageQuotaLockTable) acquire(key string) *sync.Mutex {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.locks == nil {
		t.locks = map[string]*sync.Mutex{}
	}
	lock, ok := t.locks[key]
	if !ok {
		lock = &sync.Mutex{}
		t.locks[key] = lock
	}
	return lock
}

func withStorageQuota(userID string, fn func() error) error {
	lock := storageQuotaLocks.acquire(storageQuotaLockKey(userID))
	lock.Lock()
	defer lock.Unlock()
	return fn()
}

func storageBreakerKey(provider model.StorageProvider) string {
	return strings.Join([]string{strings.ToLower(firstNonEmpty(provider.Vendor, provider.Type)), provider.Endpoint, provider.Bucket}, "\x00")
}

func (b *storageBreaker) isOpen(key string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	state := b.states[key]
	return state != nil && time.Now().Before(state.openUntil)
}

func (b *storageBreaker) record(key string, err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err == nil {
		delete(b.states, key)
		return
	}
	if errors.Is(err, context.Canceled) {
		return
	}
	now := time.Now()
	state := b.states[key]
	if state == nil {
		state = &storageBreakerState{}
		b.states[key] = state
	}
	recent := state.failures[:0]
	for _, at := range state.failures {
		if now.Sub(at) < storageBreakerWindow {
			recent = append(recent, at)
		}
	}
	state.failures = append(recent, now)
	if len(state.failures) >= storageBreakerThreshold {
		state.openUntil = now.Add(storageBreakerOpenFor)
		state.failures = nil
		provider, _, _ := strings.Cut(key, "\x00")
		log.Printf("object storage circuit opened provider=%s openUntil=%s", provider, state.openUntil.Format(time.RFC3339))
	}
}
