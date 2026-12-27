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

// Ports 是 Agent 编排依赖的外部能力集合；全部由 bootstrap/agentadapters 适配注入，
// agent 模块不得直接导入 generation/canvas/channels/billing/users/settings 等业务模块。
type Ports struct {
	ModelStep     agentdto.ModelStepPort
	Canvas        agentdto.CanvasPort
	Catalog       agentdto.CatalogPort
	Skills        agentdto.SkillPort
	RuntimePolicy agentdto.RuntimePolicyPort
	ToolPolicy    agentdto.ToolPolicyPort
	UserGuard     agentdto.UserGuardPort
	Usage         agentdto.TurnUsagePort
	Media         agentdto.MediaTaskPort
	Video         agentdto.VideoAnalysisPort
	Processes     runtime.Runner
	Bridge        BridgePort
	TokenCounter  agentservice.TokenCounter
	// RunnerHealth 由后台探活协程维护的内存原子健康检查；为 nil 时视为健康，返回错误时新建 Run 快速降级拒绝。
	RunnerHealth func() error
	// Broker 是跨协作者共享的 SSE 唤醒总线；为空时 NewService 内部创建。
	Broker *EventBroker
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

// Logger 统一携带 run_id/lease_owner 等字段；敏感信息脱敏由适配器/日志层完成。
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
