package bootstrap

import (
	"context"
	"log/slog"
	"path/filepath"
	"strings"
	"time"

	"gorm.io/gorm"

	"mfncanvas/internal/bootstrap/agentadapters"
	agentapp "mfncanvas/internal/modules/agent/application"
	"mfncanvas/internal/modules/agent/handler/bridge"
	"mfncanvas/internal/modules/agent/runtime"
	canvas "mfncanvas/internal/modules/canvas"
	canvasapp "mfncanvas/internal/modules/canvas/application"
	channelsapp "mfncanvas/internal/modules/channels/application"
	generationapp "mfncanvas/internal/modules/generation/application"
	settingsapp "mfncanvas/internal/modules/settings/application"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/observability"
)

// agentAccountHooks 汇总注入 auth/users 用例的账号生命周期 Agent 能力：
// 事务内取消/清理由调用方事务提交或回滚，进程停止通知在提交后执行。
type agentAccountHooks struct {
	SuspendUserRunsTx func(ctx context.Context, tx *gorm.DB, userID string) ([]string, error)
	PurgeUserDataTx   func(ctx context.Context, tx *gorm.DB, userID string) ([]string, error)
	StopUserRuns      func(ctx context.Context, userID string, runIDs []string) error
}

func newAgentAccountHooks(runner runtime.Runner, broker *agentapp.EventBroker) agentAccountHooks {
	return agentAccountHooks{
		SuspendUserRunsTx: func(ctx context.Context, tx *gorm.DB, userID string) ([]string, error) {
			return agentapp.SuspendUserRunsInTx(ctx, tx, userID)
		},
		PurgeUserDataTx: func(ctx context.Context, tx *gorm.DB, userID string) ([]string, error) {
			return agentapp.PurgeUserInTx(ctx, tx, userID)
		},
		StopUserRuns: func(ctx context.Context, userID string, runIDs []string) error {
			return agentapp.StopAgentRunSessions(ctx, runner, broker, userID, runIDs)
		},
	}
}

// newAgentRuntime 构造 Agent 执行 runtime 与进程级唯一共享 Bridge Server：
// 生产或显式配置远端地址时统一走独立 agent-runner，失败绝不回退本地进程；
// 共享 Bridge Server 直接作为 agentapp.BridgePort 与 BridgeCloser 注入，由 agentService.Close 优雅关闭。
func newAgentRuntime(cfg config.Config, logger *slog.Logger) (runtime.Runner, *bridge.Server, error) {
	scriptPath := strings.TrimSpace(cfg.AgentRuntimeDir)
	if scriptPath == "" {
		scriptPath = filepath.Join("agent-runtime", "pi", "agent-runtime.mjs")
	} else if !strings.HasSuffix(scriptPath, ".mjs") && !strings.HasSuffix(scriptPath, ".js") {
		scriptPath = filepath.Join(scriptPath, "agent-runtime.mjs")
	}
	listenAddr := strings.TrimSpace(cfg.AgentBridgeListenAddr)
	advertiseHost := strings.TrimSpace(cfg.AgentBridgeHost)
	runner := buildAgentRunner(cfg, scriptPath, logger)
	if strings.TrimSpace(cfg.AgentRunnerURL) == "" {
		if listenAddr == "" {
			listenAddr = "127.0.0.1:0"
		}
		if advertiseHost == "" {
			advertiseHost = "127.0.0.1"
		}
	}
	bridgeServer, err := bridge.NewWithAddr(nil, listenAddr, advertiseHost)
	if err != nil {
		return nil, nil, err
	}
	// 启动期立即绑定并监听共享 Bridge 端口：端口冲突在启动阶段快速失败，避免拖延至首个 Run 才暴露。
	if err := bridgeServer.Start(); err != nil {
		return nil, nil, err
	}
	return runner, bridgeServer, nil
}

func buildAgentRunner(cfg config.Config, scriptPath string, logger *slog.Logger) runtime.Runner {
	if strings.TrimSpace(cfg.AgentRunnerURL) != "" {
		return agentadapters.NewRemoteRunner(cfg.AgentRunnerURL, cfg.AgentRunnerToken, logger)
	}
	return runtime.NewManager(runtime.Config{
		NodeBinary: cfg.AgentNodeBin, RuntimeScript: scriptPath,
		MaxProcesses: cfg.AgentMaxProcesses, QueueTimeout: time.Duration(cfg.AgentQueueTimeoutSeconds) * time.Second,
		NodeMemoryMB: cfg.AgentNodeMemoryMB, RunTempRoot: cfg.AgentRunTempDir, Logger: logger,
	})
}

// wireAgentWithHealth 装配 Agent 编排服务与外部端口适配器；agent 模块本身不导入任何其他业务模块。
// canvasDocs 是不依赖 Agent 的不可变画布文档服务，彻底断除 canvas ↔ agent 双向回填环。
func wireAgentWithHealth(
	cfg config.Config,
	store *gorm.DB,
	canvasDocs canvasapp.CanvasDocumentService,
	generationApp generationapp.Service,
	channelsApp channelsapp.Service,
	videos *canvas.VideoAnalyses,
	settingsApp settingsapp.Service,
	broker *agentapp.EventBroker,
	runner runtime.Runner,
	bridgePort agentapp.BridgePort,
	runnerHealth func() error,
	logger *slog.Logger,
	metrics *observability.Metrics,
) *agentapp.Service {
	instanceID := config.InstanceID()
	canvasAdapter := agentadapters.CanvasAdapter{Documents: canvasDocs}
	catalogAdapter := agentadapters.CatalogAdapter{Channels: channelsApp}
	modelStepAdapter := agentadapters.ModelStepAdapter{Generation: generationApp}
	videoAdapter := agentadapters.VideoAnalysisAdapter{Videos: videos}
	mediaAdapter := agentadapters.MediaAdapter{Generation: generationApp}
	ports := agentapp.Ports{
		ModelStep: modelStepAdapter, Canvas: canvasAdapter, Catalog: catalogAdapter,
		Skills:        agentadapters.SkillAdapter{Store: store},
		RuntimePolicy: agentadapters.RuntimePolicyAdapter{Store: store},
		ToolPolicy:    agentadapters.ToolPolicyAdapter{Settings: settingsApp},
		UserGuard:     agentadapters.AccountGuardAdapter{Store: store},
		Usage:         agentadapters.TurnUsageAdapter{Store: store},
		Media:         mediaAdapter, Video: videoAdapter, Processes: runner, Bridge: bridgePort,
		RunnerHealth: runnerHealth,
		Broker:       broker,
	}
	appCfg := agentapp.Config{
		InstanceID:       instanceID,
		LeaseTTL:         time.Duration(cfg.AgentLeaseTTLSeconds) * time.Second,
		LeaseHeartbeat:   time.Duration(cfg.AgentLeaseHeartbeatSeconds) * time.Second,
		RecoveryInterval: time.Duration(cfg.AgentRecoveryIntervalSeconds) * time.Second,
		CleanupInterval:  time.Duration(cfg.AgentCleanupIntervalSeconds) * time.Second,
		RunRetention:     time.Duration(cfg.AgentRunRetentionDays) * 24 * time.Hour,
		RunTimeout:       time.Duration(cfg.AgentRunTimeoutSeconds) * time.Second,
	}
	return agentapp.NewService(store, ports, appCfg, logger, metrics)
}
