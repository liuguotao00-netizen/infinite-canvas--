package logs

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/robfig/cron/v3"

	"mfncanvas/internal/platform/observability"
)

const defaultSchedulerStopTimeout = 5 * time.Second

type Cleanup struct {
	mu          sync.Mutex
	cron        *cron.Cron
	jobCtx      context.Context
	load        func() (string, int, error)
	run         func(context.Context, int) (int, error)
	stopTimeout time.Duration
}

func NewCleanup(load func() (string, int, error), run func(context.Context, int) (int, error)) *Cleanup {
	return &Cleanup{load: load, run: run, stopTimeout: defaultSchedulerStopTimeout}
}

func (s *Cleanup) Run(ctx context.Context) error {
	jobCtx, cancelJobs := context.WithCancel(ctx)
	defer cancelJobs()
	s.mu.Lock()
	c := cron.New()
	s.cron = c
	s.jobCtx = jobCtx
	c.Start()
	s.mu.Unlock()
	s.Refresh()
	<-ctx.Done()
	cancelJobs()
	s.mu.Lock()
	s.cron = nil
	s.mu.Unlock()
	// 等待在途任务，但受 stopTimeout 保护，避免不响应取消的任务无限阻塞关停。
	stopDone := c.Stop().Done()
	timeout := s.stopTimeout
	if timeout <= 0 {
		timeout = defaultSchedulerStopTimeout
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-stopDone:
	case <-timer.C:
		slog.Warn(fmt.Sprintf("stop ai log cleanup scheduler timeout=%s", timeout))
	}
	return nil
}

func (s *Cleanup) Refresh() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cron == nil {
		return
	}
	for _, e := range s.cron.Entries() {
		s.cron.Remove(e.ID)
	}
	spec, days, err := s.load()
	if err != nil {
		slog.Warn(fmt.Sprintf("load Cleanup schedule failed err=%v", err))
		return
	}
	if spec == "" {
		return
	}
	jobCtx := s.jobCtx
	if jobCtx == nil {
		jobCtx = context.Background()
	}
	if _, err := s.cron.AddFunc(spec, func() {
		defer observability.RecoverGoroutine("logs_cleanup", nil)
		removed, err := s.run(jobCtx, days)
		if err != nil {
			slog.Warn(fmt.Sprintf("scheduled ai log cleanup failed err=%v", err))
			return
		}
		slog.Warn(fmt.Sprintf("scheduled ai log cleanup done removed=%d retentionDays=%d", removed, days))
	}); err != nil {
		slog.Warn(fmt.Sprintf("add Cleanup cron failed cron=%s err=%v", spec, err))
	}
}
