package storage

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/robfig/cron/v3"

	"mfncanvas/internal/platform/observability"
)

const defaultCapacityStopTimeout = 5 * time.Second

// Capacity 是存储容量定时巡检调度器。
// 通过零参构造并在 Run 时绑定计划/执行回调，避免与 storageService 装配产生双向延迟引用。
type Capacity struct {
	mu          sync.Mutex
	cron        *cron.Cron
	jobCtx      context.Context
	load        func() (string, error)
	run         func(context.Context)
	stopTimeout time.Duration
}

// NewCapacity 构造不可变句柄的容量调度器，可在 storageService 构造前将 Refresh 回调直接注入。
func NewCapacity() *Capacity {
	return &Capacity{stopTimeout: defaultCapacityStopTimeout}
}

// Run 绑定计划读取与巡检执行回调并运行定时调度，ctx 取消后在 stopTimeout 内等待在途任务收尾。
func (c *Capacity) Run(ctx context.Context, load func() (string, error), run func(context.Context)) error {
	jobCtx, cancelJobs := context.WithCancel(ctx)
	defer cancelJobs()
	c.mu.Lock()
	runner := cron.New()
	c.cron = runner
	c.jobCtx = jobCtx
	c.load = load
	c.run = run
	runner.Start()
	c.mu.Unlock()
	c.Refresh()
	<-ctx.Done()
	cancelJobs()
	c.mu.Lock()
	c.cron = nil
	c.mu.Unlock()
	// 等待在途任务，但受 stopTimeout 保护，避免不响应取消的任务无限阻塞关停。
	stopDone := runner.Stop().Done()
	timeout := c.stopTimeout
	if timeout <= 0 {
		timeout = defaultCapacityStopTimeout
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-stopDone:
	case <-timer.C:
		slog.Warn(fmt.Sprintf("stop storage capacity scheduler timeout=%s", timeout))
	}
	return nil
}

// Refresh 重新加载存储容量巡检 cron 计划；调度未启动或已停止时为安全空操作。
func (c *Capacity) Refresh() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cron == nil || c.load == nil || c.run == nil {
		return
	}
	for _, e := range c.cron.Entries() {
		c.cron.Remove(e.ID)
	}
	spec, err := c.load()
	if err != nil {
		slog.Warn(fmt.Sprintf("load Capacity schedule failed err=%v", err))
		return
	}
	if spec == "" {
		return
	}
	jobCtx := c.jobCtx
	if jobCtx == nil {
		jobCtx = context.Background()
	}
	run := c.run
	if _, err := c.cron.AddFunc(spec, func() {
		defer observability.RecoverGoroutine("storage_worker", nil)
		run(jobCtx)
	}); err != nil {
		slog.Warn(fmt.Sprintf("add Capacity cron failed cron=%s err=%v", spec, err))
	}
}
