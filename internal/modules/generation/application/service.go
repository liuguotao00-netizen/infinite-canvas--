package application

import (
	"context"
	"io"
	"net/http"
	"strings"
	"time"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingsvc "mfncanvas/internal/modules/billing/service"
	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsservice "mfncanvas/internal/modules/channels/service"
	generationdto "mfncanvas/internal/modules/generation/dto"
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
		ProviderRequestID: order.ProviderRequestID, AmountMicrocredits: order.AmountMicrocredits,
		ReservedAmountMicrocredits: order.ReservedAmountMicrocredits, ActualAmountMicrocredits: order.ActualAmountMicrocredits,
		RefundedAmountMicrocredits: order.RefundedAmountMicrocredits, UsageAvailable: order.UsageAvailable,
		OutputTokens: order.OutputTokens,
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
	Metrics   *observability.Metrics
}

// IdentityDeps 承载 Identity 领域的窄能力端口。
type IdentityDeps struct {
	UserFromContext func(ctx context.Context) (Actor, bool)
}

// SettingsDeps 承载 Settings 领域的窄能力端口。
type SettingsDeps struct {
	FeatureEnabled func(store *gorm.DB, key string) (bool, error)
}

// ChannelDeps 承载 Channels 领域的窄能力端口。
type ChannelDeps struct {
	GetModelChannel                     func(store *gorm.DB, id string) (channelsdto.ChannelRuntime, bool, error)
	GetChannelModel                     func(store *gorm.DB, channelID, modelKey string) (ChannelModel, bool, error)
	GetChannelModelByID                 func(store *gorm.DB, id string) (ChannelModel, bool, error)
	AttachChannelModelPriceTiers        func(store *gorm.DB, row *ChannelModel) error
	ResolveStoredChannelModelCapability func(row ChannelModel) (*channelsservice.ModelCapabilityConfig, error)
	ResolveLogicalModelSelection        func(store *gorm.DB, actor Actor, logicalModelID string, input map[string]any, taskType, operation string) (map[string]any, *channelsservice.RoutedModel, error)
	SelectModelChannel                  func(modelKey, channelID string) (channelsdto.ChannelRuntime, error)
	BuildChannelModelProtocolBinding    func(store *gorm.DB, channel channelsdto.ChannelRuntime, modelKey string) (protocolID, release string)
	IsDeclarativeProtocol               func(protocolID string) (bool, error)
	ResolveSystemChannelModelSelection  func(store *gorm.DB, check func(string) (bool, error), actor Actor, input map[string]any, taskType, operation string) (map[string]any, error)
	ValidateTaskCapability              func(store *gorm.DB, input map[string]any) error
	ChannelMediaTransport               func(store *gorm.DB, channelID string) (*channelsservice.ReferenceMediaTransport, error)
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
	QuoteModelPrice                func(store *gorm.DB, req billingsvc.QuoteRequest) error
	ReserveBillingForModel         func(store *gorm.DB, req billingsvc.ReserveBillingRequest) (*generationdto.BillingOrderView, error)
	GetBillingOrder                func(store *gorm.DB, orderID string) (*generationdto.BillingOrderView, error)
	UpdateBillingOrderTaskID       func(store *gorm.DB, orderID, taskID string) error
	MarkBillingRunning             func(store *gorm.DB, orderID, providerRequestID string) error
	RefundBilling                  func(store *gorm.DB, orderID, note string) error
	MarkBillingUncertain           func(store *gorm.DB, orderID, errorText string) error
	SettleBilling                  func(store *gorm.DB, orderID, providerRequestID string) error
	RestoreRefundedBilling         func(store *gorm.DB, orderID, providerRequestID string) error
	SettleBillingWithAudioDuration func(store *gorm.DB, orderID, providerRequestID string, durationMs int64) error
	BillingFailureRequiresReview   func(store *gorm.DB, orderID, taskID string, cause error) bool
	RecordBillingTokenUsage        func(store *gorm.DB, orderID string, usageBody []byte) error
	// FinalizeTaskOutcomeInTx 是任务终态与账单终态同事务收敛的唯一入口（由 billing 模块实现注入）。
	FinalizeTaskOutcomeInTx func(tx *gorm.DB, orderID string, outcome billingdto.TaskSettlementOutcome) error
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
	AdmitMediaTaskCreate   func(store *gorm.DB, userID string, estimatedTaskBytes int64) error
	StoreGeneratedResource func(ctx context.Context, store *gorm.DB, userID, mime string, data []byte, width, height int, durationMs int64) (generationdto.StoredResource, error)
	GetReadyResource       func(store *gorm.DB, userID, resourceID string) (generationdto.ReadyResource, error)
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
}

// RuntimeDeps 承载 Runtime 领域的窄能力端口。
type RuntimeDeps struct {
	DetachedProviderPollDelay time.Duration
	Wake                      func()
	NotifyTerminal            func(taskID string, terminal bool)
	TryMedia                  func() func()
	RunWorker                 func(ctx context.Context, claim func() func()) error
	WorkflowTaskID            func(userID, kind, id string) string
	ProtocolRegistry          func() (*protocol.Registry, error)
	Pool                      OutboundPool
}

// AdminDeps 承载 Admin 领域的窄能力端口。
type AdminDeps struct {
	AppendAdminAudit   func(store *gorm.DB, actorID, action, resourceType, resourceID, summary string, details map[string]any)
	ToolPromptResolver func(store *gorm.DB, userID string, toolType string, toolID int64) (prompt string, enabled bool, actualType string, err error)
	AdminCheck         func(actor Actor) error
}

// OutboundPool 是出站 HTTP 客户端端口；bootstrap 使用 platform/outbound.Pool 适配。
type OutboundPool interface {
	OutboundHTTPClient(timeout time.Duration) *http.Client
}

// HTTPDoer 与 *http.Client 签名一致的最小接口，避免 application 测试依赖具体池实现。
type HTTPDoer interface {
	Do(req *http.Request) (*http.Response, error)
}

// Service 承载生成任务查询、取消、恢复、创建、执行与协议编排用例。
type Service struct {
	store   *gorm.DB
	deps    Deps
	metrics *observability.Metrics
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
	return Service{store: store, deps: deps, metrics: deps.Metrics}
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
		return settingssvc.BadRequest("权限不足")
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
