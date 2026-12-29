package canvas

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/kernel"
	platformredis "mfncanvas/internal/platform/redis"
)

const (
	canvasVideoTempSubdirPrefix = "session-"
	canvasVideoRedisOpTimeout   = 3 * time.Second
	canvasVideoRehydrateTimeout = 60 * time.Second
)

type canvasVideoSessionRecord struct {
	ID         string `json:"id"`
	Owner      string `json:"owner"`
	DurationMs int64  `json:"durationMs"`
	SourceURL  string `json:"sourceUrl,omitempty"`
	InstanceID string `json:"instanceId"`
	ExpiresAt  string `json:"expiresAt"`
}

// SetRedisClient 注入可选的 Redis 客户端用于跨实例同步视频分析会话元数据与按需恢复。
func (v *VideoAnalyses) SetRedisClient(client *goredis.Client) {
	if v == nil {
		return
	}
	v.redisMu.Lock()
	v.redis = client
	v.redisMu.Unlock()
}

func (v *VideoAnalyses) redisClient() *goredis.Client {
	if v == nil {
		return nil
	}
	v.redisMu.RLock()
	client := v.redis
	v.redisMu.RUnlock()
	return client
}

func canvasVideoRedisKey(id string) string {
	return platformredis.Key("canvas", "video-analysis", "session", strings.TrimSpace(id))
}

func (v *VideoAnalyses) tempDirRoot() string {
	if root := strings.TrimSpace(v.tempRoot); root != "" {
		return root
	}
	return config.DataPath("tmp", "video-analysis")
}

func (v *VideoAnalyses) tempBudgetLimit() int64 {
	if v.maxTempBytes > 0 {
		return v.maxTempBytes
	}
	return DefaultMaxCanvasVideoTempBytes
}

func (v *VideoAnalyses) effectiveMaxInputBytes() int64 {
	if v.maxInputBytes > 0 {
		return v.maxInputBytes
	}
	return MaxCanvasAnalysisVideoBytes
}

func (v *VideoAnalyses) rootShutdownCtx() context.Context {
	if v != nil && v.shutdownCtx != nil {
		return v.shutdownCtx
	}
	return context.Background()
}

// evictExpiredSessions 按最旧优先淘汰已过期的内存会话，释放磁盘空间与预占账本。
func (v *VideoAnalyses) evictExpiredSessions() int {
	type candidate struct {
		id        string
		task      *canvasVideoAnalysis
		createdAt time.Time
	}
	now := time.Now().UTC()
	v.mu.Lock()
	expired := make([]candidate, 0)
	for id, task := range v.entries {
		if task == nil {
			continue
		}
		if task.ctx.Err() != nil || (!task.expiresAt.IsZero() && !now.Before(task.expiresAt)) {
			expired = append(expired, candidate{id: id, task: task, createdAt: task.createdAt})
		}
	}
	v.mu.Unlock()
	sort.Slice(expired, func(i, j int) bool {
		return expired[i].createdAt.Before(expired[j].createdAt)
	})
	for _, item := range expired {
		v.remove(item.id, item.task)
	}
	return len(expired)
}

// canvasVideoTempBudgetFullError 构造临时存储配额满的可重试业务错误：
// errors.Is(err, ErrCanvasVideoTempBudgetFull) 为 true，且不与单会话取帧锁冲突 ErrCanvasVideoAnalysisBusy 混用。
func canvasVideoTempBudgetFullError() error {
	appErr := kernel.NewBusinessErrorWithCause(
		kernel.ReasonCanvasVideoAnalysisBusy,
		ErrCanvasVideoTempBudgetFull.Error(),
		ErrCanvasVideoTempBudgetFull,
	)
	appErr.Retryable = true
	return appErr
}

// knownVideoContentLength 提取视频输入流已知且合法的字节长度；未知或无法确认时返回 0。
func knownVideoContentLength(r io.Reader) int64 {
	if r == nil {
		return 0
	}
	switch typed := r.(type) {
	case SizedReader:
		if n := typed.ContentLength(); n > 0 {
			return n
		}
	case *multipart.Part:
		if raw := strings.TrimSpace(typed.Header.Get("Content-Length")); raw != "" {
			if n, err := strconv.ParseInt(raw, 10, 64); err == nil && n > 0 {
				return n
			}
		}
	case interface{ Size() int64 }:
		if n := typed.Size(); n > 0 {
			return n
		}
	case interface{ Len() int }:
		if n := typed.Len(); n > 0 {
			return int64(n)
		}
	case interface{ Stat() (os.FileInfo, error) }:
		if info, err := typed.Stat(); err == nil && info != nil && info.Mode().IsRegular() && info.Size() > 0 {
			return info.Size()
		}
	}
	return 0
}

// reserveTempBudget 在视频下载落盘前预占临时目录配额：
// 已知合法 Content-Length 时按实际体积预占（恢复小视频并发准备吞吐）；
// 仅在未知长度时才按单文件上限（默认 100 MB）悲观预占，防止并发写穿总磁盘预算。
func (v *VideoAnalyses) reserveTempBudget(expectedBytes int64) (int64, error) {
	limit := v.tempBudgetLimit()
	if limit <= 0 {
		return 0, nil
	}
	maxInput := v.effectiveMaxInputBytes()
	planned := expectedBytes
	if planned <= 0 || planned > maxInput {
		planned = maxInput
	}
	if planned > limit {
		planned = limit
	}
	tryReserve := func() bool {
		v.mu.Lock()
		defer v.mu.Unlock()
		if v.reservedTempBytes+planned <= limit {
			v.reservedTempBytes += planned
			return true
		}
		return false
	}
	if tryReserve() {
		return planned, nil
	}
	v.CleanupOrphanDirs(v.orphanMaxAge)
	v.evictExpiredSessions()
	if tryReserve() {
		return planned, nil
	}
	return 0, canvasVideoTempBudgetFullError()
}

// adjustTempBudget 在视频落盘后将预占字节修正为实际写入字节；若增额超限则保持原预占并返回配额满错误。
func (v *VideoAnalyses) adjustTempBudget(prevReserved, actualBytes int64) (int64, error) {
	limit := v.tempBudgetLimit()
	if limit <= 0 {
		return 0, nil
	}
	tryAdjust := func() bool {
		v.mu.Lock()
		defer v.mu.Unlock()
		next := v.reservedTempBytes - prevReserved + actualBytes
		if next < 0 {
			next = 0
		}
		if next <= limit {
			v.reservedTempBytes = next
			return true
		}
		return false
	}
	if tryAdjust() {
		return actualBytes, nil
	}
	v.CleanupOrphanDirs(v.orphanMaxAge)
	v.evictExpiredSessions()
	if tryAdjust() {
		return actualBytes, nil
	}
	return prevReserved, canvasVideoTempBudgetFullError()
}

func (v *VideoAnalyses) releaseTempBudget(bytes int64) {
	if bytes <= 0 {
		return
	}
	v.mu.Lock()
	v.releaseTempBudgetLocked(bytes)
	v.mu.Unlock()
}

func (v *VideoAnalyses) releaseTempBudgetLocked(bytes int64) {
	if bytes <= 0 {
		return
	}
	v.reservedTempBytes -= bytes
	if v.reservedTempBytes < 0 {
		v.reservedTempBytes = 0
	}
}

func (v *VideoAnalyses) sessionTimeout() time.Duration {
	if v.timeout > 0 {
		return v.timeout
	}
	return canvasVideoAnalysisDefaultTimeout
}

func (v *VideoAnalyses) createSessionTempDir() (string, error) {
	root := v.tempDirRoot()
	if err := os.MkdirAll(root, 0o750); err != nil {
		return "", err
	}
	return os.MkdirTemp(root, canvasVideoTempSubdirPrefix+"*")
}

func isCanvasVideoTempDirName(name string) bool {
	return strings.HasPrefix(name, canvasVideoTempSubdirPrefix)
}

// CleanupOrphanDirs 扫描受控临时目录 DATA_DIR/tmp/video-analysis，清理不在活跃会话中且已超龄的孤儿目录。
func (v *VideoAnalyses) CleanupOrphanDirs(maxAge time.Duration) int {
	if v == nil {
		return 0
	}
	if maxAge <= 0 {
		maxAge = canvasVideoAnalysisDefaultTimeout
	}
	root := v.tempDirRoot()
	entries, err := os.ReadDir(root)
	if err != nil {
		if !os.IsNotExist(err) {
			slog.Warn("scan canvas video analysis temp dir failed", "dir", root, "err", err)
		}
		return 0
	}
	activeDirs := v.activeDirSet()
	now := time.Now()
	removed := 0
	for _, entry := range entries {
		if !entry.IsDir() || !isCanvasVideoTempDirName(entry.Name()) {
			continue
		}
		full := filepath.Join(root, entry.Name())
		if _, active := activeDirs[filepath.Clean(full)]; active {
			continue
		}
		info, statErr := entry.Info()
		if statErr != nil {
			continue
		}
		if now.Sub(info.ModTime()) < maxAge {
			continue
		}
		if rmErr := os.RemoveAll(full); rmErr == nil {
			removed++
		}
	}
	return removed
}

func (v *VideoAnalyses) activeDirSet() map[string]struct{} {
	v.mu.Lock()
	defer v.mu.Unlock()
	dirs := make(map[string]struct{}, len(v.entries))
	for _, task := range v.entries {
		if task != nil && task.dir != "" {
			dirs[filepath.Clean(task.dir)] = struct{}{}
		}
	}
	return dirs
}

func measureTempDirBytes(root string) int64 {
	var total int64
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() || d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		info, infoErr := d.Info()
		if infoErr != nil {
			return nil
		}
		total += info.Size()
		return nil
	})
	return total
}

// ensureTempBudget 校验受控临时目录总占用是否超出硬上限（默认 1 GiB）；
// 超限时先清理超龄孤儿目录并按最旧优先淘汰已过期会话，仍超限则返回 ErrCanvasVideoTempBudgetFull。
func (v *VideoAnalyses) ensureTempBudget(incomingBytes int64) error {
	limit := v.tempBudgetLimit()
	if limit <= 0 {
		return nil
	}
	root := v.tempDirRoot()
	if measureTempDirBytes(root)+incomingBytes <= limit {
		return nil
	}
	// 先回收超龄孤儿目录。
	v.CleanupOrphanDirs(v.orphanMaxAge)
	if measureTempDirBytes(root)+incomingBytes <= limit {
		return nil
	}
	// 再按最旧优先淘汰已过期的内存会话目录。
	type candidate struct {
		id        string
		task      *canvasVideoAnalysis
		createdAt time.Time
	}
	now := time.Now().UTC()
	v.mu.Lock()
	expired := make([]candidate, 0)
	for id, task := range v.entries {
		if task == nil {
			continue
		}
		if task.ctx.Err() != nil || (!task.expiresAt.IsZero() && !now.Before(task.expiresAt)) {
			expired = append(expired, candidate{id: id, task: task, createdAt: task.createdAt})
		}
	}
	v.mu.Unlock()
	sort.Slice(expired, func(i, j int) bool {
		return expired[i].createdAt.Before(expired[j].createdAt)
	})
	for _, item := range expired {
		v.remove(item.id, item.task)
		if measureTempDirBytes(root)+incomingBytes <= limit {
			return nil
		}
	}
	if measureTempDirBytes(root)+incomingBytes > limit {
		return canvasVideoTempBudgetFullError()
	}
	return nil
}

func (v *VideoAnalyses) writeVideoTempInput(ctx context.Context, input string, upload io.Reader, videoURL string) (int64, error) {
	file, err := os.Create(input)
	if err != nil {
		return 0, errors.New("无法写入视频分析临时文件")
	}
	maxInputBytes := v.maxInputBytes
	if maxInputBytes <= 0 {
		maxInputBytes = MaxCanvasAnalysisVideoBytes
	}
	written, copyErr := io.Copy(file, io.LimitReader(upload, maxInputBytes+1))
	closeErr := file.Close()
	if copyErr != nil {
		var diskErr *os.PathError
		if videoURL != "" && ctx.Err() == nil && !errors.As(copyErr, &diskErr) {
			return 0, ErrCanvasVideoSourceUnavailable
		}
		return 0, copyErr
	}
	if closeErr != nil || written == 0 {
		return 0, errors.New("视频文件为空或写入失败")
	}
	if written > maxInputBytes {
		return 0, ErrCanvasVideoTooLarge
	}
	return written, nil
}

func (v *VideoAnalyses) saveSessionToRedis(id string, task *canvasVideoAnalysis) {
	client := v.redisClient()
	if client == nil || task == nil {
		return
	}
	ttl := time.Until(task.expiresAt)
	if ttl < time.Second {
		ttl = time.Second
	}
	record := canvasVideoSessionRecord{
		ID:         id,
		Owner:      task.owner,
		DurationMs: task.durationMs,
		SourceURL:  task.sourceURL,
		InstanceID: v.instanceID,
		ExpiresAt:  task.expiresAt.UTC().Format(time.RFC3339Nano),
	}
	raw, err := json.Marshal(record)
	if err != nil {
		return
	}
	ctx, cancel := kernel.BoundedContext(canvasVideoRedisOpTimeout)
	defer cancel()
	if err := client.Set(ctx, canvasVideoRedisKey(id), string(raw), ttl).Err(); err != nil {
		slog.Warn("canvas video session redis save failed", "session_id", id, "err", err)
	}
}

func (v *VideoAnalyses) loadSessionFromRedis(ctx context.Context, id string) (*canvasVideoSessionRecord, error) {
	client := v.redisClient()
	if client == nil {
		return nil, nil
	}
	opCtx, cancel := context.WithTimeout(kernel.EnsureContext(ctx), canvasVideoRedisOpTimeout)
	defer cancel()
	raw, err := client.Get(opCtx, canvasVideoRedisKey(id)).Result()
	if err != nil {
		if errors.Is(err, goredis.Nil) {
			return nil, nil
		}
		return nil, err
	}
	var record canvasVideoSessionRecord
	if err := json.Unmarshal([]byte(raw), &record); err != nil {
		return nil, err
	}
	return &record, nil
}

func (v *VideoAnalyses) deleteSessionFromRedis(owner, id string, ownerVerified bool) {
	client := v.redisClient()
	if client == nil {
		return
	}
	ctx, cancel := kernel.BoundedContext(canvasVideoRedisOpTimeout)
	defer cancel()
	key := canvasVideoRedisKey(id)
	if !ownerVerified {
		raw, err := client.Get(ctx, key).Result()
		if err != nil {
			return
		}
		var record canvasVideoSessionRecord
		if err := json.Unmarshal([]byte(raw), &record); err != nil || record.Owner != owner {
			return
		}
	}
	if err := client.Del(ctx, key).Err(); err != nil {
		slog.Warn("canvas video session redis delete failed", "session_id", id, "err", err)
	}
}

// rehydrateFromRedis 在跨实例请求命中本机缓存缺失时，依据 Redis 会话元数据与共享存储源 URL 按需恢复本地视频缓存。
func (v *VideoAnalyses) rehydrateFromRedis(ctx context.Context, owner, id string) (*canvasVideoAnalysis, error) {
	if v.redisClient() == nil || v.open == nil {
		return nil, nil
	}
	record, err := v.loadSessionFromRedis(ctx, id)
	if err != nil {
		slog.Warn("canvas video session redis lookup failed", "session_id", id, "err", err)
		return nil, nil
	}
	if record == nil || record.Owner != owner || strings.TrimSpace(record.SourceURL) == "" {
		return nil, nil
	}
	expiresAt, parseErr := time.Parse(time.RFC3339Nano, record.ExpiresAt)
	if parseErr != nil || !time.Now().UTC().Before(expiresAt) {
		return nil, nil
	}
	result, err, _ := v.rehydrate.Do(owner+":"+id, func() (any, error) {
		if existing := v.lookup(owner, id); existing != nil {
			return existing, nil
		}
		remaining := time.Until(expiresAt)
		if remaining <= 0 {
			return nil, ErrCanvasVideoAnalysisNotFound
		}
		if !v.reserve(owner) {
			return nil, ErrCanvasVideoAnalysisBusy
		}
		published := false
		defer func() {
			if !published {
				v.release(owner)
			}
		}()
		// 绑定实例级 shutdownCtx 派生独立 60s 超时上下文，杜绝首个请求断连取消 singleflight 连坐并发方。
		rehydrateCtx, cancelRehydrate := context.WithTimeout(v.rootShutdownCtx(), canvasVideoRehydrateTimeout)
		defer cancelRehydrate()

		ffmpeg, err := v.prepare(rehydrateCtx)
		if err != nil {
			if rehydrateCtx.Err() != nil {
				return nil, rehydrateCtx.Err()
			}
			return nil, fmt.Errorf("%w: %v", ErrCanvasVideoNoDecoder, err)
		}
		source, err := v.open(rehydrateCtx, owner, record.SourceURL)
		if err != nil {
			return nil, err
		}
		defer source.Close()
		stop := context.AfterFunc(rehydrateCtx, func() { _ = source.Close() })
		defer stop()

		knownBytes := knownVideoContentLength(source)
		if knownBytes > v.effectiveMaxInputBytes() {
			return nil, ErrCanvasVideoTooLarge
		}
		reservedBytes, err := v.reserveTempBudget(knownBytes)
		if err != nil {
			return nil, err
		}
		defer func() {
			if !published {
				v.releaseTempBudget(reservedBytes)
			}
		}()

		dir, err := v.createSessionTempDir()
		if err != nil {
			return nil, errors.New("无法创建视频分析临时目录")
		}
		defer func() {
			if !published {
				_ = os.RemoveAll(dir)
			}
		}()

		input := filepath.Join(dir, "input.media")
		writtenBytes, err := v.writeVideoTempInput(rehydrateCtx, input, source, record.SourceURL)
		if err != nil {
			return nil, err
		}
		reservedBytes, err = v.adjustTempBudget(reservedBytes, writtenBytes)
		if err != nil {
			return nil, err
		}
		if err := v.ensureTempBudget(0); err != nil {
			return nil, err
		}
		durationMs := record.DurationMs
		if durationMs <= 0 {
			probeCtx, cancelProbe := context.WithDeadline(rehydrateCtx, time.Now().Add(canvasVideoAnalysisDefaultTimeout))
			probed, probeErr := readCanvasVideoDuration(probeCtx, ffmpeg, input)
			cancelProbe()
			if probeErr != nil {
				return nil, probeErr
			}
			durationMs = probed
		}
		taskCtx, cancel := kernel.BoundedContextDeadline(expiresAt)
		if err := taskCtx.Err(); err != nil {
			cancel()
			return nil, ErrCanvasVideoAnalysisNotFound
		}
		task := &canvasVideoAnalysis{
			owner: owner, dir: dir, input: input, ffmpeg: ffmpeg, sourceURL: record.SourceURL,
			durationMs: durationMs, sizeBytes: writtenBytes, reservedBytes: reservedBytes,
			createdAt: time.Now().UTC(), expiresAt: expiresAt, ctx: taskCtx, cancel: cancel,
		}
		v.mu.Lock()
		if v.closed {
			v.mu.Unlock()
			cancel()
			return nil, context.Canceled
		}
		v.entries[id] = task
		v.mu.Unlock()
		published = true
		context.AfterFunc(taskCtx, func() { v.remove(id, task) })
		return task, nil
	})
	if err != nil {
		return nil, err
	}
	if result == nil {
		return nil, nil
	}
	return result.(*canvasVideoAnalysis), nil
}
