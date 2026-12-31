package application

import (
	"context"
	"io"
	"mfncanvas/internal/platform/kernel"
	"net/http"
	"strings"
	"time"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingsvc "mfncanvas/internal/modules/billing/service"
	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsservice "mfncanvas/internal/modules/channels/service"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	generationsvc "mfncanvas/internal/modules/generation/service"
	logssvc "mfncanvas/internal/modules/logs/service"
	settingsdto "mfncanvas/internal/modules/settings/dto"
	settingssvc "mfncanvas/internal/modules/settings/service"
	"mfncanvas/internal/platform/observability"
	"mfncanvas/internal/shared/protocol"
	taskstate "mfncanvas/internal/shared/taskstate"
	userprincipal "mfncanvas/internal/shared/userprincipal"
)

// Actor 复用 shared/userprincipal 的操作者窄投影。
type Actor = userprincipal.Actor

// ChannelModelFromChannelsDTO 把渠道域公开模型投影为生成域窄模型，字段规则归属生成用例而非 bootstrap。
func ChannelModelFromChannelsDTO(row channelsdto.ChannelModel) ChannelModel {
	capabilityJSON := row.CapabilityConfigJSON
	if strings.TrimSpace(capabilityJSON) == "" && len(row.CapabilityConfig) > 0 {
		capabilityJSON = string(row.CapabilityConfig)
	}
	return ChannelModel{
		ID: row.ID, ChannelID: row.ChannelID, ModelKey: row.ModelKey, ProviderModelKey: row.ProviderModelKey,
		DisplayName: row.DisplayName, ChannelLabel: row.ChannelLabel, Capability: row.Capability,
		Protocol: row.Protocol, ProtocolRelease: row.ProtocolRelease, Enabled: row.Enabled,
		PriceVersion: row.PriceVersion, CapabilityVersion: row.CapabilityVersion,
		CapabilityConfigJSON: capabilityJSON, ReferenceVideoBilling: row.ReferenceVideoBilling,
	}
}

// BillingOrderViewFromBilling 把计费订单投影为生成域账单视图。
func BillingOrderViewFromBilling(order *billingdto.BillingOrder) *generationdto.BillingOrderView {
	if order == nil {
		return nil
	}
	return &generationdto.BillingOrderView{
		ID: order.ID, UserID: order.UserID, TaskID: order.TaskID, Capability: order.Capability,
		BillingMode: order.BillingMode, Status: order.Status, Quantity: order.Quantity,
		BusinessQuantity: order.BusinessQuantity, ProviderRequestID: order.ProviderRequestID, AmountMicrocredits: order.AmountMicrocredits,
		ReservedAmountMicrocredits: order.ReservedAmountMicrocredits, ActualAmountMicrocredits: order.ActualAmountMicrocredits,
		RefundedAmountMicrocredits: order.RefundedAmountMicrocredits, UsageAvailable: order.UsageAvailable,
		InputTokens: order.InputTokens, OutputTokens: order.OutputTokens,
		CachedTokens: order.CachedTokens, CacheWriteTokens: order.CacheWriteTokens,
		ImageUsageJSON: order.ImageUsageJSON, ModelKey: order.ModelKey, ChannelID: order.ChannelID,
		TierID: order.TierID, PriceVersion: order.PriceVersion, PricePolicy: order.PricePolicy,
		AuthorizedHoldLimitMicrocredits: order.AuthorizedHoldLimitMicrocredits, ChargeLimitSet: order.ChargeLimitSet,
		ChargeLimitMicrocredits: order.ChargeLimitMicrocredits,
	}
}

// ChannelModel 是渠道模型的跨模块窄投影。
type ChannelModel struct {
	ID                    string
	ChannelID             string
	ModelKey              string
	ProviderModelKey      string
	DisplayName           string
	ChannelLabel          string
	Capability            string
	Protocol              string
	ProtocolRelease       string
	Enabled               bool
	PriceVersion          int64
	CapabilityVersion     int64
	CapabilityConfigJSON  string
	ReferenceVideoBilling bool
}

// PriceTier 是渠道模型价格档的窄投影。
type PriceTier struct {
	ID               string
	ProviderModelKey string
	Enabled          bool
	PriceConfigured  bool
}

// WorkflowEntry 是工作流执行配置的窄投影（不暴露 settings/model）。
type WorkflowEntry struct {
	Provider      string
	Kind          string
	WorkflowID    string
	Title         string
	Capability    string
	Enabled       bool
	Fields        []settingsdto.WorkflowFieldMapping
	WorkflowJSON  map[string]any
	WorkflowGraph map[string]any
}

// WorkflowRunInput 是创建工作流任务的输入投影。
type WorkflowRunInput struct {
	ExpectedCapability    string
	Prompt                string
	SystemPrompt          string
	FieldValues           map[string]any
	ReferenceImages       []string
	ReferenceVideos       []string
	ReferenceAudios       []string
	Mask                  string
	Size                  string
	Quality               string
	TransparentBackground bool
	Count                 int
	VideoSeconds          string
	VideoQuality          string
	VideoGenerateAudio    bool
	VideoWatermark        bool
	AudioVoice            string
	AudioFormat           string
	AudioSpeed            float64
	AudioInstructions     string
	Source                string
	SourceID              string
	NodeID                string
	ClientTaskID          string
	IdempotencyKey        string
	RequestHash           string
}

// WorkflowTaskResult 是工作流执行返回的最小任务投影。
type WorkflowTaskResult struct {
	ID     string
	Type   string
	Status string
}

// WorkflowPreparation 是工作流任务在计费事务内预建记录的结果；Existing=true 表示幂等命中已有任务。
type WorkflowPreparation struct {
	TaskID   string
	Existing bool
	Result   WorkflowTaskResult
}

// Deps 是 generation 域通过 bootstrap 注入的跨模块窄能力。
// 跨模块依赖只以函数值/窄 DTO 表达，不直接 import 其他模块 model/repository。
// Deps 按领域/用例收窄为多个依赖分组，Service 只消费明确的端口分组。
type Deps struct {
	Identity  IdentityDeps
	Settings  SettingsDeps
	Channels  ChannelDeps
	Workflows WorkflowDeps
	Billing   BillingDeps
	Logs      LogDeps
	Storage   StorageDeps
	Media     MediaDeps
	Runtime   RuntimeDeps
	Admin     AdminDeps
	Agent     AgentDeps
	Metrics   *observability.Metrics
}

// AgentDeps 是生成用例与 Agent 模块之间的可选协作端口：
// 用户手动提交同节点生成时在共同准入事务内关闭未决媒体审批，事务提交后按需唤醒恢复投影。
type AgentDeps struct {
	SupersedeNodeApprovalTx func(ctx context.Context, tx *gorm.DB, userID, projectID, nodeID, taskID, taskType string) ([]string, error)
	ProjectWaitingReady     func(ctx context.Context, waitingIDs []string)
	// TurnBudgetLimits 按任务所属 Agent 轮次返回轮次积分/任务数/视频秒数上限与有效期；无轮次约束返回 found=false。
	TurnBudgetLimits func(tx *gorm.DB, userID, agentTurnID string) (generationdto.TurnBudgetLimits, bool, error)
}

// TaskStatusInTx 在当前事务内按用户归属只读查询指定任务状态，供跨模块节点占用核对收敛终态尝试。
func TaskStatusInTx(ctx context.Context, tx *gorm.DB, userID, taskID string) (string, bool, error) {
	if tx == nil || strings.TrimSpace(userID) == "" || strings.TrimSpace(taskID) == "" {
		return "", false, nil
	}
	return generationrepository.NewStore(tx).GetTaskStatusForUser(ctx, userID, taskID)
}

// IdentityDeps 承载 Identity 领域的窄能力端口。
type IdentityDeps struct {
	UserFromContext func(ctx context.Context) (Actor, bool)
	// UserActive 返回账号存在且未停用；查询失败必须显式返回，禁止继续创建新任务或预占。
	UserActive func(store *gorm.DB, userID string) (bool, error)
	// LockActiveUserTx 在任务建单事务内锁定用户行并返回账号是否可用，与停用/删除事务串行化。
	LockActiveUserTx func(tx *gorm.DB, userID string) (bool, error)
}

// SettingsDeps 承载 Settings 领域的窄能力端口。
type SettingsDeps struct {
	FeatureEnabled  func(store *gorm.DB, key string) (bool, error)
	AgentStepLimits func(store *gorm.DB) (maxOutputTokens int64, timeoutSeconds int, err error)
}

// ChannelDeps 承载 Channels 领域的窄能力端口。
type ChannelDeps struct {
	GetModelChannel                       func(store *gorm.DB, id string) (channelsdto.ChannelRuntime, bool, error)
	AcquireModelChannel                   func(ctx context.Context, store *gorm.DB, id string, opts channelsservice.KeySelectOptions) (channelsdto.ChannelRuntime, bool, error)
	GetChannelModel                       func(store *gorm.DB, channelID, modelKey string) (ChannelModel, bool, error)
	GetChannelModelByID                   func(store *gorm.DB, id string) (ChannelModel, bool, error)
	AttachChannelModelPriceTiers          func(store *gorm.DB, row *ChannelModel) error
	ResolveStoredChannelModelCapability   func(store *gorm.DB, row ChannelModel) (*channelsservice.ModelCapabilityConfig, error)
	ResolveLogicalModelSelection          func(store *gorm.DB, actor Actor, logicalModelID string, input map[string]any, taskType, operation, requiredRouteID string) (map[string]any, *channelsservice.RoutedModel, error)
	ResolveLogicalModelSelectionExcluding func(store *gorm.DB, actor Actor, logicalModelID string, input map[string]any, taskType, operation string, excludeRouteIDs []string) (map[string]any, *channelsservice.RoutedModel, error)
	RecordRouteUpstreamFailure            func(ctx context.Context, channelID, channelModelID string, statusCode int, errorText string, retryAfter time.Duration)
	RecordRouteUpstreamFailureWithKey     func(ctx context.Context, channelID, channelModelID, channelKeyID string, statusCode int, errorText string, retryAfter time.Duration)
	RecordRouteSuccess                    func(ctx context.Context, logicalModelID, affinityKey, routeID string, switched bool)
	RecordChannelKeySuccess               func(ctx context.Context, channelID, affinityKey, keyID string, switched bool)
	MaxFailoverAttempts                   func() int
	BuildChannelModelProtocolBinding      func(store *gorm.DB, channel channelsdto.ChannelRuntime, modelKey string) (protocolID, release string)
	IsDeclarativeProtocol                 func(protocolID string) (bool, error)
	ResolveSystemChannelModelSelection    func(store *gorm.DB, check func(string) (bool, error), actor Actor, input map[string]any, taskType, operation string) (map[string]any, error)
	ValidateTaskCapability                func(store *gorm.DB, input map[string]any) error
	ValidateTaskCapabilityWithOptions     func(store *gorm.DB, input map[string]any, compressEnabled bool) error
	ChannelMediaTransport                 func(store *gorm.DB, channelID string) (*channelsservice.ReferenceMediaTransport, error)
	ApplyChannelModelOutboundAuth         func(req *http.Request, channel channelsdto.ChannelRuntime, modelKey string) error
	ListAgentTextModels                   func(ctx context.Context, userID string) ([]channelsservice.AgentTextModelInfo, error)
	ResolveAgentTextModel                 func(ctx context.Context, userID, model, channelID, providerModelKey string, excludeRouteIDs []string) (channelsservice.AgentTextModelInfo, error)
}

// WorkflowDeps 承载 Workflows 领域的窄能力端口。
type WorkflowDeps struct {
	PrepareWorkflow              func(store *gorm.DB, ctx context.Context, actor Actor, channel channelsdto.ChannelRuntime, row ChannelModel, entry WorkflowEntry, input WorkflowRunInput, billingOrderID string, credits float64) (WorkflowPreparation, error)
	SubmitWorkflow               func(store *gorm.DB, ctx context.Context, actor Actor, channel channelsdto.ChannelRuntime, row ChannelModel, entry WorkflowEntry, input WorkflowRunInput, taskID, billingOrderID string, credits float64) (WorkflowTaskResult, error)
	RequireWorkflowPluginForUser func(store *gorm.DB, userID, protocol string) error
	QueryWorkflow                func(store *gorm.DB, ctx context.Context, actor Actor, taskID string) (WorkflowTaskResult, error)
	WorkflowTaskNotFound         func(err error) bool
}

// BillingDeps 承载 Billing 领域的窄能力端口。
type BillingDeps struct {
	QuotePrice             func(*gorm.DB, billingsvc.QuoteRequest) (*billingsvc.QuotedPrice, error)
	QuoteModelPrice        func(store *gorm.DB, req billingsvc.QuoteRequest) error
	ReserveBillingForModel func(store *gorm.DB, req billingsvc.ReserveBillingRequest) (*generationdto.BillingOrderView, error)
	// BatchGetBillingOrders 可选批量读取账单视图（消除执行计划列表 N+1 查询）；未注入时回退按去重 ID 调 GetBillingOrder。
	BatchGetBillingOrders        func(store *gorm.DB, orderIDs []string) (map[string]*generationdto.BillingOrderView, error)
	GetBillingOrder              func(store *gorm.DB, orderID string) (*generationdto.BillingOrderView, error)
	UpdateBillingOrderTaskID     func(store *gorm.DB, orderID, taskID string) error
	MarkBillingRunning           func(store *gorm.DB, orderID, providerRequestID string) error
	BillingFailureRequiresReview func(store *gorm.DB, orderID, dispatchState string, cause error) bool
	RecordBillingTokenUsage      func(store *gorm.DB, orderID string, usageBody []byte) error
	// FinalizeTaskOutcomeInTx 是任务终态与账单终态同事务收敛的唯一入口（由 billing 模块实现注入）。
	FinalizeTaskOutcomeInTx func(tx *gorm.DB, orderID string, outcome billingdto.TaskSettlementOutcome) error
	// LockTaskSettlementAccountTx 在任务终态事务写任务行前预锁账单归属的算力账户（统一锁序）。
	LockTaskSettlementAccountTx func(tx *gorm.DB, orderID string) error
	// ApplyRouteSwitch 在同一事务内同步应用线路切换：unified 锁用户售价更成本；channel 按原单时间重算并在原上限内调整预占差额。
	ApplyRouteSwitch func(tx *gorm.DB, req billingsvc.RouteSwitchRequest) (*billingsvc.RouteSwitchResult, error)
	// HeldCreditsForAgentTurn 统计同一 Agent 轮次已占用积分，配合轮次上限复核本次切线预留。
	HeldCreditsForAgentTurn func(tx *gorm.DB, userID, agentTurnID string) (int64, error)
	// ParseTokenUsage 把上游响应解析为 Token 用量证据；失败时返回错误供证据标记 unavailable。
	ParseTokenUsage func(body []byte, capability string) (billingdto.TokenUsage, error)
}

// LogDeps 承载 Logs 领域的窄能力端口。
type LogDeps struct {
	TaskAnalyticsMeta         func(store *gorm.DB, task generationdto.TaskLogSnapshot, channelID, channelName, modelKey, capability string, videoSeconds int) logssvc.ProviderAnalyticsContext
	EnsureFailedAttemptLogged func(store *gorm.DB, ctx context.Context, task generationdto.TaskLogSnapshot, cause error)
	LogUpstreamCall           func(ctx context.Context, entry generationdto.TaskLogEntry)
	DocumentLooksSuccessful   func(store *gorm.DB, orderID string) (bool, error)
	LookupLogTask             func(store *gorm.DB, logID string) (taskID, userID string, found bool, err error)
	LookupLogMeta             func(store *gorm.DB, logID string) (generationdto.APICallLogMeta, bool, error)
}

// StorageDeps 承载 Storage 领域的窄能力端口。
type StorageDeps struct {
	// WithQuota 在开启数据库事务前获取账号级存储配额锁（进程内），最外层保护联合写入。
	WithQuota func(userID string, fn func() error) error
	// AdmitMediaTaskCreate 在调用方已持有配额锁的数据库事务内执行创建配额预检，禁止再获取配额锁。
	AdmitMediaTaskCreate   func(store *gorm.DB, userID string, estimatedTaskBytes int64) error
	StoreGeneratedResource func(ctx context.Context, store *gorm.DB, userID, mime string, data []byte, width, height int, durationMs int64) (generationdto.StoredResource, error)
	// StoreGeneratedResourceFile 显式流式落库端口（按受控临时文件路径直传，避免大视频整包进堆）。
	StoreGeneratedResourceFile func(ctx context.Context, store *gorm.DB, userID, mime, filePath string, size int64, width, height int, durationMs int64) (generationdto.StoredResource, error)
	GetReadyResource           func(store *gorm.DB, userID, resourceID string) (generationdto.ReadyResource, error)
	// BatchGetReadyResources 可选批量读取用户就绪资源（消除多输出登记与结果归一化循环 N+1）；未注入时回退 GetReadyResource。
	BatchGetReadyResources func(store *gorm.DB, userID string, resourceIDs []string) (map[string]generationdto.ReadyResource, error)
	SaveGenerationAsset    func(store *gorm.DB, userID, assetID, kind, title, url string, payload map[string]any) error
	GeneratedFileByteLimit func(store *gorm.DB) (int64, error)
	// ReleaseUnreferencedResource 确认无引用后软删资源并写入删除 outbox。
	// retained=true 表示仍被引用须保留；查询失败必须返回 error，不得当成无引用。
	ReleaseUnreferencedResource func(ctx context.Context, userID, resourceID string) (retained bool, err error)
}

// MediaDeps 承载 Media 领域的窄能力端口。
type MediaDeps struct {
	LoadGenerationMedia func(userID, resourceID string) (generationsvc.GenerationMediaObject, error)
	OpenGenerationMedia func(ctx context.Context, object generationsvc.GenerationMediaObject) (io.ReadCloser, error)
	MediaByteLimit      func(store *gorm.DB) (int64, error)
	ProviderResourceURL func(store *gorm.DB, object generationsvc.GenerationMediaObject) (string, error)
	// PublishEphemeralMedia 可选端口：按内容 SHA256 将内存衍生图（压缩/EXIF 扶正后）发布到对象存储并返回短效签名 URL。
	PublishEphemeralMedia func(ctx context.Context, contentSHA256, mimeType string, data []byte, ttl time.Duration) (string, error)
}

// RuntimeDeps 承载 Runtime 领域的窄能力端口。
type RuntimeDeps struct {
	DetachedProviderPollDelay time.Duration
	Wake                      func()
	NotifyTerminal            func(taskID string, terminal bool)
	// OnTaskTerminal 在任务进入终态（succeeded/failed/cancelled）且数据库事务提交成功后触发，
	// 供跨模块观察者（如 Agent 媒体等待唤醒）零轮询即时感知终态；严禁在数据库事务内调用。
	OnTaskTerminal   func(taskID string, status taskstate.TaskStatus)
	TryMedia         func() func()
	RunWorker        func(ctx context.Context, claim func() func()) error
	ProtocolRegistry func() (*protocol.Registry, error)
	Pool             OutboundPool
	PolicyHolder     *generationsvc.GenerationPolicyHolder
}

// AdminDeps 承载 Admin 领域的窄能力端口。
type AdminDeps struct {
	AppendAdminAudit func(store *gorm.DB, actorID, action, resourceType, resourceID, summary string, details map[string]any)
	AdminCheck       func(actor Actor) error
}

// OutboundPool 是出站 HTTP 客户端端口；bootstrap 使用 platform/outbound.Pool 适配。
type OutboundPool interface {
	OutboundHTTPClient(timeout time.Duration) *http.Client
}

// HTTPDoer 与 *http.Client 签名一致的最小接口，避免 application 测试依赖具体池实现。
type HTTPDoer interface {
	Do(req *http.Request) (*http.Response, error)
}

// Service 承载生成任务查询、取消、恢复、创建、执行、策略自治与协议编排用例。
type Service struct {
	store        *gorm.DB
	deps         Deps
	metrics      *observability.Metrics
	policyHolder *generationsvc.GenerationPolicyHolder
}

func (svc Service) recordTaskTransition(taskType string, from, to taskstate.TaskStatus) {
	if svc.metrics == nil || svc.metrics.TaskStateTransitions == nil {
		return
	}
	if strings.TrimSpace(taskType) == "" {
		taskType = "unknown"
	}
	svc.metrics.TaskStateTransitions.WithLabelValues(taskType, string(from), string(to)).Inc()
}

func New(store *gorm.DB, deps Deps) Service {
	holder := deps.Runtime.PolicyHolder
	if holder == nil {
		holder = generationsvc.NewGenerationPolicyHolder(nil)
	}
	return Service{store: store, deps: deps, metrics: deps.Metrics, policyHolder: holder}
}

// WithContext 返回绑定指定请求上下文的浅拷贝 Service，确保下游数据库读写响应调用方取消。
func (svc Service) WithContext(ctx context.Context) Service {
	if svc.store == nil || ctx == nil {
		return svc
	}
	svc.store = svc.store.WithContext(ctx)
	return svc
}

// afterTaskTerminalCommit 是任务进入终态且数据库事务提交成功后的唯一后置收口：
// 统一记录状态迁移指标（from 非空时）并触发跨模块终态回调（OnTaskTerminal）。
// 严禁在数据库事务内调用，避免持锁回调或事务回滚后发出假终态信号。
func (svc Service) afterTaskTerminalCommit(taskID, taskType string, from, to taskstate.TaskStatus) {
	if from != "" {
		svc.recordTaskTransition(taskType, from, to)
	}
	svc.notifyTaskTerminal(taskID, to)
}

// notifyTaskTerminal 在任务终态事务提交成功后通知外部观察者（如 Agent 零轮询唤醒）。
// 严禁在数据库事务内调用，避免持锁回调或回滚后发出假终态信号。
func (svc Service) notifyTaskTerminal(taskID string, status taskstate.TaskStatus) {
	taskID = strings.TrimSpace(taskID)
	if taskID == "" || svc.deps.Runtime.OnTaskTerminal == nil {
		return
	}
	switch status {
	case taskstate.TaskStatusSucceeded, taskstate.TaskStatusFailed, taskstate.TaskStatusCancelled:
		svc.deps.Runtime.OnTaskTerminal(taskID, status)
	}
}

// ActiveMediaTaskCount 返回指定用户当前在途（queued/running）媒体生成任务数，供 Agent 批量并发流控使用。
// 直接走纯 SELECT COUNT(*) 索引计数，避免拉回完整任务行。
func (svc Service) ActiveMediaTaskCount(ctx context.Context, userID string) (int64, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return 0, nil
	}
	if svc.store == nil {
		return 0, nil
	}
	activeStatuses := taskstate.ActiveTaskStatuses()
	statuses := make([]string, 0, len(activeStatuses))
	for _, st := range activeStatuses {
		statuses = append(statuses, string(st))
	}
	mediaTypes := []string{"canvas_image", "canvas_video", "video", "canvas_audio"}
	return generationrepository.NewStore(svc.store).CountUserTasksByTypesAndStatuses(ctx, userID, mediaTypes, statuses)
}

// detachedProviderPollDelay 返回当前实例配置的异步上游回查间隔。
func (svc Service) detachedProviderPollDelay() time.Duration {
	if svc.deps.Runtime.DetachedProviderPollDelay > 0 {
		return svc.deps.Runtime.DetachedProviderPollDelay
	}
	return generationsvc.DefaultDetachedProviderPollDelay
}

func (svc Service) featureEnabled(store *gorm.DB, key string) (bool, error) {
	if svc.deps.Settings.FeatureEnabled != nil {
		return svc.deps.Settings.FeatureEnabled(store, key)
	}
	value, err := settingssvc.GetFeatureAvailability(store)
	if err != nil {
		return false, err
	}
	return value.Enabled(key)
}

func (svc Service) logTaskSnapshot(task *generationdto.Task) generationdto.TaskLogSnapshot {
	if task == nil {
		return generationdto.TaskLogSnapshot{}
	}
	return generationdto.TaskLogSnapshot{
		ID: task.ID, TraceID: task.TraceID, RequestID: task.RequestID, UserID: task.UserID,
		Type: task.Type, Status: string(task.Status), MediaStage: task.MediaStage,
		Prompt: task.Prompt, Operation: task.Operation, Model: task.Model,
		ProviderRequestID: task.ProviderRequestID, BillingOrderID: task.BillingOrderID,
		InputJSON: task.InputJSON, ResultJSON: task.ResultJSON,
		ProtocolBindingJSON: task.ProtocolBindingJSON, RouteRun: task.RouteRun, StartedAt: task.StartedAt,
	}
}

func (svc Service) requireAdmin(actor Actor) error {
	if svc.deps.Admin.AdminCheck != nil {
		return svc.deps.Admin.AdminCheck(actor)
	}
	if strings.TrimSpace(actor.Role) != "admin" {
		return kernel.BadRequest("权限不足")
	}
	return nil
}

// isWorkflowProviderProtocol 与 channels/model 的工作流协议识别保持一致；
// generation 不反向依赖 workflows，也不跨模块引用 channels/model。
func isWorkflowProviderProtocol(protocol string) bool {
	switch strings.ToLower(strings.TrimSpace(protocol)) {
	case "runninghub-workflow-image", "runninghub-workflow-video", "runninghub-workflow-audio",
		"comfyui-workflow-image", "comfyui-workflow-video", "comfyui-workflow-audio":
		return true
	default:
		return false
	}
}

func workflowProviderFromProtocol(protocol string) string {
	protocol = strings.ToLower(strings.TrimSpace(protocol))
	switch {
	case strings.HasPrefix(protocol, "runninghub-workflow-"):
		return "runninghub"
	case strings.HasPrefix(protocol, "comfyui-workflow-"):
		return "comfyui"
	default:
		return ""
	}
}

func workflowProviderProtocolCapability(protocol string) string {
	if !isWorkflowProviderProtocol(protocol) {
		return ""
	}
	protocol = strings.ToLower(strings.TrimSpace(protocol))
	switch {
	case strings.HasSuffix(protocol, "-image"):
		return "image"
	case strings.HasSuffix(protocol, "-video"):
		return "video"
	case strings.HasSuffix(protocol, "-audio"):
		return "audio"
	default:
		return ""
	}
}
