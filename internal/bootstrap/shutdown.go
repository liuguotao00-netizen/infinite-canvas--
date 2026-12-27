package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"time"

	"mfncanvas/internal/platform/observability"
)

const (
	defaultShutdownTimeoutSeconds = 35
	defaultHTTPShutdownBudget     = 14 * time.Second
	defaultAgentShutdownBudget    = 9 * time.Second
	defaultWorkerShutdownBudget   = 12 * time.Second
)

// agentShutdownCloser 抽象 Agent 编排服务的优雅关闭能力（含活跃 Run、子进程/远端流与共享 Bridge Server）。
type agentShutdownCloser interface {
	Close(timeout time.Duration)
}

// shutdownBudgets 定义优雅关停各阶段的独立超时预算，避免前一阶段（如慢 HTTP 请求）吞噬后续 Agent/Worker 退出预算。
// 按 40% HTTP / 25% Agent / 35% Worker 切分，总和严格 <= timeoutSeconds（默认 35s -> 14s / 9s / 12s）。
type shutdownBudgets struct {
	HTTP   time.Duration
	Agent  time.Duration
	Worker time.Duration
}

func defaultShutdownBudgets(timeoutSeconds int) shutdownBudgets {
	if timeoutSeconds <= 0 {
		timeoutSeconds = defaultShutdownTimeoutSeconds
	}
	total := time.Duration(timeoutSeconds) * time.Second
	if timeoutSeconds < 3 {
		httpBudget := total * 40 / 100
		agentBudget := total * 25 / 100
		workerBudget := total - httpBudget - agentBudget
		return shutdownBudgets{
			HTTP:   httpBudget,
			Agent:  agentBudget,
			Worker: workerBudget,
		}
	}
	httpSec := max(1, (timeoutSeconds*40+50)/100)
	agentSec := max(1, (timeoutSeconds*25+50)/100)
	workerSec := timeoutSeconds - httpSec - agentSec
	if workerSec < 1 {
		workerSec = 1
		if httpSec > 1 {
			httpSec = timeoutSeconds - agentSec - workerSec
		}
	}
	return shutdownBudgets{
		HTTP:   time.Duration(httpSec) * time.Second,
		Agent:  time.Duration(agentSec) * time.Second,
		Worker: time.Duration(workerSec) * time.Second,
	}
}

func closeSSEShutdown(ch chan struct{}) {
	if ch == nil {
		return
	}
	select {
	case <-ch:
	default:
		close(ch)
	}
}

// gracefulShutdownWithBudgets 按严格顺序与分段独立超时预算执行关停：
//  1. 立刻标记 readiness 不可用（/readyz 返 503）；
//  2. 关闭独立 sseShutdownCh 通知所有活跃 SSE 长流与画布 WebSocket 长连接体面退出，同时保留普通在途 HTTP 写请求的 context 不被误杀；
//  3. 独立预算执行 http.Server.Shutdown（默认 14s）；
//  4. 独立预算优雅关闭 Agent Runner / Bridge（默认 9s）；
//  5. 独立预算等待所有后台 Workers 退出（默认 12s）；
//  6. 最后关闭 Redis、DB 连接池等进程资源并 flush 日志。
func gracefulShutdownWithBudgets(
	server *http.Server,
	lifecycle *Lifecycle,
	agentCloser agentShutdownCloser,
	health *observability.Health,
	sseShutdownCh chan struct{},
	budgets shutdownBudgets,
	logger *slog.Logger,
	finalize func(),
) error {
	if logger == nil {
		logger = slog.Default()
	}
	if budgets.HTTP <= 0 {
		budgets.HTTP = defaultHTTPShutdownBudget
	}
	if budgets.Agent <= 0 {
		budgets.Agent = defaultAgentShutdownBudget
	}
	if budgets.Worker <= 0 {
		budgets.Worker = defaultWorkerShutdownBudget
	}

	// 1. 立即摘流：/readyz 即刻返回 503。
	if health != nil {
		health.SetShuttingDown()
	}
	// 2. 立即关闭独立关停通道，通知所有活跃 SSE 长流与画布 WebSocket 长连接体面退出，不取消普通 HTTP 请求的 r.Context()。
	closeSSEShutdown(sseShutdownCh)

	var errs []error
	// 3. 独立预算排空普通在途 HTTP 请求。
	if server != nil {
		httpCtx, cancelHTTP := context.WithTimeout(context.Background(), budgets.HTTP)
		err := server.Shutdown(httpCtx)
		cancelHTTP()
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("http server shutdown failed", "budget", budgets.HTTP.String(), "err", err)
			errs = append(errs, fmt.Errorf("HTTP 关停失败: %w", err))
		}
	}
	// 4. 独立预算优雅停止 Agent Runner 与共享 Bridge Server。
	if agentCloser != nil {
		agentCloser.Close(budgets.Agent)
	}
	// 5. 独立预算取消并等待全部后台 Workers 退出。
	if lifecycle != nil {
		if err := lifecycle.Shutdown(budgets.Worker); err != nil {
			logger.Error("worker shutdown timed out", "budget", budgets.Worker.String(), "err", err)
			errs = append(errs, err)
		}
	}
	// 6. 释放 Redis/DB 等底层资源并 flush 日志。
	if finalize != nil {
		finalize()
	}
	logger.Info("graceful shutdown completed", "had_errors", len(errs) > 0)
	_ = os.Stdout.Sync()
	_ = os.Stderr.Sync()
	return errors.Join(errs...)
}
