package workflows

import (
	"context"
	"fmt"
	"log/slog"
	"time"
)

const InspectTimeout = 30 * time.Second
const comfyBridgePollInterval = 5 * time.Second
const comfyBridgeFallbackInterval = 30 * time.Second
const comfyBridgeFinishedRetention = 10 * time.Minute

type Poller struct {
	wake             chan struct{}
	pollInterval     time.Duration
	fallbackInterval time.Duration
}

func NewPoller() *Poller { return &Poller{wake: make(chan struct{}, 1)} }

func (p *Poller) activePollInterval() time.Duration {
	if p != nil && p.pollInterval > 0 {
		return p.pollInterval
	}
	return comfyBridgePollInterval
}

func (p *Poller) fallbackScanInterval() time.Duration {
	if p != nil && p.fallbackInterval > 0 {
		return p.fallbackInterval
	}
	return comfyBridgeFallbackInterval
}

// Wake 只合并唤醒信号；唯一消费协程由 bootstrap 管理，取消后不会被请求重新启动。
func (p *Poller) Wake() {
	select {
	case p.wake <- struct{}{}:
	default:
	}
}

// Run 启动后立即执行一次冷启动超时扫描，随后按 30 秒保底 ticker 与本地 Wake 信号驱动排空；
// 防止实例重启、缩容或跨实例创建任务后死等本机 Wake 导致超时 Comfy Bridge 任务永不收敛。
func (p *Poller) Run(ctx context.Context, expire func(string) (bool, error), cleanup func(time.Time, time.Time) error) error {
	if ctx.Err() != nil {
		return nil
	}
	fallbackTicker := time.NewTicker(p.fallbackScanInterval())
	defer fallbackTicker.Stop()
	for {
		if !p.drainUntilIdle(ctx, expire, cleanup) {
			return nil
		}
		select {
		case <-ctx.Done():
			return nil
		case <-p.wake:
		case <-fallbackTicker.C:
		}
	}
}

func (p *Poller) drainUntilIdle(ctx context.Context, expire func(string) (bool, error), cleanup func(time.Time, time.Time) error) bool {
	ticker := time.NewTicker(p.activePollInterval())
	defer ticker.Stop()
	for {
		if ctx.Err() != nil {
			return false
		}
		current := time.Now()
		hasComfyTasks, comfyErr := expire("")
		if comfyErr != nil {
			slog.Warn(fmt.Sprintf("expire Comfy Bridge requests failed err=%v", comfyErr))
		}
		cleanupErr := cleanup(
			current.Add(-comfyBridgeFinishedRetention),
			current.Add(-InspectTimeout),
		)
		if cleanupErr != nil {
			slog.Warn(fmt.Sprintf("cleanup Comfy Bridge requests failed err=%v", cleanupErr))
		}
		if !hasComfyTasks && comfyErr == nil && cleanupErr == nil {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-p.wake:
		case <-ticker.C:
		}
	}
}
