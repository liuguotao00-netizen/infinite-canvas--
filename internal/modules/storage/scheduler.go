package storage

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/robfig/cron/v3"
)

const defaultCapacityStopTimeout = 5 * time.Second

type Capacity struct {
	mu          sync.Mutex
	cron        *cron.Cron
	jobCtx      context.Context
	load        func() (string, error)
	run         func(context.Context)
	stopTimeout time.Duration
}

func NewCapacity(load func() (string, error), run func(context.Context)) *Capacity {
	return &Capacity{load: load, run: run, stopTimeout: defaultCapacityStopTimeout}
}

func (c *Capacity) Run(ctx context.Context) error {
	jobCtx, cancelJobs := context.WithCancel(ctx)
	defer cancelJobs()
	c.mu.Lock()
	runner := cron.New()
	c.cron = runner
	c.jobCtx = jobCtx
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

func (c *Capacity) Refresh() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cron == nil {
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
	if _, err := c.cron.AddFunc(spec, func() { c.run(jobCtx) }); err != nil {
		slog.Warn(fmt.Sprintf("add Capacity cron failed cron=%s err=%v", spec, err))
	}
}
