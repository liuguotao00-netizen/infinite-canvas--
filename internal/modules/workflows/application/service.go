package application

import (
	"context"
	"encoding/json"
	"mfncanvas/internal/platform/kernel"
	"net/http"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelssvc "mfncanvas/internal/modules/channels/service"
	generationsvc "mfncanvas/internal/modules/generation/service"
	settingsdto "mfncanvas/internal/modules/settings/dto"
	"mfncanvas/internal/modules/workflows"
	outbound "mfncanvas/internal/platform/outbound"
	taskstate "mfncanvas/internal/shared/taskstate"
	userprincipal "mfncanvas/internal/shared/userprincipal"
)

// Actor 复用 shared/userprincipal 的操作者窄投影。
type Actor = userprincipal.Actor

// ComfyBridgeRef 是 Comfy Bridge 租约/回传用例需要的 Bridge 归属最小投影。
type ComfyBridgeRef struct {
	ID         string
	OwnerScope string
	OwnerID    string
}

// WorkflowEntry 是工作流执行配置的跨模块窄投影（不暴露 settings/model）。
type WorkflowEntry struct {
	Provider      string                             `json:"provider"`
	Kind          string                             `json:"kind"`
	WorkflowID    string                             `json:"workflowId"`
	Title         string                             `json:"title"`
	Capability    string                             `json:"capability"`
	Enabled       bool                               `json:"enabled"`
	Fields        []settingsdto.WorkflowFieldMapping `json:"fields"`
	WorkflowJSON  map[string]any                     `json:"workflowJson,omitempty"`
	WorkflowGraph map[string]any                     `json:"workflowGraph,omitempty"`
}

// ChannelModel 是工作流执行需要的渠道模型窄投影。
type ChannelModel struct {
	ModelKey        string
	Protocol        string
	ProtocolRelease string
	ChannelLabel    string
}

// BillingOrder 是计费预留/结算所需的窄投影。
type BillingOrder struct {
	ID          string
	BillingMode string
	Capability  string
	Quantity    int64
	Status      string
}

// ReserveBillingRequest 是工作流预占计费的类型化入参，避免长位置参数丢失价档与用量。
type ReserveBillingRequest struct {
	UserID                string
	IdempotencyKey        string
	ModelKey              string
	Capability            string
	ChannelID             string
	Quantity              int64
	Context               map[string]string
	ImageInputs           int64
	ImageOutputs          int64
	ReferenceVideoCount   int64
	ReferenceVideoSeconds int64
	TaskID                string
	Scene                 string
	PriceTierID           string
}

// LogEntry 是工作流调用日志的窄投影，由 bootstrap 转换到 logs 应用。
type LogEntry struct {
	UserID                string
	UserDisplayName       string
	TaskID                string
	TraceID               string
	RequestID             string
	RouteRun              int
	BillingOrderID        string
	Source                string
	Path                  string
	Method                string
	UpstreamURL           string
	Model                 string
	ChannelID             string
	ChannelName           string
	ChannelKeyID          string
	ChannelKeyMasked      string
	Capability            string
	RequestKind           string
	StatusCode            int
	DurationMs            int64
	RequestBody           string
	ResponseBody          string
	Error                 string
	Billable              bool
	ProtocolPluginID      string
	ProtocolPluginName    string
	ProtocolPluginVersion string
	ProtocolProviderID    string
}

// ProviderLogMeta 是日志上下文归属窄投影。
type ProviderLogMeta struct {
	UserID                string
	UserDisplayName       string
	ChannelID             string
	ChannelName           string
	ChannelKeyID          string
	ChannelKeyMasked      string
	Model                 string
	Capability            string
	BillingOrderID        string
	ProtocolPluginID      string
	ProtocolPluginName    string
	ProtocolPluginVersion string
	ProtocolProviderID    string
}

// ReadyResourceMeta 是结果归一化需要的存储资源元数据。
type ReadyResourceMeta struct {
	ID         string
	UserID     string
	Width      int
	Height     int
	DurationMs int64
	Size       int64
	MimeType   string
}

// Deps 是 workflows 域通过 bootstrap 注入的跨模块窄能力。
type Deps struct {
	UserFromContext         func(ctx context.Context) (Actor, bool)
	UserDisplayNameByID     func(store *gorm.DB, userID string) (string, error)
	ClearSystemBridgeConfig func(tx *gorm.DB, bridgeID string, edit func(raw []byte, bridgeID string) (json.RawMessage, bool, error)) error

	Poller              *workflows.Poller
	Pool                *outbound.Pool
	SafeProxyHTTPClient func() *http.Client

	// channels
	SelectModelChannel                 func(store *gorm.DB, modelName string) (channelsdto.ChannelRuntime, error)
	AcquireChannelRuntime              func(ctx context.Context, store *gorm.DB, channelID string, opts channelssvc.KeySelectOptions) (channelsdto.ChannelRuntime, bool, error)
	ListEnabledModels                  func(store *gorm.DB, capability string) ([]string, error)
	LoadSystemChannels                 func(store *gorm.DB) ([]channelsdto.ChannelRuntime, error)
	HydrateChannels                    func(store *gorm.DB, channels []channelsdto.ChannelRuntime) ([]channelsdto.ChannelRuntime, error)
	BuildModelChannelURL               func(channel channelsdto.ChannelRuntime, path string) string
	IsGeminiChannel                    func(channel channelsdto.ChannelRuntime) bool
	SetModelChannelAuthHeader          func(req *http.Request, channel channelsdto.ChannelRuntime)
	IsDeclarativeProtocol              func(id string) (bool, error)
	ResolveSystemChannelModelSelection func(store *gorm.DB, check func(string) (bool, error), actor Actor, input map[string]any, taskType string, operation string) (map[string]any, error)

	// moderation
	// ModerateInput 对工作流草稿（DraftCreativeWorkflow）的文本需求与参考图在调用上游前执行内容合规审核。
	ModerateInput func(ctx context.Context, texts []string, imageURLs []string) error

	// settings
	WorkflowAgentSettings func(store *gorm.DB) (WorkflowAgentSettings, error)
	FeatureEnabled        func(store *gorm.DB, key string) (bool, error)

	// users / plugins
	UserCanUseRemoteChannel func(actor Actor) bool
	RequirePluginForUser    func(store *gorm.DB, userID, pluginID string) error
	PluginStateForUser      func(store *gorm.DB, actorID string, admin bool, pluginID string) (platformAvailable bool, effectiveEnabled bool, err error)

	// billing
	ReserveBillingForModel          func(store *gorm.DB, req ReserveBillingRequest) (*BillingOrder, error)
	RecordBillingTokenUsage         func(store *gorm.DB, orderID string, responseBody []byte) error
	MarkBillingRunning              func(store *gorm.DB, orderID, providerRequestID string) error
	GetBillingOrder                 func(store *gorm.DB, orderID string) (*BillingOrder, error)
	UpdateBillingOrderTaskID        func(store *gorm.DB, orderID, taskID string) error
	RecordWorkflowImageBillingUsage func(store *gorm.DB, orderID, userID, taskID string, reservedOutputs int64) error
	// RunningHubTaskMaxDuration 可选覆盖已绑定上游 ID 的 RunningHub 工作流有界总超时（默认 6h）。
	RunningHubTaskMaxDuration time.Duration
	// LockTaskSettlementAccountInTx 在工作流任务终态事务写任务行前预锁账单归属的算力账户，
	// 保证与统一锁序一致：credit_accounts → tasks → billing_orders。
	LockTaskSettlementAccountInTx func(tx *gorm.DB, billingOrderID string) error
	// FinalizeTaskOutcomeInTx 统一调用 billing 终态事务入口（任务终态与账单终态同事务收敛）。
	FinalizeTaskOutcomeInTx func(tx *gorm.DB, orderID string, outcome WorkflowBillingOutcome) error

	// OnTaskTerminal 在工作流任务进入终态（succeeded/failed/cancelled）且数据库事务提交成功后触发，
	// 供跨模块观察者（如 Agent 媒体等待唤醒）零轮询即时感知终态；严禁在数据库事务内调用。
	OnTaskTerminal func(taskID string, status taskstate.TaskStatus)

	// generation result persistence / logs
	StoreTaskResultMedia     func(ctx context.Context, store *gorm.DB, record generationsvc.WorkflowTaskRecord, mime string, data []byte, meta generationsvc.ResultMediaMeta) (generationsvc.StoredResultRef, error)
	StoreTaskResultMediaFile func(ctx context.Context, store *gorm.DB, record generationsvc.WorkflowTaskRecord, mime, filePath string, size int64, meta generationsvc.ResultMediaMeta) (generationsvc.StoredResultRef, error)
	GetReadyResourceMeta     func(store *gorm.DB, userID, resourceID string) (ReadyResourceMeta, error)
	LogAPICall               func(store *gorm.DB, ctx context.Context, entry LogEntry) error
	LogUpstreamCall          func(ctx context.Context, entry LogEntry)
	WithProviderAnalytics    func(ctx context.Context, meta ProviderLogMeta) context.Context
}

// WorkflowAgentSettings 是 Agent 草稿生成需要的默认模型与系统提示词。
type WorkflowAgentSettings struct {
	SystemPrompt string
}

// taskTerminalHook 为按值传递的 Service 提供线程安全、跨浅拷贝共享的终态回调迟绑定槽位。
type taskTerminalHook struct {
	mu sync.RWMutex
	fn func(taskID string, status taskstate.TaskStatus)
}

// Service 承载创作工作流、任务编排、RunningHub/Comfy 桥接与工作流插件能力。
type Service struct {
	store        *gorm.DB
	deps         Deps
	terminalHook *taskTerminalHook
}

func New(store *gorm.DB, deps Deps) Service {
	return Service{
		store:        store,
		deps:         deps,
		terminalHook: &taskTerminalHook{fn: deps.OnTaskTerminal},
	}
}

// SetOnTaskTerminal 线程安全地迟绑定工作流任务终态通知回调；
// 通过共享堆槽位确保 bootstrap 阶段绑定后，所有已按值传递的 Service 浅拷贝立即可见。
func (svc Service) SetOnTaskTerminal(fn func(taskID string, status taskstate.TaskStatus)) {
	if svc.terminalHook == nil {
		return
	}
	svc.terminalHook.mu.Lock()
	svc.terminalHook.fn = fn
	svc.terminalHook.mu.Unlock()
}

// notifyTaskTerminal 在工作流任务终态事务提交成功后通知外部观察者（如 Agent 零轮询唤醒）。
// 严禁在数据库事务内调用，避免持锁回调或回滚后发出假终态信号。
func (svc Service) notifyTaskTerminal(taskID string, status taskstate.TaskStatus) {
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return
	}
	var fn func(taskID string, status taskstate.TaskStatus)
	if svc.terminalHook != nil {
		svc.terminalHook.mu.RLock()
		fn = svc.terminalHook.fn
		svc.terminalHook.mu.RUnlock()
	}
	if fn == nil {
		fn = svc.deps.OnTaskTerminal
	}
	if fn == nil {
		return
	}
	switch status {
	case taskstate.TaskStatusSucceeded, taskstate.TaskStatusFailed, taskstate.TaskStatusCancelled:
		fn(taskID, status)
	}
}

func (svc Service) currentUser(ctx context.Context) (Actor, bool) {
	if svc.deps.UserFromContext == nil {
		return Actor{}, false
	}
	user, ok := svc.deps.UserFromContext(ctx)
	if !ok || user.ID == "" {
		return Actor{}, false
	}
	return user, true
}

func (svc Service) lockTaskSettlementAccountTx(tx *gorm.DB, billingOrderID string) error {
	billingOrderID = strings.TrimSpace(billingOrderID)
	if tx == nil || billingOrderID == "" || svc.deps.LockTaskSettlementAccountInTx == nil {
		return nil
	}
	return svc.deps.LockTaskSettlementAccountInTx(tx, billingOrderID)
}

func settingsBadRequest(message string) error {
	return kernel.BadRequest(message)
}

func settingsSafeMessage(message string) error {
	return kernel.BadRequest(message)
}
