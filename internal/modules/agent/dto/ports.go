package dto

import (
	"context"
	"errors"
	"strings"
	"time"
)

// ErrStaleLease 表示 API Run 租约已失效、失租或 epoch 不匹配（全模块唯一哨兵错误）。
var ErrStaleLease = errors.New("agent run lease is stale or lost")

// ResolvedModelInfo 是渠道/逻辑模型解析后的窄投影，供 Agent 编排与思考能力校验使用。
type ResolvedModelInfo struct {
	RouteID                 string         `json:"routeId,omitempty"`
	LogicalModelID          string         `json:"logicalModelId,omitempty"`
	ChannelID               string         `json:"channelId,omitempty"`
	ModelKey                string         `json:"modelKey,omitempty"`
	DisplayName             string         `json:"displayName,omitempty"`
	Provider                string         `json:"provider,omitempty"`
	Config                  map[string]any `json:"config,omitempty"`
	ContextWindow           int            `json:"contextWindow,omitempty"`
	MaxTokens               int            `json:"maxTokens,omitempty"`
	SafeContextWindow       int            `json:"safeContextWindow,omitempty"`
	SafeMaxTokens           int            `json:"safeMaxTokens,omitempty"`
	ContextWindowConfigured bool           `json:"contextWindowConfigured,omitempty"`
	BudgetSource            string         `json:"budgetSource,omitempty"`
	ThinkingLevels          []string       `json:"thinkingLevels,omitempty"`
	ThinkingDefault         string         `json:"thinkingDefault,omitempty"`
	SupportsThinking        bool           `json:"supportsThinking"`
	// SupportsImages 来自文本模型能力声明（text.references.maxImages>0），不支持时不得默默丢图后声称已看图。
	SupportsImages bool `json:"supportsImages,omitempty"`
	// MaxImages 是文本模型单次可携带的图片上限；视频分析按该上限分批并校验视觉能力。
	MaxImages int `json:"maxImages,omitempty"`
	// SupportsNativeTools 表示解析后的协议是否支持原生工具调用（严格 fail-closed，不支持即拒绝）。
	SupportsNativeTools bool `json:"supportsNativeTools,omitempty"`
}

// ModelStepInput 是模型网关同步流式调用 LLM Gateway 文本模型步的输入。
type ModelStepInput struct {
	UserID         string
	RunID          string
	ConversationID string
	ProjectID      string
	Step           int
	Attempt        int
	IdempotencyKey string
	// ClientTaskID 可选：视频分析等内部模型步需要按批次提供稳定且唯一的任务标识，留空沿用 Run/Step/Attempt。
	ClientTaskID           string
	AgentTurnID            string
	MaxCredits             float64
	MaxCreditsMicrocredits int64
	Model                  ResolvedModelInfo
	ThinkingLevel          string
	BoostOutputBudget      bool
	SystemPrompt           string
	Messages               []map[string]any
	Tools                  []map[string]any
	ToolChoice             any
	ResponseFormat         map[string]any
	Metadata               map[string]any
}

type ModelStepResult struct {
	Text          string
	Reasoning     string
	ToolCalls     []BridgeToolCall
	ResponseItems []map[string]any
	Usage         map[string]any
	TaskID        string
	TaskFacts     map[string]any
	Billing       map[string]any
	ErrorCode     string
	Error         string
	Retryable     bool
	// 以下为本次实际执行的不可变事实；InputTokens 为 nil 表示供应商未报告（真实零为指向 0 的指针）。
	InputTokens     *int64
	ContextWindow   int
	MaxOutputTokens int
	Wire            string
}

type CanvasProjectSnapshot struct {
	ID          string
	Title       string
	Revision    int64
	Nodes       []map[string]any
	Connections []map[string]any
	AgentConfig map[string]any
	Raw         map[string]any
}

type CanvasApplyResult struct {
	Revision   int64
	MutationID string
}

// CanvasSemanticSnapshotResult 承载写画布后的版本、前后语义哈希与可撤销语义前像。
type CanvasSemanticSnapshotResult struct {
	Revision              int64
	MutationID            string
	Replayed              bool
	BeforeSnapshotHash    string
	AfterSnapshotHash     string
	BeforeSemanticJSON    string
	BeforeSemanticOmitted bool
}

// CanvasSemanticUndoResult 是画布单步语义撤销成功后的返回投影。
type CanvasSemanticUndoResult struct {
	Revision            int64
	CurrentSnapshotHash string
	CreatedAt           string
	UpdatedAt           string
}

// SkillCatalogEntry 是建 Run 时冻结的可用技能轻量元数据快照（不含正文，按需由 read_skill_file 渐进披露）。
type SkillCatalogEntry struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Source      string   `json:"source"`
	Description string   `json:"description,omitempty"`
	UpdatedAt   string   `json:"updatedAt,omitempty"`
	FilePaths   []string `json:"filePaths,omitempty"`
}

type RuntimePolicyInfo struct {
	AgentStepMaxOutputTokens int64
	AgentStepTimeoutSeconds  int
	AgentHistoryMB           int64
}

type MediaRefInfo struct {
	StorageKey string
	URL        string
	MimeType   string
	Role       string
}

type MediaPrice struct {
	Amount                 int64     `json:"amountMicrocredits"` // 报价预计金额（展示口径）
	ReservedAmount         int64     `json:"reservedAmountMicrocredits,omitempty"`
	AuthorizedHoldLimit    int64     `json:"authorizedHoldLimitMicrocredits,omitempty"`
	ChargeLimit            int64     `json:"chargeLimitMicrocredits,omitempty"`
	BillingMode            string    `json:"billingMode,omitempty"`
	Free                   bool      `json:"free,omitempty"`
	Quantity               int64     `json:"quantity,omitempty"`
	BusinessQuantity       int64     `json:"businessQuantity,omitempty"`
	ExpiresAt              time.Time `json:"expiresAt,omitzero"`
	Tier                   string    `json:"tier"`
	Version                int64     `json:"version"`
	Channel                string    `json:"channel"`
	Model                  string    `json:"model"`
	PricePolicy            string    `json:"pricePolicy,omitempty"`
	LogicalModelID         string    `json:"logicalModelId,omitempty"`
	LogicalModelRevisionID string    `json:"logicalModelRevisionId,omitempty"`
}

// IsFree 表示当前站点/模型处于免积分模式，0 积分冻结与扣费为合法业务状态。
func (p MediaPrice) IsFree() bool {
	return p.Free || strings.EqualFold(strings.TrimSpace(p.BillingMode), "free")
}

// Normalize 为内部构造缺省的新金额口径字段补全同一报价语义；显式冻结上限不会被抬高。
func (p MediaPrice) Normalize() MediaPrice {
	if p.IsFree() {
		p.Free = true
		return p
	}
	if p.ReservedAmount <= 0 {
		p.ReservedAmount = p.Amount
	}
	if p.ChargeLimit <= 0 {
		p.ChargeLimit = p.Amount
	}
	if p.AuthorizedHoldLimit <= 0 {
		p.AuthorizedHoldLimit = max(p.ReservedAmount, p.ChargeLimit)
	}
	return p
}

// TurnUsage 是同一账号同一 Agent 轮次已占用的可信用量（服务端统计，不接受外部参数覆盖）。
type TurnUsage struct {
	HeldCreditsMicrocredits int64
	MediaTasks              int
	VideoSeconds            int
}

// TurnUsagePort 读取轮次可信用量，供媒体授权决策计算剩余额度与累计限额。
type TurnUsagePort interface {
	TurnUsage(ctx context.Context, userID, agentTurnID string) (TurnUsage, error)
}

// MediaAnalyzeRequest 是视频分析用例的输入；轮次预算与 Run 身份仅由服务端注入，
// 不来自工具参数。每次模型批调用使用该 Run/Call 身份生成稳定幂等键，重启或并发重放不重复建单。
type MediaAnalyzeRequest struct {
	UserID         string
	ProjectID      string
	RunID          string
	ConversationID string
	CallID         string
	NodeID         string
	Question       string
	Selection      ModelSelection
	Detailed       bool
	StartMs        int
	EndMs          int
	AgentTurnID    string
	MaxCredits     float64
}

// VideoAnalysisSource 是画布视频节点的来源描述；storageKey 优先，实际解析、归属校验与读取由 canvas 端口负责。
type VideoAnalysisSource struct {
	StorageKey string
	URL        string
}

// VideoAnalysisSession 是单次视频分析会话的公开标识与探测时长。
type VideoAnalysisSession struct {
	ID         string
	DurationMs int64
}

// VideoFrameWindow 是取帧窗口请求（与 canvas 视频会话契约一致，时间单位毫秒/微秒）。
type VideoFrameWindow struct {
	StartMs         int64  `json:"startMs"`
	EndMs           int64  `json:"endMs"`
	Original        bool   `json:"original"`
	Detailed        bool   `json:"detailed"`
	PreviousFrameUs *int64 `json:"previousFrameUs"`
}

// VideoFrame 是服务端实际解码得到的一帧与内容摘要。
type VideoFrame struct {
	TimestampMs int64  `json:"timestampMs"`
	JPEG        []byte `json:"jpeg"`
	Digest      string `json:"digest"`
}

// VideoFrameBatch 是单次取帧结果与继续游标。
type VideoFrameBatch struct {
	Frames      []VideoFrame `json:"frames"`
	NextMs      *int64       `json:"nextMs"`
	LastFrameUs *int64       `json:"lastFrameUs"`
}

// VideoAnalysisPort 是 Agent 视频分析依赖的 canvas 会话/来源解析/取帧/释放端口；纯取帧不创建模型任务。
type VideoAnalysisPort interface {
	Start(ctx context.Context, userID string, source VideoAnalysisSource) (VideoAnalysisSession, error)
	Frames(ctx context.Context, userID, sessionID string, window VideoFrameWindow) (VideoFrameBatch, error)
	End(userID, sessionID string)
}

type MediaTaskRequest struct {
	AfterCommit func() `json:"-"`
	// Consume 只在任务事务内由装配器传入当前工作单元，不可序列化或由外部请求提供。
	Consume            func(any) error `json:"-"`
	Price              *MediaPrice
	UserID             string
	RunID              string
	ProjectID          string
	NodeID             string
	TaskType           string
	Operation          string
	Mode               string
	Prompt             string
	Selection          ModelSelection
	Options            map[string]any
	ReferenceImages    []MediaRefInfo
	ReferenceVideos    []MediaRefInfo
	ReferenceAudios    []MediaRefInfo
	IdempotencyKey     string
	ClientTaskID       string
	SourceID           string
	AgentTurnID        string
	MaxCredits         float64
	MaxGenerationTasks int
	MaxVideoSeconds    int
	VideoSeconds       int
}

type MediaTaskResult struct {
	TaskID          string
	Status          string
	Stage           string
	Progress        int
	CanRecoverMedia bool
	Result          map[string]any
	Text            string
	ErrorCode       string
	Error           string
	TaskFacts       map[string]any
	Billing         map[string]any
}

// CatalogPort 提供渠道目录、逻辑模型解析与媒体能力预检。
type CatalogPort interface {
	ResolveTextModel(ctx context.Context, userID string, selection ModelSelection, excludeRouteIDs []string) (ResolvedModelInfo, error)
	ListTextModels(ctx context.Context, userID string) ([]ResolvedModelInfo, error)
	ListMediaModels(ctx context.Context, userID, mode, query, videoOperation string, referenceNodeIDs []string) ([]map[string]any, error)
	PreflightMedia(ctx context.Context, userID string, input map[string]any) (map[string]any, error)
	GenerationConfig(ctx context.Context, userID string, selection ModelSelection) (map[string]any, error)
}

// ModelStepPort 同步流式执行一次 canonical 文本模型步，通过内存 onDelta 回调零延迟回传文本/思考增量。
type ModelStepPort interface {
	ExecuteTextStep(ctx context.Context, input ModelStepInput, onDelta func(kind, delta string)) (ModelStepResult, error)
}

// CanvasPort 只暴露 Agent 工具需要的画布读/写能力。
// CanvasUnitPort 仅供涉及付费授权的原子占用，不影响普通画布能力。
type CanvasUnitPort interface {
	NotifyCommitted(context.Context, string, string)
	ApplyInUnit(context.Context, any, string, string, string, int64, []map[string]any) error
}

// CanvasRunGuardPort 是可选端口：在创建 Run 的事务内按画布写锁顺序校验画布仍存在，
// 与删除画布等高影响操作共享同一 owner→canvas 锁，避免 Agent 启动与删除竞态。
type CanvasRunGuardPort interface {
	LockRunStart(ctx context.Context, unit any, userID, projectID string) error
}

type CanvasPort interface {
	GetProject(ctx context.Context, userID, projectID string) (CanvasProjectSnapshot, error)
	ApplyOperations(ctx context.Context, userID, projectID, mutationID string, baseRevision int64, operations []map[string]any) (CanvasApplyResult, error)
	ApplyOperationsWithSnapshot(ctx context.Context, userID, projectID, mutationID string, baseRevision int64, operations []map[string]any) (CanvasSemanticSnapshotResult, error)
	UndoSemanticSnapshot(ctx context.Context, userID, projectID, expectedHash, beforeHash, beforeSemanticJSON string, checkBusyTx func(unit any) error) (CanvasSemanticUndoResult, error)
	RenameProject(ctx context.Context, userID, projectID, title string) error
}

// CanvasAccessPort 是可选端口：只校验用户仍拥有该画布，不装载画布正文。
// 周期性状态查询（审批列表等）优先使用它，未实现时回退到 GetProject。
type CanvasAccessPort interface {
	CheckProjectAccess(ctx context.Context, userID, projectID string) error
}

// SkillPort 提供建 Run 冻结可用技能目录与按需读取 SKILL.md / 附属文件能力。
type SkillPort interface {
	ListAvailableSkills(ctx context.Context, userID string) ([]SkillCatalogEntry, error)
	ReadSkillFile(ctx context.Context, userID, skillID, filePath string) (string, error)
}

// RuntimePolicyPort 读取 Agent 步骤超时/输出上限/历史预算策略。
type RuntimePolicyPort interface {
	ReadRuntimePolicy(ctx context.Context) (RuntimePolicyInfo, error)
}

// UserGuardPort 校验账号是否仍可用于 Agent 副作用（存在且未停用）。
// 查询失败必须显式返回错误，不得当作仍活跃或已停用。
type UserGuardPort interface {
	IsUserActive(ctx context.Context, userID string) (bool, error)
}

// ToolPolicy 是平台级服务端工具开关策略。
type ToolPolicy struct {
	Revision      int64    `json:"revision"`
	DisabledTools []string `json:"disabledTools"`
}

// ToolPolicyPort 读取与保存平台级服务端工具开关策略。
type ToolPolicyPort interface {
	ReadToolPolicy(ctx context.Context) (ToolPolicy, error)
	SaveToolPolicy(ctx context.Context, actorID string, expectedRevision int64, disabledTools []string) (ToolPolicy, error)
}

// ActiveTaskBudgetPort 是可选端口：返回用户当前在途媒体任务数与系统并发上限，供批量并发媒体流控使用。
type ActiveTaskBudgetPort interface {
	ActiveTaskCount(ctx context.Context, userID string) (int64, error)
	ActiveTaskLimit(ctx context.Context) (int, error)
}

// MediaTaskPort 创建/查询媒体生成任务；任务提交事务内消费单次授权，运行中任务继续由恢复与任务同步观察。
type MediaTaskPort interface {
	QuoteMedia(context.Context, MediaTaskRequest) (MediaPrice, error)
	AgentMediaTaskID(ctx context.Context, userID, projectID, nodeID, attemptID string) (string, error)
	CreateAndWaitTask(ctx context.Context, req MediaTaskRequest, onTaskCreated func(taskID string)) (MediaTaskResult, error)
	GetTask(ctx context.Context, userID, taskID string) (MediaTaskResult, error)
}

// MediaAssetRequest 是 Agent 写回画布媒体节点前幂等登记至用户素材库所需的最小媒体事实。
type MediaAssetRequest struct {
	UserID     string
	Kind       string
	Title      string
	StorageKey string
	ContentURL string
	MimeType   string
	Bytes      int64
	Width      int
	Height     int
	DurationMs int64
	TaskID     string
}

// MediaAssetPort 在 Agent 媒体终态写回画布前幂等登记用户素材，返回权威 assetId，避免画布保存被素材库对齐守卫拒绝。
type MediaAssetPort interface {
	EnsureGeneratedMediaAsset(ctx context.Context, req MediaAssetRequest) (string, error)
}

// ResourceMeta 是账号媒体资源的最小元数据投影，供 KindPrepare 准备类工具校验归属、尺寸与大小。
type ResourceMeta struct {
	ID         string `json:"id"`
	StorageKey string `json:"storageKey"`
	URL        string `json:"url,omitempty"`
	MimeType   string `json:"mimeType"`
	Bytes      int64  `json:"bytes"`
	Width      int    `json:"width"`
	Height     int    `json:"height"`
	Status     string `json:"status"`
}

// ImagePreparePort 提供 KindPrepare 准备类工具所需的账号资源核验与临时标注 PNG 持久化上传能力。
type ImagePreparePort interface {
	InspectResource(ctx context.Context, userID, resourceID string) (ResourceMeta, error)
	UploadAnnotationPNG(ctx context.Context, userID, fileName string, data []byte, width, height int, idempotencyKey string) (ResourceMeta, error)
}

// StagedImageInspection 记录一次 canvas_inspect_image 准备交付给模型的画布图片引用（只存资源引用，绝不存 base64）。
type StagedImageInspection struct {
	CallID     string         `json:"callId"`
	NodeID     string         `json:"nodeId"`
	Title      string         `json:"title,omitempty"`
	Purpose    string         `json:"purpose,omitempty"`
	StorageKey string         `json:"storageKey,omitempty"`
	ImageURL   string         `json:"imageUrl"`
	MimeType   string         `json:"mimeType,omitempty"`
	Width      int            `json:"width,omitempty"`
	Height     int            `json:"height,omitempty"`
	Bytes      int64          `json:"bytes,omitempty"`
	Receipt    map[string]any `json:"receipt,omitempty"`
}

// ImageInspectRequest 是 canvas_inspect_image 用例输入（预算/模型能力与快照由服务端上下文注入）。
type ImageInspectRequest struct {
	UserID            string
	ProjectID         string
	RunID             string
	CallID            string
	NodeIDs           []string
	Purpose           string
	Refresh           bool
	Model             ResolvedModelInfo
	Snapshot          *CanvasProjectSnapshot
	PendingCount      int
	AlreadyUsedCalls  int
	AlreadyNodeCounts map[string]int
}

// ImageTextDetectRequest 是 image_text_detect 用例输入。
type ImageTextDetectRequest struct {
	UserID    string
	ProjectID string
	NodeID    string
	Snapshot  *CanvasProjectSnapshot
}

// ImageAnnotationPoint 是归一化（0..1）图片标注点。
type ImageAnnotationPoint struct {
	Label string  `json:"label"`
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
}

// ImageAnnotationRenderRequest 是 image_annotation_render 用例输入。
type ImageAnnotationRenderRequest struct {
	UserID      string
	ProjectID   string
	RunID       string
	CallID      string
	NodeID      string
	Annotations []ImageAnnotationPoint
	Snapshot    *CanvasProjectSnapshot
}

// KnowledgeSourceSummary 是当前用户可见私有知识库的窄目录投影，供系统提示词懒加载索引使用。
type KnowledgeSourceSummary struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Domain     string `json:"domain"`
	EntryCount int64  `json:"entryCount"`
}

// KnowledgeSearchRequest 是 knowledge_search 工具透传给底层知识库端口的查询输入（Presets 支持多场景并集软加权）。
type KnowledgeSearchRequest struct {
	UserID             string
	Query              string
	Domain             string
	Category           string
	Platform           string
	Presets            []string
	AutoSystem         bool
	PinnedSourceIDs    []string
	MentionedSourceIDs []string
	ExplicitSourceIDs  []string
	Limit              int
}

// KnowledgeSearchHit 是裁剪后的模型可读知识命中项。
type KnowledgeSearchHit struct {
	ID              string   `json:"id"`
	SourceID        string   `json:"sourceId"`
	SourceName      string   `json:"sourceName"`
	Scope           string   `json:"scope"`
	KnowledgeDomain string   `json:"knowledgeDomain,omitempty"`
	DomainLabel     string   `json:"domainLabel"`
	EntryType       string   `json:"entryType"`
	Title           string   `json:"title"`
	Guidance        string   `json:"guidance"`
	Summary         string   `json:"summary"`
	Category        string   `json:"category,omitempty"`
	Platforms       []string `json:"platforms,omitempty"`
	TrustLevel      string   `json:"trustLevel"`
}

// KnowledgeEvidenceItem 是前端对话引用轻轨渲染用的精简溯源结构。
type KnowledgeEvidenceItem struct {
	ID              string `json:"id"`
	Title           string `json:"title"`
	Scope           string `json:"scope"`
	SourceName      string `json:"sourceName"`
	KnowledgeDomain string `json:"knowledgeDomain,omitempty"`
	DomainLabel     string `json:"domainLabel"`
	EntryType       string `json:"entryType"`
	Summary         string `json:"summary"`
	TrustLevel      string `json:"trustLevel"`
}

// KnowledgeSearchResult 是 knowledge_search 端口统一返回值。
type KnowledgeSearchResult struct {
	Hits     []KnowledgeSearchHit    `json:"hits"`
	Evidence []KnowledgeEvidenceItem `json:"evidence"`
	Total    int                     `json:"total"`
}

// KnowledgePort 抽象外部知识库模块能力，保持 agent 模块零业务模块依赖。
type KnowledgePort interface {
	HasActiveSystemKnowledge(ctx context.Context) (bool, error)
	ListUserKnowledgeSources(ctx context.Context, userID string) ([]KnowledgeSourceSummary, error)
	SearchKnowledge(ctx context.Context, req KnowledgeSearchRequest) (KnowledgeSearchResult, error)
}

// LocalBridgeJobInput 是云端 Agent 预览或派发本地设备受控任务的输入契约。
type LocalBridgeJobInput struct {
	OperationID      string         `json:"operationId,omitempty"`
	DeviceID         string         `json:"deviceId"`
	ProjectID        string         `json:"projectId,omitempty"`
	CanvasID         string         `json:"canvasId,omitempty"`
	AgentRunID       string         `json:"agentRunId,omitempty"`
	Command          string         `json:"command"`
	TimeoutSec       int            `json:"timeoutSec,omitempty"`
	Summary          string         `json:"summary,omitempty"`
	Arguments        map[string]any `json:"arguments,omitempty"`
	InputArtifactIDs []string       `json:"inputArtifactIds,omitempty"`
	OutputFilename   string         `json:"outputFilename,omitempty"`
}

// LocalBridgePreviewItem 是本地设备操作审批卡片的单条可读明细。
type LocalBridgePreviewItem struct {
	Operation string   `json:"operation"`
	Summary   string   `json:"summary"`
	Details   []string `json:"details,omitempty"`
}

// LocalBridgeJobPreview 是本地任务派发前生成的审批预览摘要与规范化命令指纹。
type LocalBridgeJobPreview struct {
	Kind        string                   `json:"kind"`
	Title       string                   `json:"title"`
	Description string                   `json:"description"`
	CallHash    string                   `json:"callHash,omitempty"`
	Items       []LocalBridgePreviewItem `json:"items,omitempty"`
}

// LocalBridgePort 抽象本地连接（mfn-bridge）模块能力，通过 bootstrap/agentadapters 正交注入以保持 agent 零业务模块依赖。
type LocalBridgePort interface {
	HasActiveDevices(ctx context.Context, userID string) (bool, error)
	ListDevices(ctx context.Context, userID string) (any, error)
	ListCapabilities(ctx context.Context, userID, deviceID, serverAlias, toolName string) (any, error)
	PreviewJob(ctx context.Context, userID string, req LocalBridgeJobInput) (LocalBridgeJobPreview, error)
	SubmitJob(ctx context.Context, userID string, req LocalBridgeJobInput) (any, error)
	GetJob(ctx context.Context, userID, jobID string, waitSec int) (any, error)
	CancelJob(ctx context.Context, userID, jobID, reason string) (any, error)
}
