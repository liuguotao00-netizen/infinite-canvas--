// Package bootstrap 负责进程级显式装配：依赖初始化、迁移校验、worker 生命周期与 HTTP 优雅关停。
// 只允许 cmd 层调用，业务模块不得反向依赖本包。
package bootstrap

import (
	"context"
	"fmt"
	"log/slog"
	"mfncanvas/internal/platform/kernel"
	"sort"
	"strings"
	"sync"
	"time"

	"mfncanvas/internal/platform/observability"
)

const defaultWorkerPanicBackoff = time.Second

// Lifecycle 统一管理后台 worker 与一次性后台任务的启动、就绪状态与优雅关停。
// 所有任务共享同一个可取消根 context；活跃任务计数与关闭标志由互斥锁保护，
// Shutdown 先禁止新任务注册再取消 context，并通过关闭通知 channel 等待全部任务退出。
type Lifecycle struct {
	ctx          context.Context
	cancel       context.CancelFunc
	logger       *slog.Logger
	metrics      *observability.Metrics
	panicBackoff time.Duration

	mu           sync.Mutex
	expected     int
	active       map[string]struct{}
	activeTasks  map[string]int
	activeTotal  int
	idle         chan struct{}
	unexpected   bool
	shuttingDown bool
}

// NewLifecycle 构造生命周期管理器；ctx 作为所有 worker 的父 context。
func NewLifecycle(ctx context.Context, logger *slog.Logger, metrics *observability.Metrics) *Lifecycle {
	if logger == nil {
		logger = slog.Default()
	}
	if ctx == nil {
		// 生命周期根上下文由进程入口提供；直接测试构造时退回仅用于关停编排的根 ctx。
		ctx = kernel.RootContext()
	}
	workerCtx, cancel := context.WithCancel(ctx)
	idle := make(chan struct{})
	close(idle)
	return &Lifecycle{
		ctx:         workerCtx,
		cancel:      cancel,
		logger:      logger,
		metrics:     metrics,
		active:      make(map[string]struct{}),
		activeTasks: make(map[string]int),
		idle:        idle,
	}
}

// register 在锁内登记一个活跃任务；进入关停后拒绝新任务。
func (l *Lifecycle) register(name string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.shuttingDown {
		return false
	}
	if l.activeTotal == 0 {
		l.idle = make(chan struct{})
	}
	l.activeTotal++
	l.activeTasks[name]++
	return true
}

func (l *Lifecycle) unregister(name string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.activeTotal--
	if l.activeTasks[name] <= 1 {
		delete(l.activeTasks, name)
	} else {
		l.activeTasks[name]--
	}
	if l.activeTotal == 0 {
		close(l.idle)
	}
}

func (l *Lifecycle) isShuttingDown() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.shuttingDown
}

func (l *Lifecycle) workerPanicBackoff() time.Duration {
	if l != nil && l.panicBackoff > 0 {
		return l.panicBackoff
	}
	return defaultWorkerPanicBackoff
}

// GoWorker 注册并启动一个长期运行的 worker。
// worker 正常只在 ctx 取消后返回；遇 panic 时记录脱敏堆栈、递增指标并按 1s 退避自动重启直至 ctx.Done()；
// 若在关停前未 panic 却自行返回，则视为异常退出，/readyz 将不再就绪。
func (l *Lifecycle) GoWorker(name string, fn func(ctx context.Context) error) {
	if l == nil || fn == nil {
		return
	}
	if !l.register(name) {
		l.logger.Warn("worker registration rejected during shutdown", "worker", name)
		return
	}
	l.mu.Lock()
	l.expected++
	l.active[name] = struct{}{}
	l.mu.Unlock()

	go func() {
		started := time.Now()
		defer func() {
			if l.metrics != nil && l.metrics.WorkerTaskDuration != nil {
				l.metrics.WorkerTaskDuration.WithLabelValues(name).Observe(time.Since(started).Seconds())
			}
			if l.metrics != nil && l.metrics.WorkersActive != nil {
				l.metrics.WorkersActive.WithLabelValues(name).Set(0)
			}
			l.mu.Lock()
			delete(l.active, name)
			l.mu.Unlock()
			if !l.isShuttingDown() && l.ctx.Err() == nil {
				l.setUnexpected()
			}
			l.unregister(name)
		}()
		if l.metrics != nil && l.metrics.WorkersActive != nil {
			l.metrics.WorkersActive.WithLabelValues(name).Set(1)
		}

		for {
			var (
				err      error
				panicked bool
			)
			func() {
				defer observability.RecoverGoroutineWith(l.logger, l.metrics, "lifecycle_worker", func(any) {
					panicked = true
				})
				err = fn(l.ctx)
			}()

			if panicked {
				if l.metrics != nil && l.metrics.WorkerTasksTotal != nil {
					l.metrics.WorkerTasksTotal.WithLabelValues(name, "panic").Inc()
				}
				if l.ctx.Err() != nil || l.isShuttingDown() {
					l.logger.Info("worker stopped after panic during shutdown", "worker", name)
					return
				}
				backoff := l.workerPanicBackoff()
				l.logger.Warn("worker panicked, scheduling restart", "worker", name, "backoff", backoff.String())
				timer := time.NewTimer(backoff)
				select {
				case <-l.ctx.Done():
					timer.Stop()
					return
				case <-timer.C:
				}
				if l.ctx.Err() != nil || l.isShuttingDown() {
					return
				}
				continue
			}

			result := "ok"
			if err != nil {
				result = "error"
				l.logger.Error("worker exited with error", "worker", name, "err", err)
				if l.ctx.Err() == nil && !l.isShuttingDown() {
					l.setUnexpected()
				}
			} else if l.ctx.Err() != nil || l.isShuttingDown() {
				l.logger.Info("worker stopped", "worker", name)
			} else {
				result = "unexpected"
				l.logger.Error("worker exited unexpectedly", "worker", name)
			}
			if l.metrics != nil && l.metrics.WorkerTasksTotal != nil {
				l.metrics.WorkerTasksTotal.WithLabelValues(name, result).Inc()
			}
			return
		}
	}()
}

// GoTask 运行一次性后台任务（例如 FFmpeg 预准备）。
// 它计入活跃任务以便关停等待，但不计入就绪 worker 数量，因为任务正常完成不应导致未就绪。
func (l *Lifecycle) GoTask(name string, fn func(ctx context.Context) error) {
	if l == nil || fn == nil {
		return
	}
	if !l.register(name) {
		l.logger.Warn("background task rejected during shutdown", "task", name)
		return
	}
	go func() {
		started := time.Now()
		result := "ok"
		defer func() {
			if l.metrics != nil && l.metrics.WorkerTaskDuration != nil {
				l.metrics.WorkerTaskDuration.WithLabelValues(name).Observe(time.Since(started).Seconds())
			}
			if l.metrics != nil && l.metrics.WorkerTasksTotal != nil {
				l.metrics.WorkerTasksTotal.WithLabelValues(name, result).Inc()
			}
			l.unregister(name)
		}()
		defer observability.RecoverGoroutineWith(l.logger, l.metrics, "lifecycle_task", func(any) {
			result = "panic"
		})
		if err := fn(l.ctx); err != nil {
			result = "error"
			if l.ctx.Err() == nil {
				l.logger.Error("background task failed", "task", name, "err", err)
			}
		}
	}()
}

func (l *Lifecycle) setUnexpected() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.unexpected = true
}

// WorkersReady 判断所有已注册 worker 是否仍在运行且进程未进入关停。
// 启动过程中尚未注册 worker 时返回 true，由 bootstrap 在全部 worker 启动后才开始监听端口。
func (l *Lifecycle) WorkersReady() bool {
	if l == nil {
		return true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.shuttingDown || l.unexpected {
		return false
	}
	if l.expected == 0 {
		return true
	}
	return len(l.active) == l.expected
}

// ActiveWorkerCount 返回当前仍在运行的 worker 数量，供诊断与测试使用。
func (l *Lifecycle) ActiveWorkerCount() int {
	if l == nil {
		return 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.active)
}

// ExpectedWorkerCount 返回已注册 worker 总数，供诊断与测试使用。
func (l *Lifecycle) ExpectedWorkerCount() int {
	if l == nil {
		return 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.expected
}

// Wait 阻塞等待所有 worker 与后台任务退出。
func (l *Lifecycle) Wait() {
	if l == nil {
		return
	}
	l.mu.Lock()
	idle := l.idle
	l.mu.Unlock()
	<-idle
}

// Shutdown 先禁止注册新任务并取消 root context，再在超时内等待所有活跃任务退出。
// timeout <= 0 时仅在无活跃任务时成功，否则立即返回超时错误。
func (l *Lifecycle) Shutdown(timeout time.Duration) error {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	if !l.shuttingDown {
		l.shuttingDown = true
		l.cancel()
	}
	idle := l.idle
	active := l.activeTotal
	l.mu.Unlock()
	if active == 0 {
		select {
		case <-idle:
			return nil
		default:
		}
	}
	if timeout < 0 {
		timeout = 0
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-idle:
		return nil
	case <-timer.C:
		return l.shutdownTimeoutError(timeout)
	}
}

// shutdownTimeoutError 汇总仍未退出的任务名称，供进程以非零退出码终止并定位泄漏源。
func (l *Lifecycle) shutdownTimeoutError(timeout time.Duration) error {
	names := l.activeTaskNames()
	if len(names) > 0 {
		l.logger.Error("shutdown timeout: workers still running", "timeout", timeout.String(), "workers", names)
		return fmt.Errorf("等待 worker 退出超时(%s)，未退出 worker: %s", timeout, strings.Join(names, ", "))
	}
	return fmt.Errorf("等待 worker 退出超时(%s)", timeout)
}

func (l *Lifecycle) activeTaskNames() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	names := make([]string, 0, len(l.activeTasks))
	for name := range l.activeTasks {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
