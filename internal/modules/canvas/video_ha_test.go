package canvas

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	goredis "github.com/redis/go-redis/v9"

	"mfncanvas/internal/platform/config"
)

func TestVideoAnalysisTempDirScopedToDataDirAndStartupOrphanCleanup(t *testing.T) {
	prevDataDir := config.Cfg.DataDir
	tempDataDir := t.TempDir()
	t.Setenv("DATA_DIR", tempDataDir)
	config.Cfg.DataDir = tempDataDir
	t.Cleanup(func() { config.Cfg.DataDir = prevDataDir })

	root := config.DataPath("tmp", "video-analysis")
	oldOrphan := filepath.Join(root, "session-old-orphan")
	freshOrphan := filepath.Join(root, "session-fresh-orphan")
	for _, dir := range []string{oldOrphan, freshOrphan} {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "input.media"), []byte("stale-video"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	oldTime := time.Now().Add(-2 * canvasVideoAnalysisDefaultTimeout)
	if err := os.Chtimes(oldOrphan, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}

	script := writeFakeCanvasVideoFFmpeg(t)
	v := NewVideoAnalyses(func(context.Context) (string, error) { return script, nil }, nil)
	t.Cleanup(v.Close)

	// 启动初始化必须自动清理超龄孤儿目录，且不误删新鲜目录。
	if _, err := os.Stat(oldOrphan); !os.IsNotExist(err) {
		t.Fatalf("stale orphan dir should be cleaned on startup, stat err=%v", err)
	}
	if _, err := os.Stat(freshOrphan); err != nil {
		t.Fatalf("fresh dir should not be removed on startup: %v", err)
	}

	analysis, err := v.Start(context.Background(), "owner-temp", strings.NewReader("video-bytes"), "", nil)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	dir := videoAnalysesDir(v, analysis.ID)
	rel, err := filepath.Rel(root, dir)
	if err != nil || strings.HasPrefix(rel, "..") {
		t.Fatalf("session temp dir %q must live under %q", dir, root)
	}
}

func TestVideoAnalysisTempDirBudgetEvictsExpiredThenRejectsBusy(t *testing.T) {
	prevDataDir := config.Cfg.DataDir
	tempDataDir := t.TempDir()
	t.Setenv("DATA_DIR", tempDataDir)
	config.Cfg.DataDir = tempDataDir
	t.Cleanup(func() { config.Cfg.DataDir = prevDataDir })

	v, _ := newFakeVideoAnalyses(t)
	v.maxTempBytes = 32
	ctx := context.Background()

	// 第一个活跃会话占用 20 字节（<= 32）。
	first, err := v.Start(ctx, "owner-budget", strings.NewReader(strings.Repeat("a", 20)), "", nil)
	if err != nil {
		t.Fatalf("first start: %v", err)
	}
	firstDir := videoAnalysesDir(v, first.ID)

	// 第二个会话写入 20 字节将使总占用达 40 > 32，且不存在过期会话 -> 必须返回 ErrCanvasVideoAnalysisBusy，且不泄漏配额和目录。
	if _, err := v.Start(ctx, "owner-budget", strings.NewReader(strings.Repeat("b", 20)), "", nil); !errors.Is(err, ErrCanvasVideoAnalysisBusy) {
		t.Fatalf("over temp budget err=%v, want ErrCanvasVideoAnalysisBusy", err)
	}
	active, ownerCount, entries := videoAnalysesCounts(v, "owner-budget")
	if active != 1 || ownerCount != 1 || entries != 1 {
		t.Fatalf("budget rejection leaked state: active=%d owner=%d entries=%d", active, ownerCount, entries)
	}

	// 将第一个会话标记为已过期，再次启动第二个会话应自动淘汰最旧过期会话并成功创建。
	v.mu.Lock()
	v.entries[first.ID].expiresAt = time.Now().UTC().Add(-time.Minute)
	v.mu.Unlock()

	second, err := v.Start(ctx, "owner-budget", strings.NewReader(strings.Repeat("c", 20)), "", nil)
	if err != nil {
		t.Fatalf("start after evicting expired session: %v", err)
	}
	if _, err := os.Stat(firstDir); !os.IsNotExist(err) {
		t.Fatalf("expired session dir should be evicted to free budget, stat err=%v", err)
	}
	if second.ID == "" {
		t.Fatal("expected valid replacement session id")
	}
}

func TestVideoAnalysisRedisMetadataAndCrossInstanceRehydrate(t *testing.T) {
	prevDataDir := config.Cfg.DataDir
	tempDataDir := t.TempDir()
	t.Setenv("DATA_DIR", tempDataDir)
	config.Cfg.DataDir = tempDataDir
	t.Cleanup(func() { config.Cfg.DataDir = prevDataDir })

	mr := miniredis.RunT(t)
	clientA := goredis.NewClient(&goredis.Options{Addr: mr.Addr()})
	clientB := goredis.NewClient(&goredis.Options{Addr: mr.Addr()})
	t.Cleanup(func() {
		_ = clientA.Close()
		_ = clientB.Close()
	})

	script := writeFakeCanvasVideoFFmpeg(t)
	var openCalls atomic.Int32
	sharedOpen := func(_ context.Context, owner, sourceURL string) (io.ReadCloser, error) {
		openCalls.Add(1)
		if owner != "owner-ha" || sourceURL != "/api/resources/res-video-1/file" {
			return nil, ErrCanvasVideoSourceUnavailable
		}
		return io.NopCloser(strings.NewReader("shared-cloud-video-bytes")), nil
	}

	nodeA := NewVideoAnalyses(func(context.Context) (string, error) { return script, nil }, sharedOpen)
	nodeA.tempRoot = filepath.Join(t.TempDir(), "node-a")
	nodeA.instanceID = "node-a"
	nodeA.SetRedisClient(clientA)
	t.Cleanup(nodeA.Close)

	nodeB := NewVideoAnalyses(func(context.Context) (string, error) { return script, nil }, sharedOpen)
	nodeB.tempRoot = filepath.Join(t.TempDir(), "node-b")
	nodeB.instanceID = "node-b"
	nodeB.SetRedisClient(clientB)
	t.Cleanup(nodeB.Close)

	ctx := context.Background()
	// 在实例 A 通过站内共享存储 URL 启动视频分析。
	analysis, err := nodeA.Start(ctx, "owner-ha", nil, "/api/resources/res-video-1/file", nil)
	if err != nil {
		t.Fatalf("nodeA Start: %v", err)
	}
	if !mr.Exists(canvasVideoRedisKey(analysis.ID)) {
		t.Fatalf("expected Redis metadata key %s to exist", canvasVideoRedisKey(analysis.ID))
	}

	// 其他用户不能通过实例 B 越权取帧或关闭会话。
	if _, err := nodeB.Frames(ctx, "foreign-user", analysis.ID, CanvasVideoFrameWindow{StartMs: 0, EndMs: 1000}); !errors.Is(err, ErrCanvasVideoAnalysisNotFound) {
		t.Fatalf("foreign user frames on nodeB err=%v, want ErrCanvasVideoAnalysisNotFound", err)
	}
	nodeB.End("foreign-user", analysis.ID)
	if !mr.Exists(canvasVideoRedisKey(analysis.ID)) {
		t.Fatal("foreign End must not delete Redis session metadata")
	}

	// 归属用户直接把取帧请求路由到实例 B（本地零状态）：应从 Redis 元数据 + 共享存储按需恢复并正常取帧！
	batch, err := nodeB.Frames(ctx, "owner-ha", analysis.ID, CanvasVideoFrameWindow{StartMs: 0, EndMs: 1000})
	if err != nil {
		t.Fatalf("nodeB rehydrated Frames failed: %v", err)
	}
	if len(batch.Frames) == 0 {
		t.Fatal("expected extracted frames after cross-instance rehydrate")
	}
	if openCalls.Load() != 2 {
		t.Fatalf("expected 2 shared storage open calls (nodeA start + nodeB rehydrate), got %d", openCalls.Load())
	}

	// 再次在实例 B 取帧应直接命中本机缓存，不再重复拉取共享存储。
	if _, err := nodeB.Frames(ctx, "owner-ha", analysis.ID, CanvasVideoFrameWindow{StartMs: 1000, EndMs: 2000}); err != nil {
		t.Fatalf("nodeB cached Frames failed: %v", err)
	}
	if openCalls.Load() != 2 {
		t.Fatalf("cached frames on nodeB should not reopen source, openCalls=%d", openCalls.Load())
	}

	// 在实例 B 关闭会话应同时清理 Redis 元数据。
	nodeB.End("owner-ha", analysis.ID)
	if mr.Exists(canvasVideoRedisKey(analysis.ID)) {
		t.Fatal("End on nodeB should delete Redis session metadata")
	}
	if _, err := nodeB.Frames(ctx, "owner-ha", analysis.ID, CanvasVideoFrameWindow{StartMs: 0, EndMs: 1000}); !errors.Is(err, ErrCanvasVideoAnalysisNotFound) {
		t.Fatalf("frames after End err=%v, want ErrCanvasVideoAnalysisNotFound", err)
	}
}
