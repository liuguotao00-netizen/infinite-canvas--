package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	agentapp "mfncanvas/internal/modules/agent/application"
	canvasapp "mfncanvas/internal/modules/canvas/application"
	userssvc "mfncanvas/internal/modules/users/service"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/observability"
	platformredis "mfncanvas/internal/platform/redis"
)

// Run 按显式顺序装配并运行服务：配置日志 → DB/迁移预检 → 业务运行时 → worker → HTTP。
// 收到 SIGINT/SIGTERM 或 HTTP 监听异常时执行优雅关停：先停 HTTP，再取消 worker，最后释放 DB/Redis。
func Run(ctx context.Context) error {
	cfg := config.Cfg
	logger := observability.NewLogger(cfg)
	// 让第三方库通过 slog.Default 输出时也复用结构化 JSON 日志。
	slog.SetDefault(logger)
	metrics := observability.NewMetrics()
	lifecycle := NewLifecycle(ctx, logger, metrics)

	infra, err := initBootstrapInfra(ctx, cfg, logger, metrics)
	if err != nil {
		return err
	}
	defer infra.close()

	apps, err := assembleBootstrapApps(cfg, infra, lifecycle, logger, metrics)
	if err != nil {
		return err
	}
	// 早退清理保护：若启动后续步骤失败提前返回，主动关闭已监听的共享 Bridge 防止端口与协程泄漏；
	// 正常进入运行或优雅关停后由 agentService.Close 接管关闭。
	agentShutdownHandled := false
	defer func() {
		apps.closeHub()
		apps.closeVideos()
		apps.closeRuntime()
		if !agentShutdownHandled {
			apps.closeAgentBridgeOnRollback(logger)
		}
	}()

	health := buildBootstrapHealth(infra, lifecycle, metrics, logger)
	startBootstrapWorkers(lifecycle, infra, apps, metrics, logger)

	sseShutdownCh := make(chan struct{})
	server := buildBootstrapHTTPServer(cfg, infra, apps, health, sseShutdownCh, logger, metrics)

	finalizeResources := func() {
		apps.closeHub()
		apps.closeVideos()
		apps.closeRuntime()
		infra.closePool()
		infra.cleanup.run()
		infra.closeDB()
	}

	listener, err := net.Listen("tcp", server.Addr)
	if err != nil {
		agentShutdownHandled = true
		apps.agentService.Close(5 * time.Second)
		_ = lifecycle.Shutdown(5 * time.Second)
		finalizeResources()
		return fmt.Errorf("监听端口 %s 失败: %w", cfg.Port, err)
	}

	logger.Info("server listening", "addr", listener.Addr().String())
	serveErr := make(chan error, 1)
	go func() {
		err := server.Serve(listener)
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		serveErr <- err
	}()

	return awaitShutdownSignal(ctx, cfg, server, lifecycle, apps.agentService, health, sseShutdownCh, &agentShutdownHandled, serveErr, finalizeResources, logger)
}

// awaitShutdownSignal 等待退出信号或 HTTP 异常退出并执行有预算优雅关停。
func awaitShutdownSignal(
	ctx context.Context,
	cfg config.Config,
	server *http.Server,
	lifecycle *Lifecycle,
	agentService *agentapp.Service,
	health *observability.Health,
	sseShutdownCh chan struct{},
	agentShutdownHandled *bool,
	serveErr <-chan error,
	finalizeResources func(),
	logger *slog.Logger,
) error {
	signalCtx, stopSignals := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stopSignals()

	select {
	case <-signalCtx.Done():
		logger.Info("shutdown signal received")
		*agentShutdownHandled = true
		return gracefulShutdownWithBudgets(server, lifecycle, agentService, health, sseShutdownCh, defaultShutdownBudgets(cfg.ShutdownTimeoutSeconds), logger, finalizeResources)
	case err := <-serveErr:
		if err != nil {
			logger.Error("http server stopped unexpectedly", "err", err)
		}
		*agentShutdownHandled = true
		shutdownErr := gracefulShutdownWithBudgets(server, lifecycle, agentService, health, sseShutdownCh, defaultShutdownBudgets(cfg.ShutdownTimeoutSeconds), logger, finalizeResources)
		if err != nil {
			return fmt.Errorf("HTTP 服务异常退出: %w", err)
		}
		return shutdownErr
	}
}

// cleanup 集中释放进程级资源，确保启动失败与优雅关停两条路径行为一致。
type cleanup struct {
	redis  *platformredis.Manager
	once   sync.Once
	logger *slog.Logger
}

func newCleanup(logger *slog.Logger) *cleanup {
	return &cleanup{logger: logger, redis: platformredis.NewManager()}
}

func (c *cleanup) run() {
	c.once.Do(func() {
		if err := c.redis.Close(); err != nil {
			c.logger.Warn("close redis failed", "err", err)
		}
	})
}

// canvasOwnerKey 由画布应用层解析 owner_key，注入用户上下文投影。
func canvasOwnerKey(ctx context.Context) (string, error) {
	return canvasapp.CanvasOwnerKeyFromContext(ctx, func(c context.Context) (string, bool) {
		user, ok := userssvc.UserFromContext(c)
		return user.ID, ok
	})
}

// cachedReadyCheck 对成功的就绪探针结果做短时缓存，避免高频 /readyz 反复直打数据库或磁盘；
// 失败结果不缓存，确保故障恢复后探针能立即感知。
type cachedReadyCheck struct {
	mu      sync.Mutex
	ttl     time.Duration
	validTo time.Time
	fn      func(context.Context) error
}

func newCachedReadyCheck(ttl time.Duration, fn func(context.Context) error) func(context.Context) error {
	check := &cachedReadyCheck{ttl: ttl, fn: fn}
	return check.run
}

func (c *cachedReadyCheck) run(ctx context.Context) error {
	now := time.Now()
	c.mu.Lock()
	if now.Before(c.validTo) {
		c.mu.Unlock()
		return nil
	}
	c.mu.Unlock()
	if err := c.fn(ctx); err != nil {
		return err
	}
	c.mu.Lock()
	c.validTo = time.Now().Add(c.ttl)
	c.mu.Unlock()
	return nil
}

// checkLocalStorageWritable 探测本地数据根目录是否可写（覆盖上传分片、插件运行时与本地对象存储）。
func checkLocalStorageWritable(dir string) error {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		dir = "data"
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("存储目录不可创建: %w", err)
	}
	file, err := os.CreateTemp(dir, ".readyz-write-probe-*")
	if err != nil {
		return fmt.Errorf("存储目录不可写: %w", err)
	}
	name := file.Name()
	closeErr := file.Close()
	removeErr := os.Remove(name)
	if closeErr != nil {
		return closeErr
	}
	if removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
		return removeErr
	}
	return nil
}
