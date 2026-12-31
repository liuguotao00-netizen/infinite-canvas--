// Package protocol 定义 mfn-bridge 云端与设备端冻结的双向控制协议、能力快照契约及签名原语。
// 本包属于 L1 基础原语层，零外部业务包依赖。
package protocol

import (
	"encoding/json"
	"slices"
	"strings"
	"time"
)

const (
	ControlProtocolVersion    = "mfn.bridge.control/v1"
	CapabilityProtocolVersion = "mfn.bridge.capability/v1"

	DefaultHeartbeatInterval = 15 * time.Second
	SuspectAfter             = 45 * time.Second
	OfflineAfter             = 90 * time.Second
	MaxStartPermitWindow     = 30 * time.Second
	ElevationWaitTimeout     = 5 * time.Minute
	PairingSessionTTL        = 10 * time.Minute
	AccessTokenTTL           = 24 * time.Hour
	RefreshTokenTTL          = 30 * 24 * time.Hour
	MaxControlFrameBytes     = 256 << 10
	MaxJobPayloadBytes       = 48 << 10
	MaxOutputTailBytes       = 8 << 10
	MaxCapabilityJSONBytes   = 128 << 10
	MaxArtifactBytes         = 256 << 20
	ArtifactTokenTTL         = 15 * time.Minute
	SessionGrantMaxTTL       = 24 * time.Hour
)

// WSS 反向通道双向控制帧类型（与服务端 bridge/dto/protocol.go 严格对齐）。
const (
	MsgServerHello          = "server.hello"
	MsgDeviceHeartbeat      = "device.heartbeat"
	MsgCapabilitiesSnapshot = "capabilities.snapshot"
	MsgJobOffer             = "job.offer"
	MsgJobPrepared          = "job.prepared"
	MsgJobElevationRequired = "job.elevation_required"
	MsgJobRejected          = "job.rejected"
	MsgJobStartPermit       = "job.start_permit"
	MsgJobStarted           = "job.started"
	MsgJobProgress          = "job.progress"
	MsgJobCancel            = "job.cancel"
	MsgJobReceipt           = "job.receipt"
	MsgReceiptCommitted     = "receipt.committed"
	MsgReconcileSnapshot    = "reconcile.snapshot"
	MsgDeviceRevoke         = "device.revoke"
)

// 设备状态与连接可达性常量。
const (
	DeviceStatusActive  = "active"
	DeviceStatusPaused  = "paused"
	DeviceStatusRevoked = "revoked"

	ConnOnline  = "online"
	ConnSuspect = "suspect"
	ConnOffline = "offline"
)

// 任务与执行尝试四维正交状态常量。
const (
	PhaseQueued                 = "queued"
	PhaseOffered                = "offered"
	PhasePrepared               = "prepared"
	PhaseAwaitingLocalElevation = "awaiting_local_elevation"
	PhaseStartAuthorized        = "start_authorized"
	PhaseStarting               = "starting"
	PhaseSubmitted              = "submitted"
	PhaseRunning                = "running"
	PhaseSucceeded              = "succeeded"
	PhaseFailed                 = "failed"
	PhaseCancelled              = "cancelled"
	PhaseRejected               = "rejected"

	ReconcileObserved        = "observed"
	ReconcileStale           = "stale"
	ReconcileReconciling     = "reconciling"
	ReconcileOutcomeUnknown  = "outcome_unknown"
	ReconcileHumanReconciled = "human_reconciled"

	CancelNotRequested = "not_requested"
	CancelRequested    = "requested"
	CancelConfirmed    = "confirmed"
	CancelNotSupported = "not_supported"
	CancelTooLate      = "too_late"

	EffectNoneProven = "none_proven"
	EffectPossible   = "possible"
	EffectConfirmed  = "confirmed"
	EffectPartial    = "partial"
)

// 8 类受控本地执行器命令白名单（聚焦 5 大创作能力与基础探测/本地 MCP 宿主，已彻底移除远程 Shell）。
const (
	CmdProbeSystem         = "probe.system"
	CmdMCPListTools        = "mcp.list_tools"
	CmdMCPCallTool         = "mcp.call_tool"
	CmdJianyingCreateDraft = "jianying.create_draft"
	CmdRAGSearch           = "rag.search"
	CmdRAGIngest           = "rag.ingest"
	CmdComfyUIRun          = "comfyui.run_workflow"
	CmdMediaInspect        = "media.inspect"

	RecoveryOpaque   = "opaque_side_effect"
	RecoveryReadOnly = "isolated_recomputable"
	LocalityLocal    = "local_compute"
	LocalityUnknown  = "unknown"
)

// 设备能力角色标签。
const (
	RoleCompute = "compute"
	RoleRAG     = "rag"
	RoleEditor  = "editor"
	RoleGeneral = "general"
)

// 越界提权与拒绝的机器可读原因码。
const (
	ReasonToolNotWhitelisted    = "tool_not_whitelisted"
	ReasonMCPRevisionChanged    = "mcp_revision_changed"
	ReasonTimeoutExceeded       = "timeout_exceeded"
	ReasonGrantExpired          = "grant_expired"
	ReasonGrantRevisionMismatch = "grant_revision_mismatch"
	ReasonDeniedByLocalPolicy   = "denied_by_local_policy"
	ReasonElevationTimeout      = "elevation_timeout"
	ReasonDeviceRevoked         = "device_revoked"
	ReasonDevicePaused          = "device_paused"
	ReasonDeviceOffline         = "device_offline"
	ReasonCapabilityMismatch    = "capability_mismatch"
	ReasonInvalidPayload        = "invalid_payload"
	ReasonAdapterDisabled       = "adapter_disabled"
	ReasonDeviceAtCapacity      = "device_at_capacity"
	ReasonArtifactError         = "artifact_error"
)

// ValidCanvasNodeTypes 是本项目全部 13 类一等画布节点类型（对齐 internal/shared/canvascap/builtin.go）。
var ValidCanvasNodeTypes = []string{
	"image",
	"panorama",
	"text",
	"config",
	"video",
	"audio",
	"colorgrade",
	"media-conversion",
	"director",
	"group",
	"note",
	"character",
	"product",
}

// IsValidCanvasNodeType 校验节点类型是否属于平台 13 类一等画布节点。
func IsValidCanvasNodeType(nodeType string) bool {
	return slices.Contains(ValidCanvasNodeTypes, strings.TrimSpace(nodeType))
}

type Envelope struct {
	Protocol        string          `json:"protocol"`
	ConnectionEpoch int64           `json:"connectionEpoch,omitempty"`
	Sequence        int64           `json:"sequence,omitempty"`
	MessageID       string          `json:"messageId"`
	Type            string          `json:"type"`
	Payload         json.RawMessage `json:"payload"`
	IssuedAt        time.Time       `json:"issuedAt"`
	ExpiresAt       *time.Time      `json:"expiresAt,omitempty"`
}

type ServerHelloPayload struct {
	DeviceID          string `json:"deviceId"`
	ConnectionEpoch   int64  `json:"connectionEpoch"`
	HeartbeatInterval int    `json:"heartbeatInterval"`
	Protocol          string `json:"protocol"`
}

// MCPServerGrantSummary 描述本机信任配置中单个本地 MCP 服务的白名单摘要（零物理路径与密钥）。
type MCPServerGrantSummary struct {
	ServerID     string   `json:"serverId"`
	Alias        string   `json:"alias"`
	Revision     int64    `json:"revision"`
	AllowedTools []string `json:"allowedTools,omitempty"`
}

type MCPToolSummary struct {
	Name         string         `json:"name"`
	Description  string         `json:"description,omitempty"`
	InputSchema  map[string]any `json:"inputSchema,omitempty"`
	Whitelisted  bool           `json:"whitelisted"`
	ReadOnlyHint bool           `json:"readOnlyHint,omitempty"`
}

type MCPServerSnapshot struct {
	ServerID string           `json:"serverId"`
	Alias    string           `json:"alias"`
	Revision int64            `json:"revision"`
	Status   string           `json:"status"`
	Tools    []MCPToolSummary `json:"tools,omitempty"`
}

type ProbeSummary struct {
	OS                     string            `json:"os"`
	Arch                   string            `json:"arch"`
	NumCPU                 int               `json:"numCpu,omitempty"`
	MemoryMB               int64             `json:"memoryMb,omitempty"`
	FreeDiskBytes          int64             `json:"freeDiskBytes,omitempty"`
	FreeDiskMB             int64             `json:"freeDiskMb,omitempty"`
	GPUName                string            `json:"gpuName,omitempty"`
	GPUVRAMMB              int64             `json:"gpuVramMb,omitempty"`
	JianyingDraftsDetected bool              `json:"jianyingDraftsDetected,omitempty"`
	JianyingDraftsCount    int               `json:"jianyingDraftsCount,omitempty"`
	Adapters               []string          `json:"adapters,omitempty"`
	DetectedTools          map[string]string `json:"detectedTools,omitempty"`
	KeystoreStatus         string            `json:"keystoreStatus,omitempty"`
}

type ArtifactRef struct {
	ArtifactID  string `json:"artifactId"`
	Filename    string `json:"filename"`
	MimeType    string `json:"mimeType,omitempty"`
	SizeBytes   int64  `json:"sizeBytes,omitempty"`
	SHA256      string `json:"sha256,omitempty"`
	DownloadURL string `json:"downloadUrl,omitempty"`
	UploadURL   string `json:"uploadUrl,omitempty"`
	ResourceID  string `json:"resourceId,omitempty"`
}

// TrustProfileSummary 仅上报授权修订号与本地 MCP 工具白名单摘要。
type TrustProfileSummary struct {
	GrantRevision int64                   `json:"grantRevision"`
	MCPServers    []MCPServerGrantSummary `json:"mcpServers,omitempty"`
}

type CapabilitySnapshot struct {
	Protocol       string              `json:"protocol"`
	GrantRevision  int64               `json:"grantRevision"`
	ManifestDigest string              `json:"manifestDigest"`
	Probe          ProbeSummary        `json:"probe"`
	TrustProfile   TrustProfileSummary `json:"trustProfile"`
	MCPServers     []MCPServerSnapshot `json:"mcpServers,omitempty"`
	ObservedAt     time.Time           `json:"observedAt"`
}

type JobOfferPayload struct {
	JobID              string          `json:"jobId"`
	AttemptID          string          `json:"attemptId"`
	OperationID        string          `json:"operationId"`
	AttemptGeneration  int             `json:"attemptGeneration"`
	Command            string          `json:"command"`
	CapabilityRevision int64           `json:"capabilityRevision"`
	GrantRevision      int64           `json:"grantRevision"`
	CallHash           string          `json:"callHash"`
	TimeoutSec         int             `json:"timeoutSec"`
	RecoveryClass      string          `json:"recoveryClass"`
	Arguments          json.RawMessage `json:"arguments"`
	InputArtifacts     []ArtifactRef   `json:"inputArtifacts,omitempty"`
	UploadTargets      []ArtifactRef   `json:"uploadTargets,omitempty"`
}

type JobPreparedPayload struct {
	JobID         string `json:"jobId"`
	AttemptID     string `json:"attemptId"`
	PreparedNonce string `json:"preparedNonce"`
	GrantRevision int64  `json:"grantRevision"`
	BootID        string `json:"bootId"`
	DaemonID      string `json:"daemonId"`
}

type JobElevationRequiredPayload struct {
	JobID         string `json:"jobId"`
	AttemptID     string `json:"attemptId"`
	Reason        string `json:"reason"`
	Detail        string `json:"detail"`
	GrantRevision int64  `json:"grantRevision"`
	ExpiresInSec  int    `json:"expiresInSec"`
}

type JobRejectedPayload struct {
	JobID     string `json:"jobId"`
	AttemptID string `json:"attemptId"`
	Reason    string `json:"reason"`
	Detail    string `json:"detail"`
}

type JobStartPermitPayload struct {
	JobID         string    `json:"jobId"`
	AttemptID     string    `json:"attemptId"`
	PermitID      string    `json:"permitId"`
	PreparedNonce string    `json:"preparedNonce"`
	CallHash      string    `json:"callHash"`
	GrantRevision int64     `json:"grantRevision"`
	StartNotAfter time.Time `json:"startNotAfter"`
	TimeoutSec    int       `json:"timeoutSec"`
}

type JobStartedPayload struct {
	JobID       string    `json:"jobId"`
	AttemptID   string    `json:"attemptId"`
	PermitID    string    `json:"permitId"`
	ExternalRef string    `json:"externalRef,omitempty"`
	StartedAt   time.Time `json:"startedAt"`
}

type JobProgressPayload struct {
	JobID       string `json:"jobId"`
	AttemptID   string `json:"attemptId"`
	OutputTail  string `json:"outputTail,omitempty"`
	Truncated   bool   `json:"truncated,omitempty"`
	Stage       string `json:"stage,omitempty"`
	ProgressPct int    `json:"progressPct,omitempty"`
	Message     string `json:"message,omitempty"`
}

type JobCancelPayload struct {
	JobID     string `json:"jobId"`
	AttemptID string `json:"attemptId"`
	Reason    string `json:"reason,omitempty"`
}

type JobReceiptPayload struct {
	JobID         string          `json:"jobId"`
	AttemptID     string          `json:"attemptId"`
	CallHash      string          `json:"callHash"`
	Outcome       string          `json:"outcome"`
	EffectState   string          `json:"effectState"`
	CancelStatus  string          `json:"cancelStatus"`
	ExitCode      *int            `json:"exitCode,omitempty"`
	OutputTail    string          `json:"outputTail,omitempty"`
	Truncated     bool            `json:"truncated,omitempty"`
	ResultJSON    json.RawMessage `json:"resultJson,omitempty"`
	ErrorReason   string          `json:"errorReason,omitempty"`
	ErrorMessage  string          `json:"errorMessage,omitempty"`
	ExternalRef   string          `json:"externalRef,omitempty"`
	ReceiptDigest string          `json:"receiptDigest"`
	Artifacts     []ArtifactRef   `json:"artifacts,omitempty"`
	UntrustedData bool            `json:"untrustedData"`
	FinishedAt    time.Time       `json:"finishedAt"`
}

type ReceiptCommittedPayload struct {
	JobID         string `json:"jobId"`
	AttemptID     string `json:"attemptId"`
	ReceiptDigest string `json:"receiptDigest"`
}

type ReconcileAttemptSummary struct {
	JobID          string `json:"jobId"`
	AttemptID      string `json:"attemptId"`
	ExecutionPhase string `json:"executionPhase"`
	ReceiptDigest  string `json:"receiptDigest,omitempty"`
	ExternalRef    string `json:"externalRef,omitempty"`
}

type ReconcileSnapshotPayload struct {
	BootID      string                    `json:"bootId"`
	DaemonID    string                    `json:"daemonId"`
	LastCursor  int64                     `json:"lastCursor"`
	Attempts    []ReconcileAttemptSummary `json:"attempts"`
	RequestedAt time.Time                 `json:"requestedAt"`
}
