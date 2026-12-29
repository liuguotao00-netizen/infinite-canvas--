package bootstrap

import (
	"io"
	"log/slog"
	"strconv"
	"sync"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"mfncanvas/internal/shared/taskstate"
)

func TestTaskTerminalDispatcherLocalAndNonBlockingQueueOverflow(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	// 使用未连接的 redis client 仅开启异步队列路径，验证队列满时绝不阻塞主调用方。
	dummyRedis := goredis.NewClient(&goredis.Options{Addr: "127.0.0.1:0"})
	defer func() { _ = dummyRedis.Close() }()

	dispatcher := newTaskTerminalDispatcher("inst-A", dummyRedis, logger)
	var mu sync.Mutex
	var received []string
	dispatcher.BindLocal(func(taskID string) {
		mu.Lock()
		received = append(received, taskID)
		mu.Unlock()
	})

	start := time.Now()
	total := taskTerminalQueueCapacity + 32
	for i := 0; i < total; i++ {
		dispatcher.Dispatch("task-"+strconv.Itoa(i), taskstate.TaskStatusSucceeded)
	}
	elapsed := time.Since(start)
	if elapsed > 200*time.Millisecond {
		t.Fatalf("Dispatch 在 Redis 队列溢出时不得阻塞调用方，耗时=%s", elapsed)
	}
	mu.Lock()
	gotLocal := len(received)
	mu.Unlock()
	if gotLocal != total {
		t.Fatalf("本机直推应收到全部 %d 次终态通知，实际 %d", total, gotLocal)
	}
	if len(dispatcher.queue) != taskTerminalQueueCapacity {
		t.Fatalf("异步有界队列应填满至上限 %d，实际 %d", taskTerminalQueueCapacity, len(dispatcher.queue))
	}
}

func TestParseTaskDonePayloadAndOriginSkip(t *testing.T) {
	taskID, origin := parseTaskDonePayload(`{"taskId":"task-42","origin":"inst-A"}`)
	if taskID != "task-42" || origin != "inst-A" {
		t.Fatalf("解析 JSON 信封失败: taskID=%q origin=%q", taskID, origin)
	}
	plainTaskID, plainOrigin := parseTaskDonePayload("  task-legacy-9  ")
	if plainTaskID != "task-legacy-9" || plainOrigin != "" {
		t.Fatalf("解析纯文本载荷失败: taskID=%q origin=%q", plainTaskID, plainOrigin)
	}
	emptyID, emptyOrigin := parseTaskDonePayload("   ")
	if emptyID != "" || emptyOrigin != "" {
		t.Fatalf("空白载荷应返回空: taskID=%q origin=%q", emptyID, emptyOrigin)
	}
}
