package bootstrap

import (
	"context"
	"encoding/json"
	"log/slog"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	goredis "github.com/redis/go-redis/v9"
	"gorm.io/gorm"

	"mfncanvas/internal/bootstrap/agentadapters"
	agentapp "mfncanvas/internal/modules/agent/application"
	agentdto "mfncanvas/internal/modules/agent/dto"
	agenthandler "mfncanvas/internal/modules/agent/handler"
	"mfncanvas/internal/modules/agent/handler/bridge"
	"mfncanvas/internal/modules/agent/runtime"
	canvas "mfncanvas/internal/modules/canvas"
	canvasapp "mfncanvas/internal/modules/canvas/application"
	channelsapp "mfncanvas/internal/modules/channels/application"
	generationapp "mfncanvas/internal/modules/generation/application"
	settingsapp "mfncanvas/internal/modules/settings/application"
	storagesvc "mfncanvas/internal/modules/storage/service"
	userssvc "mfncanvas/internal/modules/users/service"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/observability"
	platformredis "mfncanvas/internal/platform/redis"
	"mfncanvas/internal/shared/taskstate"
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
	storageSvc *storagesvc.Service,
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
	var imagePreparePort agentdto.ImagePreparePort
	if storageSvc != nil {
		imagePreparePort = agentadapters.ImagePrepareAdapter{Storage: storageSvc}
	}
	ports := agentapp.Ports{
		Execution: agentapp.ExecutionPorts{
			ModelStep:     modelStepAdapter,
			Skills:        agentadapters.SkillAdapter{Store: store},
			RuntimePolicy: agentadapters.RuntimePolicyAdapter{Store: store},
		},
		Workspace: agentapp.WorkspacePorts{
			Canvas:       canvasAdapter,
			Video:        videoAdapter,
			ImagePrepare: imagePreparePort,
		},
		Media: agentapp.MediaPorts{
			Catalog:          catalogAdapter,
			Media:            mediaAdapter,
			ActiveTaskBudget: mediaAdapter,
			Usage:            agentadapters.TurnUsageAdapter{Store: store},
		},
		Governance: agentapp.GovernancePorts{
			ToolPolicy: agentadapters.ToolPolicyAdapter{Settings: settingsApp},
			UserGuard:  agentadapters.AccountGuardAdapter{Store: store},
		},
		Runtime: agentapp.RuntimePorts{
			Processes:    runner,
			Bridge:       bridgePort,
			Broker:       broker,
			RunnerHealth: runnerHealth,
		},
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

// bindAgentHTTP 按领域窄接口将 Agent 服务装配为 HTTP Endpoints，杜绝 handler 绑定整包大对象。
func bindAgentHTTP(svc *agentapp.Service, metrics *observability.Metrics, shutdownCh <-chan struct{}) agenthandler.Endpoints {
	return agenthandler.Endpoints{
		Runs:            svc,
		Actions:         svc,
		Works:           svc,
		Undo:            svc,
		AdminPolicy:     svc,
		Memory:          svc.Memory(),
		UserFromContext: userssvc.UserFromContext,
		Metrics:         metrics,
		ShutdownCh:      shutdownCh,
	}
}

const taskTerminalQueueCapacity = 1024

type taskDoneEnvelope struct {
	TaskID string `json:"taskId"`
	Origin string `json:"origin,omitempty"`
}

// taskTerminalDispatcher 统一承接 generation 与 workflows 的任务终态回调：
//   - 本机零延迟直推 agentService.NotifyTaskDone(taskID)；
//   - 启用 Redis 时非阻塞写入容量 1024 的有界异步队列（满则丢弃并记 Warn，0ms 阻塞任务结算事务）；
//   - 后台 RunPublisher 协程由 bootstrap.Lifecycle 托管，向 agent:task_done 发布带 origin 的信封。
type taskTerminalDispatcher struct {
	instanceID  string
	redisClient *goredis.Client
	queue       chan string
	localFn     atomic.Pointer[func(string)]
	logger      *slog.Logger
}

func newTaskTerminalDispatcher(instanceID string, redisClient *goredis.Client, logger *slog.Logger) *taskTerminalDispatcher {
	if logger == nil {
		logger = slog.Default()
	}
	return &taskTerminalDispatcher{
		instanceID:  strings.TrimSpace(instanceID),
		redisClient: redisClient,
		queue:       make(chan string, taskTerminalQueueCapacity),
		logger:      logger,
	}
}

func (d *taskTerminalDispatcher) BindLocal(fn func(string)) {
	if d == nil || fn == nil {
		return
	}
	d.localFn.Store(&fn)
}

func (d *taskTerminalDispatcher) Dispatch(taskID string, _ taskstate.TaskStatus) {
	if d == nil {
		return
	}
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return
	}
	if fn := d.localFn.Load(); fn != nil && *fn != nil {
		(*fn)(taskID)
	}
	if d.redisClient == nil {
		return
	}
	select {
	case d.queue <- taskID:
	default:
		d.logger.Warn("agent task_done redis publish queue full, dropping notification", "task_id", taskID)
	}
}

// RunPublisher 由 bootstrap.Lifecycle 托管，异步消费有界队列并发布到 Redis Pub/Sub agent:task_done。
func (d *taskTerminalDispatcher) RunPublisher(ctx context.Context) error {
	if d == nil || d.redisClient == nil {
		<-ctx.Done()
		return nil
	}
	channel := platformredis.Key("agent", "task_done")
	for {
		select {
		case <-ctx.Done():
			return nil
		case taskID := <-d.queue:
			payload, err := json.Marshal(taskDoneEnvelope{
				TaskID: taskID,
				Origin: d.instanceID,
			})
			if err != nil {
				continue
			}
			pubCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
			if pubErr := d.redisClient.Publish(pubCtx, channel, payload).Err(); pubErr != nil && ctx.Err() == nil {
				d.logger.Warn("publish agent task_done failed", "channel", channel, "task_id", taskID, "err", pubErr)
			}
			cancel()
		}
	}
}

// parseTaskDonePayload 解析 agent:task_done 消息：返回 taskID 与发布实例 origin（忽略同实例自发自收）。
func parseTaskDonePayload(raw string) (taskID, origin string) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", ""
	}
	if strings.HasPrefix(trimmed, "{") {
		var env taskDoneEnvelope
		if json.Unmarshal([]byte(trimmed), &env) == nil {
			return strings.TrimSpace(env.TaskID), strings.TrimSpace(env.Origin)
		}
	}
	return trimmed, ""
}

// runAgentTaskDoneListener 订阅跨实例任务终态频道 agent:task_done，
// 将其他实例已提交完成的媒体任务 ID 零轮询直推本机 Agent 观察池与批量调度器；
// 若消息 origin 与 currentInstanceID 一致则直接跳过避免二次冗余唤醒；断线自动重连，ctx 取消后退出。
func runAgentTaskDoneListener(ctx context.Context, client *goredis.Client, currentInstanceID string, onDone func(string), logger *slog.Logger) error {
	if client == nil || onDone == nil {
		<-ctx.Done()
		return nil
	}
	if logger == nil {
		logger = slog.Default()
	}
	currentInstanceID = strings.TrimSpace(currentInstanceID)
	channel := platformredis.Key("agent", "task_done")
	for {
		if ctx.Err() != nil {
			return nil
		}
		pubsub := client.Subscribe(ctx, channel)
		if _, err := pubsub.Receive(ctx); err != nil {
			_ = pubsub.Close()
			if ctx.Err() != nil {
				return nil
			}
			logger.Warn("agent task_done listener subscribe failed", "channel", channel, "err", err)
			timer := time.NewTimer(time.Second)
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil
			case <-timer.C:
			}
			continue
		}
		ch := pubsub.Channel()
		disconnected := false
		for !disconnected {
			select {
			case <-ctx.Done():
				_ = pubsub.Close()
				return nil
			case msg, ok := <-ch:
				if !ok {
					disconnected = true
					break
				}
				if msg == nil {
					continue
				}
				taskID, origin := parseTaskDonePayload(msg.Payload)
				if taskID == "" {
					continue
				}
				if currentInstanceID != "" && origin == currentInstanceID {
					continue
				}
				onDone(taskID)
			}
		}
		_ = pubsub.Close()
		if ctx.Err() != nil {
			return nil
		}
		logger.Warn("agent task_done listener channel closed; reconnecting", "channel", channel)
		timer := time.NewTimer(time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
		}
	}
}
