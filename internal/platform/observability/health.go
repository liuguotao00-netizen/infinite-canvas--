package observability

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
)

// ReadyCheck 描述一项就绪检查；Fn 返回错误即视为未就绪。
type ReadyCheck struct {
	Name string
	Fn   func(context.Context) error
}

// Health 提供存活/就绪探针。
// 存活探针不访问任何外部依赖；就绪探针检查 DB、Redis、迁移版本、worker 与关停状态。
type Health struct {
	logger   *slog.Logger
	metrics  *Metrics
	checks   []ReadyCheck
	timeout  time.Duration
	shutdown atomic.Bool
}

// NewHealth 构造健康检查器；默认单次检查超时 1 秒，避免探针本身拖垮进程。
func NewHealth(logger *slog.Logger, metrics *Metrics, checks ...ReadyCheck) *Health {
	if logger == nil {
		logger = slog.Default()
	}
	return &Health{
		logger:  logger,
		metrics: metrics,
		checks:  checks,
		timeout: time.Second,
	}
}

// SetShuttingDown 标记进程进入优雅关停；此后 /readyz 立即返回 503。
func (h *Health) SetShuttingDown() {
	if h != nil {
		h.shutdown.Store(true)
	}
}

// IsShuttingDown 返回当前是否处于关停阶段。
func (h *Health) IsShuttingDown() bool {
	return h != nil && h.shutdown.Load()
}

// Liveness 处理 /healthz：只要进程还能响应就返回 200，不触碰数据库/Redis。
func (h *Health) Liveness() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	}
}

type readyResult struct {
	name string
	err  error
}

// Readiness 处理 /readyz：全部检查通过返回 200，否则 503；错误细节只写日志不返回给调用方。
func (h *Health) Readiness() gin.HandlerFunc {
	return func(c *gin.Context) {
		if h == nil {
			c.JSON(http.StatusOK, gin.H{"status": "ok", "checks": map[string]string{}})
			return
		}
		if h.IsShuttingDown() {
			c.JSON(http.StatusServiceUnavailable, gin.H{
				"status": "unavailable",
				"checks": map[string]string{"shutdown": "shutting_down"},
			})
			return
		}

		checks := map[string]string{}
		if len(h.checks) == 0 {
			c.JSON(http.StatusOK, gin.H{"status": "ok", "checks": checks})
			return
		}

		baseCtx, cancel := context.WithTimeout(c.Request.Context(), h.timeout)
		defer cancel()

		// 并行执行所有检查，保证一次就绪探测的耗时不超过单次超时，而不是按检查数量线性累加。
		// 使用带缓冲 channel + 超时选择，避免某个检查忽略 context 时让整个探针无限挂起。
		results := make(chan readyResult, len(h.checks))
		remaining := make(map[string]struct{}, len(h.checks))
		for _, check := range h.checks {
			remaining[check.Name] = struct{}{}
			check := check
			go func() {
				checkCtx, checkCancel := context.WithTimeout(baseCtx, h.timeout)
				defer checkCancel()
				defer RecoverGoroutineWith(h.logger, h.metrics, "health_readyz", func(r any) {
					results <- readyResult{
						name: check.Name,
						err:  fmt.Errorf("readiness check %s panicked: %s", check.Name, RedactString(fmt.Sprint(r))),
					}
				})
				results <- readyResult{name: check.Name, err: check.Fn(checkCtx)}
			}()
		}

		ready := true
		recordFailure := func(name string, err error) {
			ready = false
			checks[name] = "failed"
			h.logger.Warn("readiness check failed", "check", name, "err", err)
			if h.metrics != nil && h.metrics.ReadinessCheckFailures != nil {
				h.metrics.ReadinessCheckFailures.WithLabelValues(name).Inc()
			}
		}
		for len(remaining) > 0 {
			select {
			case result := <-results:
				if _, ok := remaining[result.name]; !ok {
					continue
				}
				delete(remaining, result.name)
				if result.err != nil {
					recordFailure(result.name, result.err)
					continue
				}
				checks[result.name] = "ok"
			case <-baseCtx.Done():
				for name := range remaining {
					recordFailure(name, baseCtx.Err())
				}
				remaining = nil
			}
		}
		if !ready {
			c.JSON(http.StatusServiceUnavailable, gin.H{"status": "unavailable", "checks": checks})
			return
		}
		c.JSON(http.StatusOK, gin.H{"status": "ok", "checks": checks})
	}
}
