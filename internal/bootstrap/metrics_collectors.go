package bootstrap

import (
	"context"
	"log/slog"
	"strings"
	"sync/atomic"
	"time"

	goredis "github.com/redis/go-redis/v9"
	"gorm.io/gorm"

	billingsvc "mfncanvas/internal/modules/billing/service"
	paymentapp "mfncanvas/internal/modules/payment/application"
	paymentdto "mfncanvas/internal/modules/payment/dto"
	paymentsvc "mfncanvas/internal/modules/payment/service"
	storagesvc "mfncanvas/internal/modules/storage/service"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/observability"
)

const (
	defaultAgentRunnerProbeInterval = 15 * time.Second
	defaultAgentRunnerProbeTimeout  = 2 * time.Second
	defaultBusinessMetricsInterval  = 30 * time.Second
	defaultBusinessMetricsTimeout   = 5 * time.Second
)

// agentRunnerHealthChecker 抽象独立 agent-runner 的健康检查能力。
type agentRunnerHealthChecker interface {
	CheckHealth(ctx context.Context) error
}

// agentRunnerHealthMonitor 维护独立 agent-runner 的后台探活状态与原子降级标志：
// 避免 agent-runner 瞬断把主站 /readyz 打成 503 引发全站摘流，同时让 Agent 入口毫秒级快速降级。
type agentRunnerHealthMonitor struct {
	checker      agentRunnerHealthChecker
	enabled      bool
	interval     time.Duration
	probeTimeout time.Duration
	metrics      *observability.Metrics
	logger       *slog.Logger
	healthy      atomic.Bool
}

func newAgentRunnerHealthMonitor(
	runner any,
	runnerURL string,
	metrics *observability.Metrics,
	logger *slog.Logger,
) *agentRunnerHealthMonitor {
	if logger == nil {
		logger = slog.Default()
	}
	monitor := &agentRunnerHealthMonitor{
		interval:     defaultAgentRunnerProbeInterval,
		probeTimeout: defaultAgentRunnerProbeTimeout,
		metrics:      metrics,
		logger:       logger,
	}
	monitor.healthy.Store(true)
	if checker, ok := runner.(agentRunnerHealthChecker); ok && checker != nil && strings.TrimSpace(runnerURL) != "" {
		monitor.checker = checker
		monitor.enabled = true
	}
	if metrics != nil {
		metrics.SetAgentRunnerUp(true)
	}
	return monitor
}

// Healthy 返回最近一次后台探活判定的 Agent Runner 健康状态。
func (m *agentRunnerHealthMonitor) Healthy() bool {
	if m == nil || !m.enabled {
		return true
	}
	return m.healthy.Load()
}

// CheckReady 供 Agent 入口快速降级校验：仅读原子内存标志，不可用时直接返回可重试 503。
func (m *agentRunnerHealthMonitor) CheckReady() error {
	if m.Healthy() {
		return nil
	}
	appErr := kernel.NewBusinessError(kernel.ReasonUnavailable, "Agent 运行时服务暂不可用，请稍后重试")
	appErr.Retryable = true
	return appErr
}

// ProbeOnce 执行单次带超时探活并同步更新原子状态与 mfncanvas_agent_runner_up 指标。
func (m *agentRunnerHealthMonitor) ProbeOnce(ctx context.Context) bool {
	if m == nil || !m.enabled || m.checker == nil {
		if m != nil && m.metrics != nil {
			m.metrics.SetAgentRunnerUp(true)
		}
		return true
	}
	timeout := m.probeTimeout
	if timeout <= 0 {
		timeout = defaultAgentRunnerProbeTimeout
	}
	probeCtx, cancel := context.WithTimeout(ctx, timeout)
	err := m.checker.CheckHealth(probeCtx)
	cancel()
	ok := err == nil
	prev := m.healthy.Swap(ok)
	if m.metrics != nil {
		m.metrics.SetAgentRunnerUp(ok)
	}
	if !ok {
		m.logger.Warn("agent runner background health probe failed", "err", err)
	} else if !prev {
		m.logger.Info("agent runner background health probe recovered")
	}
	return ok
}

// Run 由 lifecycle.GoWorker 托管运行，每 15 秒探测一次独立 agent-runner 的 /healthz。
func (m *agentRunnerHealthMonitor) Run(ctx context.Context) error {
	if m == nil || !m.enabled {
		if m != nil && m.metrics != nil {
			m.metrics.SetAgentRunnerUp(true)
		}
		<-ctx.Done()
		return nil
	}
	m.ProbeOnce(ctx)
	interval := m.interval
	if interval <= 0 {
		interval = defaultAgentRunnerProbeInterval
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			m.ProbeOnce(ctx)
		}
	}
}

// registerRuntimeMetricCollectors 将 PG sql.DB 与 Redis 连接池实时采集器注册至 Prometheus 注册表。
func registerRuntimeMetricCollectors(metrics *observability.Metrics, db *gorm.DB, redisClient *goredis.Client, logger *slog.Logger) {
	if metrics == nil {
		return
	}
	if logger == nil {
		logger = slog.Default()
	}
	if db != nil {
		if sqlDB, err := db.DB(); err == nil && sqlDB != nil {
			if regErr := metrics.RegisterDBStatsCollector(sqlDB); regErr != nil {
				logger.Warn("register db pool stats collector failed", "err", regErr)
			}
		}
	}
	if redisClient != nil {
		if regErr := metrics.RegisterRedisPoolStatsCollector(func() *observability.RedisPoolStats {
			stats := redisClient.PoolStats()
			if stats == nil {
				return nil
			}
			return &observability.RedisPoolStats{
				Hits:       stats.Hits,
				Misses:     stats.Misses,
				Timeouts:   stats.Timeouts,
				TotalConns: stats.TotalConns,
				IdleConns:  stats.IdleConns,
			}
		}); regErr != nil {
			logger.Warn("register redis pool stats collector failed", "err", regErr)
		}
	}
}

// businessMetricsRefresher 低频定期刷新数据库积压与存储容量告警 Gauge，
// 避免高频 /metrics 抓取直接打库或拖慢监控采样。
type businessMetricsRefresher struct {
	interval      time.Duration
	queryTimeout  time.Duration
	metrics       *observability.Metrics
	logger        *slog.Logger
	countOpenPaid func(context.Context) (int64, error)
	countUncert   func(context.Context) (int64, error)
	storageOver   func(context.Context) (bool, error)
}

func newBusinessMetricsRefresher(
	store *gorm.DB,
	paymentApp paymentapp.Service,
	storageService storagesvc.Service,
	metrics *observability.Metrics,
	logger *slog.Logger,
) *businessMetricsRefresher {
	if logger == nil {
		logger = slog.Default()
	}
	return &businessMetricsRefresher{
		interval:     defaultBusinessMetricsInterval,
		queryTimeout: defaultBusinessMetricsTimeout,
		metrics:      metrics,
		logger:       logger,
		countOpenPaid: func(ctx context.Context) (int64, error) {
			if err := ctx.Err(); err != nil {
				return 0, err
			}
			list, err := paymentApp.AdminListPaymentAnomalies(paymentsvc.PaymentAnomalyQuery{
				Status:   paymentdto.PaymentAnomalyStatusOpen,
				Page:     1,
				PageSize: 1,
			})
			return list.Total, err
		},
		countUncert: func(ctx context.Context) (int64, error) {
			return billingsvc.CountUncertainBillingOrders(ctx, store)
		},
		storageOver: func(ctx context.Context) (bool, error) {
			if err := ctx.Err(); err != nil {
				return false, err
			}
			return storageService.HasStorageCapacityExceeded(ctx)
		},
	}
}

func (r *businessMetricsRefresher) RefreshOnce(ctx context.Context) {
	if r == nil || r.metrics == nil {
		return
	}
	timeout := r.queryTimeout
	if timeout <= 0 {
		timeout = defaultBusinessMetricsTimeout
	}
	queryCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	if r.countOpenPaid != nil && r.metrics.PaymentAnomaliesOpen != nil {
		if count, err := r.countOpenPaid(queryCtx); err != nil {
			r.logger.Warn("refresh payment_anomalies_open metric failed", "err", err)
		} else {
			r.metrics.PaymentAnomaliesOpen.Set(float64(count))
		}
	}
	if r.countUncert != nil && r.metrics.BillingOrdersUncertain != nil {
		if count, err := r.countUncert(queryCtx); err != nil {
			r.logger.Warn("refresh billing_orders_uncertain metric failed", "err", err)
		} else {
			r.metrics.BillingOrdersUncertain.Set(float64(count))
		}
	}
	if r.storageOver != nil {
		if exceeded, err := r.storageOver(queryCtx); err != nil {
			r.logger.Warn("refresh storage_capacity_exceeded metric failed", "err", err)
		} else {
			r.metrics.SetStorageCapacityExceeded(exceeded)
		}
	}
}

func (r *businessMetricsRefresher) Run(ctx context.Context) error {
	if r == nil || r.metrics == nil {
		<-ctx.Done()
		return nil
	}
	r.RefreshOnce(ctx)
	interval := r.interval
	if interval <= 0 {
		interval = defaultBusinessMetricsInterval
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			r.RefreshOnce(ctx)
		}
	}
}
