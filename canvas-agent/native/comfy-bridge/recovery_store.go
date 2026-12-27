package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

const (
	defaultLocalOutputTTL         = 7 * 24 * time.Hour
	defaultLocalOutputMaxCount    = 2000
	defaultRejectedOutboxTTL      = 7 * 24 * time.Hour
	defaultRejectedOutboxMaxCount = 500
	storeMaintenanceInterval      = 30 * time.Minute
)

type recoveryStore struct {
	jobsDir     string
	outboxDir   string
	outputsDir  string
	outputToken string
	mu          sync.Mutex
}

type durableJob struct {
	Version   int           `json:"version"`
	Request   bridgeRequest `json:"request"`
	PromptID  string        `json:"promptId,omitempty"`
	CreatedAt time.Time     `json:"createdAt"`
	UpdatedAt time.Time     `json:"updatedAt"`
}

type outboxItem struct {
	Version       int       `json:"version"`
	RequestID     string    `json:"requestId"`
	Body          jsonMap   `json:"body"`
	Acknowledged  bool      `json:"acknowledged,omitempty"`
	LeaseRejected bool      `json:"leaseRejected,omitempty"`
	RejectedAt    time.Time `json:"rejectedAt,omitempty"`
	CreatedAt     time.Time `json:"createdAt"`
}

func newRecoveryStore(options bridgeOptions) (*recoveryStore, error) {
	configPath, err := bridgeOptionsPath()
	if err != nil {
		return nil, err
	}
	token, err := newOutputSessionToken()
	if err != nil {
		return nil, fmt.Errorf("生成本地结果服务会话令牌失败：%w", err)
	}
	key := sha256.Sum256([]byte(
		options.Server + "\n" + options.Token + "\n" + options.Comfy,
	))
	root := filepath.Join(
		filepath.Dir(configPath),
		"comfy-bridge-state",
		fmt.Sprintf("%x", key[:]),
	)
	store := &recoveryStore{
		jobsDir:     filepath.Join(root, "jobs"),
		outboxDir:   filepath.Join(root, "outbox"),
		outputsDir:  filepath.Join(root, "outputs"),
		outputToken: token,
	}
	for _, directory := range []string{root, store.jobsDir, store.outboxDir, store.outputsDir} {
		if err := os.MkdirAll(directory, 0700); err != nil {
			return nil, err
		}
		if err := os.Chmod(directory, 0700); err != nil {
			return nil, err
		}
	}
	return store, nil
}

// sessionToken 返回当前进程随机生成的高熵输出服务会话令牌（必要时惰性初始化，便于单测复用）。
func (store *recoveryStore) sessionToken() string {
	store.mu.Lock()
	defer store.mu.Unlock()
	if store.outputToken == "" {
		if token, err := newOutputSessionToken(); err == nil {
			store.outputToken = token
		}
	}
	return store.outputToken
}

func recoveryFilename(directory, requestID string) string {
	hash := sha256.Sum256([]byte(requestID))
	return filepath.Join(directory, fmt.Sprintf("%x.json", hash[:]))
}

func writeJSONAtomic(path string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	temporary, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	temporaryPath := temporary.Name()
	removeTemporary := true
	defer func() {
		_ = temporary.Close()
		if removeTemporary {
			_ = os.Remove(temporaryPath)
		}
	}()
	if err := temporary.Chmod(0600); err != nil {
		return err
	}
	if _, err := temporary.Write(data); err != nil {
		return err
	}
	if err := temporary.Sync(); err != nil {
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	if err := os.Rename(temporaryPath, path); err != nil {
		return err
	}
	removeTemporary = false
	return os.Chmod(path, 0600)
}

func readJSONFile(path string, target any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, target)
}

func (store *recoveryStore) saveJob(job durableJob) error {
	job.Version = 1
	if job.CreatedAt.IsZero() {
		job.CreatedAt = time.Now()
	}
	job.UpdatedAt = time.Now()
	return writeJSONAtomic(
		recoveryFilename(store.jobsDir, job.Request.ID),
		job,
	)
}

func (store *recoveryStore) loadJob(requestID string) (durableJob, error) {
	var job durableJob
	err := readJSONFile(recoveryFilename(store.jobsDir, requestID), &job)
	return job, err
}

func (store *recoveryStore) removeJob(requestID string) error {
	err := os.Remove(recoveryFilename(store.jobsDir, requestID))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func (store *recoveryStore) saveOutbox(item outboxItem) error {
	store.mu.Lock()
	defer store.mu.Unlock()
	return store.saveOutboxLocked(item)
}

func (store *recoveryStore) saveOutboxLocked(item outboxItem) error {
	item.Version = 1
	if item.CreatedAt.IsZero() {
		item.CreatedAt = time.Now()
	}
	return writeJSONAtomic(
		recoveryFilename(store.outboxDir, item.RequestID),
		item,
	)
}

func (store *recoveryStore) loadOutboxLocked(requestID string) (outboxItem, error) {
	var item outboxItem
	err := readJSONFile(recoveryFilename(store.outboxDir, requestID), &item)
	return item, err
}

func (store *recoveryStore) hasOutbox(requestID string) bool {
	store.mu.Lock()
	defer store.mu.Unlock()
	_, err := os.Stat(recoveryFilename(store.outboxDir, requestID))
	return err == nil
}

func (store *recoveryStore) replaceOutboxLease(
	requestID, leaseToken string,
) (bool, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	item, err := store.loadOutboxLocked(requestID)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if item.Body == nil {
		return false, errors.New("Bridge 本地待回传结果无效")
	}
	item.Body["leaseToken"] = leaseToken
	item.LeaseRejected = false
	item.RejectedAt = time.Time{}
	return true, store.saveOutboxLocked(item)
}

func (store *recoveryStore) rejectOutboxLease(
	requestID, leaseToken string,
) error {
	store.mu.Lock()
	defer store.mu.Unlock()
	item, err := store.loadOutboxLocked(requestID)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil || stringValue(item.Body["leaseToken"]) != leaseToken {
		return err
	}
	item.LeaseRejected = true
	if item.RejectedAt.IsZero() {
		item.RejectedAt = time.Now().UTC()
	}
	return store.saveOutboxLocked(item)
}

func (store *recoveryStore) acknowledgeOutboxLease(
	requestID, leaseToken string,
) error {
	store.mu.Lock()
	defer store.mu.Unlock()
	item, err := store.loadOutboxLocked(requestID)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil || stringValue(item.Body["leaseToken"]) != leaseToken {
		return err
	}
	item.Acknowledged = true
	return store.saveOutboxLocked(item)
}

func (store *recoveryStore) removeOutboxLease(
	requestID, leaseToken string,
) error {
	store.mu.Lock()
	defer store.mu.Unlock()
	item, err := store.loadOutboxLocked(requestID)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil || stringValue(item.Body["leaseToken"]) != leaseToken {
		return err
	}
	err = os.Remove(recoveryFilename(store.outboxDir, requestID))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func loadRecoveryFiles[T any](directory string) []T {
	entries, err := os.ReadDir(directory)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ComfyUI Bridge 读取恢复目录失败：%v\n", err)
		return nil
	}
	items := make([]T, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		var item T
		if err := readJSONFile(filepath.Join(directory, entry.Name()), &item); err != nil {
			fmt.Fprintf(os.Stderr, "ComfyUI Bridge 读取恢复文件失败（%s）：%v\n", entry.Name(), err)
			continue
		}
		items = append(items, item)
	}
	return items
}

type indexedFile struct {
	path      string
	timestamp time.Time
}

// cleanupExpiredOutputs 按 TTL（默认 7 天）和数量上限（默认 2000）清理 outputsDir 索引文件，防止本地磁盘无限增长。
func (store *recoveryStore) cleanupExpiredOutputs(now time.Time, ttl time.Duration, maxCount int) int {
	store.mu.Lock()
	defer store.mu.Unlock()
	entries, err := os.ReadDir(store.outputsDir)
	if err != nil {
		return 0
	}
	removed := 0
	survivors := make([]indexedFile, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		fullPath := filepath.Join(store.outputsDir, entry.Name())
		info, statErr := entry.Info()
		if statErr != nil {
			continue
		}
		ts := info.ModTime()
		var item localOutput
		if readErr := readJSONFile(fullPath, &item); readErr == nil && !item.CreatedAt.IsZero() {
			ts = item.CreatedAt
		}
		if ttl > 0 && now.Sub(ts) >= ttl {
			if os.Remove(fullPath) == nil {
				removed++
			}
			continue
		}
		survivors = append(survivors, indexedFile{path: fullPath, timestamp: ts})
	}
	if maxCount > 0 && len(survivors) > maxCount {
		sort.Slice(survivors, func(i, j int) bool {
			return survivors[i].timestamp.Before(survivors[j].timestamp)
		})
		excess := len(survivors) - maxCount
		for i := 0; i < excess; i++ {
			if os.Remove(survivors[i].path) == nil {
				removed++
			}
		}
	}
	return removed
}

// cleanupRejectedOutbox 仅按 TTL（默认 7 天）和数量上限（默认 500）清理 LeaseRejected=true 的失效 outbox，
// 绝不删除正常待投递或等待服务端回收确认的 outbox。
func (store *recoveryStore) cleanupRejectedOutbox(now time.Time, ttl time.Duration, maxCount int) int {
	store.mu.Lock()
	defer store.mu.Unlock()
	entries, err := os.ReadDir(store.outboxDir)
	if err != nil {
		return 0
	}
	removed := 0
	rejected := make([]indexedFile, 0)
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		fullPath := filepath.Join(store.outboxDir, entry.Name())
		var item outboxItem
		if err := readJSONFile(fullPath, &item); err != nil || !item.LeaseRejected {
			continue
		}
		ts := item.RejectedAt
		if ts.IsZero() {
			ts = item.CreatedAt
		}
		if ts.IsZero() {
			if info, statErr := entry.Info(); statErr == nil {
				ts = info.ModTime()
			}
		}
		if ttl > 0 && now.Sub(ts) >= ttl {
			if os.Remove(fullPath) == nil {
				removed++
			}
			continue
		}
		rejected = append(rejected, indexedFile{path: fullPath, timestamp: ts})
	}
	if maxCount > 0 && len(rejected) > maxCount {
		sort.Slice(rejected, func(i, j int) bool {
			return rejected[i].timestamp.Before(rejected[j].timestamp)
		})
		excess := len(rejected) - maxCount
		for i := 0; i < excess; i++ {
			if os.Remove(rejected[i].path) == nil {
				removed++
			}
		}
	}
	return removed
}

func maintenanceLoop(ctx context.Context, store *recoveryStore) {
	ticker := time.NewTicker(storeMaintenanceInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			store.cleanupExpiredOutputs(now, defaultLocalOutputTTL, defaultLocalOutputMaxCount)
			store.cleanupRejectedOutbox(now, defaultRejectedOutboxTTL, defaultRejectedOutboxMaxCount)
		}
	}
}
