package workflows

import (
	"context"
	"fmt"
	"log/slog"
	"time"
)

const InspectTimeout = 30 * time.Second
const comfyBridgePollInterval = 5 * time.Second
const comfyBridgeFinishedRetention = 10 * time.Minute

type Poller struct{ wake chan struct{} }

func NewPoller() *Poller { return &Poller{wake: make(chan struct{}, 1)} }

// 唤醒只合并信号；唯一消费协程由 bootstrap 管理，取消后不会被请求重新启动。
func (p *Poller) Wake() {
	select {
	case p.wake <- struct{}{}:
	default:
	}
}
func (p *Poller) Run(ctx context.Context, expire func(string) (bool, error), cleanup func(time.Time, time.Time) error) error {
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-p.wake:
		}
		ticker := time.NewTicker(comfyBridgePollInterval)
		for {
			if ctx.Err() != nil {
				ticker.Stop()
				return nil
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
				break
			}
			select {
			case <-ctx.Done():
				ticker.Stop()
				return nil
			case <-p.wake:
			case <-ticker.C:
			}
		}
		ticker.Stop()
	}
}
