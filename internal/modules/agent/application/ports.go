package application

import (
	"context"
	"log/slog"
	"time"

	agentdto "mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/modules/agent/runtime"
	agentservice "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/platform/observability"
)

// ExecutionPorts 聚合文本模型步、Token 估算、技能、知识库、跨画布锚点卡库、本地连接与运行策略端口。
type ExecutionPorts struct {
	ModelStep     agentdto.ModelStepPort
	TokenCounter  agentservice.TokenCounter
	Skills        agentdto.SkillPort
	Knowledge     agentdto.KnowledgePort
	AnchorCards   agentdto.AnchorCardPort
	LocalBridge   agentdto.LocalBridgePort
	RuntimePolicy agentdto.RuntimePolicyPort
}

// WorkspacePorts 聚合画布读写、视频解码与图像准备端口。
type WorkspacePorts struct {
	Canvas       agentdto.CanvasPort
	Video        agentdto.VideoAnalysisPort
	ImagePrepare agentdto.ImagePreparePort
}

// MediaPorts 聚合模型目录、付费媒体任务、素材库幂等登记与轮次用量端口。
type MediaPorts struct {
	Catalog          agentdto.CatalogPort
	Media            agentdto.MediaTaskPort
	Assets           agentdto.MediaAssetPort
	ActiveTaskBudget agentdto.ActiveTaskBudgetPort
	Usage            agentdto.TurnUsagePort
}

// GovernancePorts 聚合平台工具开关与账号活跃态守卫端口。
type GovernancePorts struct {
	ToolPolicy agentdto.ToolPolicyPort
	UserGuard  agentdto.UserGuardPort
}

// RuntimePorts 聚合 Node 进程运行时、共享 Bridge 与 SSE 事件总线端口。
type RuntimePorts struct {
	Processes    runtime.Runner
	Bridge       BridgePort
	Broker       *EventBroker
	RunnerHealth func() error
}

// Ports 是 Agent 编排依赖的外部能力集合（按领域分为 5 组，禁止平铺上帝结构体）。
// 全部由 bootstrap/agentadapters 适配注入，agent 模块严禁直接导入其他业务模块。
type Ports struct {
	Execution  ExecutionPorts
	Workspace  WorkspacePorts
	Media      MediaPorts
	Governance GovernancePorts
	Runtime    RuntimePorts
}

type BridgeSession struct {
	URL   string
	Token string
	Close func()
}

// BridgeHandler 是 app 提供给 Bridge HTTP 层的用例入口；所有回调必须携带会话绑定的不可变 RunLeaseFence。
type BridgeHandler interface {
	HandleModel(ctx context.Context, fence agentdto.RunLeaseFence, req agentdto.BridgeModelRequest) (agentdto.BridgeModelResponse, error)
	HandleTool(ctx context.Context, fence agentdto.RunLeaseFence, req agentdto.BridgeToolRequest) (agentdto.BridgeToolResponse, error)
	HandleToolValidation(ctx context.Context, fence agentdto.RunLeaseFence, req agentdto.BridgeToolValidationRequest) (agentdto.BridgeToolResponse, error)
	HandleEvent(ctx context.Context, fence agentdto.RunLeaseFence, req agentdto.BridgeEventRequest) error
}

// BridgePort 向进程级单一共享 Bridge Server 注册单 Run 会话，并绑定不可变租约围栏与该会话取消回调。
type BridgePort interface {
	Open(ctx context.Context, fence agentdto.RunLeaseFence, handler BridgeHandler, cancel func()) (BridgeSession, error)
	RenewRunSession(ctx context.Context, runID string) error
}

// BridgeCloser 是可选接口：当 BridgePort 底层持有进程级共享 HTTP Server 时，由 Service.Close 统一优雅关闭。
type BridgeCloser interface {
	Close(ctx context.Context) error
}

// Config 是 Agent 编排运行参数（由 bootstrap 从 platform/config 注入）。
type Config struct {
	InstanceID       string
	LeaseTTL         time.Duration
	LeaseHeartbeat   time.Duration
	RecoveryInterval time.Duration
	CleanupInterval  time.Duration
	RunRetention     time.Duration
	RunTimeout       time.Duration
	ToolTimeout      time.Duration
	StuckIdleTimeout time.Duration
	MaxStepsDefault  int
	PromptAssetDir   string
}

func normalizeConfig(cfg Config) Config {
	if cfg.InstanceID == "" {
		cfg.InstanceID = "instance-local"
	}
	if cfg.LeaseTTL <= 0 {
		cfg.LeaseTTL = 30 * time.Second
	}
	if cfg.LeaseHeartbeat <= 0 || cfg.LeaseHeartbeat >= cfg.LeaseTTL {
		cfg.LeaseHeartbeat = cfg.LeaseTTL / 3
		if cfg.LeaseHeartbeat <= 0 {
			cfg.LeaseHeartbeat = time.Second
		}
	}
	if cfg.RecoveryInterval <= 0 {
		cfg.RecoveryInterval = 15 * time.Second
	}
	if cfg.CleanupInterval <= 0 {
		cfg.CleanupInterval = time.Hour
	}
	if cfg.RunRetention <= 0 {
		cfg.RunRetention = 30 * 24 * time.Hour
	}
	if cfg.RunTimeout <= 0 {
		cfg.RunTimeout = 30 * time.Minute
	}
	if cfg.ToolTimeout <= 0 || cfg.ToolTimeout > cfg.RunTimeout {
		cfg.ToolTimeout = 10 * time.Minute
		if cfg.ToolTimeout > cfg.RunTimeout {
			cfg.ToolTimeout = cfg.RunTimeout
		}
	}
	if cfg.MaxStepsDefault < 0 {
		cfg.MaxStepsDefault = 0
	}
	if cfg.MaxStepsDefault > agentservice.MaxAllowedSteps {
		cfg.MaxStepsDefault = agentservice.MaxAllowedSteps
	}
	return cfg
}

// runLogger 统一携带 run_id/lease_owner 等字段；敏感信息脱敏由适配器/日志层完成。
func runLogger(base *slog.Logger, run *agentdto.AgentRun) *slog.Logger {
	if base == nil {
		base = slog.Default()
	}
	if run == nil {
		return base
	}
	return base.With("run_id", run.ID, "conversation_id", run.ConversationID, "project_id", run.ProjectID, "lease_owner", run.LeaseOwner, "lease_epoch", run.LeaseEpoch)
}

func recordRunMetric(metrics *observability.Metrics, status string) {
	if metrics == nil || metrics.AgentRuns == nil {
		return
	}
	metrics.AgentRuns.WithLabelValues(status).Inc()
}
