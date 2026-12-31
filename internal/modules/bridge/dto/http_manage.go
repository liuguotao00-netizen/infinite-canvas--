package dto

import (
	"encoding/json"
	"time"
)

// DeviceAuthRequest 是客户端发起浏览器 OAuth 授权会话的请求契约（支持可选纯 IP Loopback 回调）。
type DeviceAuthRequest struct {
	DeviceInstanceID string `json:"deviceInstanceId"`
	DeviceName       string `json:"deviceName"`
	Platform         string `json:"platform"`
	Arch             string `json:"arch"`
	ClientVersion    string `json:"clientVersion"`
	PublicKey        string `json:"publicKey"`
	ServerInstance   string `json:"serverInstance,omitempty"`
	CallbackURL      string `json:"callbackUrl,omitempty"`
	CallbackState    string `json:"callbackState,omitempty"`
}

// DeviceAuthResponse 返回短时效 deviceCode、独立授权确认页链接 authorizeUrl 与 Ed25519 指纹。
type DeviceAuthResponse struct {
	DeviceCode    string `json:"deviceCode"`
	AuthorizeURL  string `json:"authorizeUrl"`
	ExpiresIn     int    `json:"expiresIn"`
	Interval      int    `json:"interval"`
	KeyThumbprint string `json:"keyThumbprint"`
}

// PairingPreview 是独立授权确认页展示与决议回执 DTO（彻底移除 8 位手动配对码）。
type PairingPreview struct {
	DeviceName          string    `json:"deviceName"`
	Platform            string    `json:"platform"`
	Arch                string    `json:"arch"`
	ClientVersion       string    `json:"clientVersion"`
	KeyThumbprint       string    `json:"keyThumbprint"`
	ServerInstance      string    `json:"serverInstance"`
	Status              string    `json:"status"`
	HasCallback         bool      `json:"hasCallback"`
	CallbackRedirectURL string    `json:"callbackRedirectUrl,omitempty"`
	ExpiresAt           time.Time `json:"expiresAt"`
}

// PairingDecisionRequest 是 Web 用户在独立授权页批准或拒绝设备绑定的请求体。
type PairingDecisionRequest struct {
	Token    string `json:"token"`
	Decision string `json:"decision"`
}

// TokenExchangeRequest 是客户端兑换访问令牌的 Ed25519 挑战请求（Loopback 回调时附带一次性 authCode）。
type TokenExchangeRequest struct {
	DeviceCode string `json:"deviceCode"`
	AuthCode   string `json:"authCode,omitempty"`
	PublicKey  string `json:"publicKey"`
	Timestamp  int64  `json:"timestamp"`
	Signature  string `json:"signature"`
}

// TokenRefreshRequest 是客户端使用 RefreshToken + Ed25519 签名轮换令牌的请求。
type TokenRefreshRequest struct {
	DeviceID     string `json:"deviceId"`
	RefreshToken string `json:"refreshToken"`
	Timestamp    int64  `json:"timestamp"`
	Signature    string `json:"signature"`
}

// TokenResponse 是配对兑换或令牌刷新响应。
type TokenResponse struct {
	Status          string `json:"status"`
	DeviceID        string `json:"deviceId,omitempty"`
	DeviceName      string `json:"deviceName,omitempty"`
	AccessToken     string `json:"accessToken,omitempty"`
	RefreshToken    string `json:"refreshToken,omitempty"`
	ExpiresIn       int    `json:"expiresIn,omitempty"`
	UserID          string `json:"userId,omitempty"`
	Username        string `json:"username,omitempty"`
	UserDisplayName string `json:"userDisplayName,omitempty"`
	UserEmail       string `json:"userEmail,omitempty"`
	ServerOrigin    string `json:"serverOrigin,omitempty"`
}

// DeviceView 是 Web 管理端与 Agent 设备列表展示视图。
type DeviceView struct {
	ID                 string              `json:"id"`
	Name               string              `json:"name"`
	Description        string              `json:"description,omitempty"`
	MaxConcurrency     int                 `json:"maxConcurrency"`
	Platform           string              `json:"platform"`
	Arch               string              `json:"arch"`
	ClientVersion      string              `json:"clientVersion"`
	ProtocolVersion    string              `json:"protocolVersion"`
	KeyThumbprint      string              `json:"keyThumbprint"`
	Status             string              `json:"status"`
	ConnectionState    string              `json:"connectionState"`
	Paused             bool                `json:"paused"`
	CapabilityRevision int64               `json:"capabilityRevision"`
	GrantRevision      int64               `json:"grantRevision"`
	LastSeenAt         *time.Time          `json:"lastSeenAt,omitempty"`
	RevokedAt          *time.Time          `json:"revokedAt,omitempty"`
	RevokeReason       string              `json:"revokeReason,omitempty"`
	Capabilities       *CapabilitySnapshot `json:"capabilities,omitempty"`
	CreatedAt          time.Time           `json:"createdAt"`
	UpdatedAt          time.Time           `json:"updatedAt"`
}

type DeviceListResponse struct {
	Devices []DeviceView `json:"devices"`
}

type DeviceUpdateRequest struct {
	Paused         *bool   `json:"paused,omitempty"`
	Description    *string `json:"description,omitempty"`
	MaxConcurrency *int    `json:"maxConcurrency,omitempty"`
}

type DeviceRevokeResponse struct {
	Revoked  bool   `json:"revoked"`
	DeviceID string `json:"deviceId,omitempty"`
}

// DeviceCapabilitiesResponse 是云端 Agent 按需过滤查询本机能力与 MCP 工具列表的视图。
type DeviceCapabilitiesResponse struct {
	DeviceID           string              `json:"deviceId"`
	DeviceName         string              `json:"deviceName"`
	ConnectionState    string              `json:"connectionState"`
	Paused             bool                `json:"paused"`
	CapabilityRevision int64               `json:"capabilityRevision"`
	GrantRevision      int64               `json:"grantRevision"`
	Capabilities       *CapabilitySnapshot `json:"capabilities,omitempty"`
	UntrustedData      bool                `json:"untrustedData"`
}

// JobCreateRequest 是创建本机受控任务的显式请求。
type JobCreateRequest struct {
	OperationID      string          `json:"operationId,omitempty"`
	DeviceID         string          `json:"deviceId"`
	ProjectID        string          `json:"projectId,omitempty"`
	CanvasID         string          `json:"canvasId,omitempty"`
	AgentRunID       string          `json:"agentRunId,omitempty"`
	Command          string          `json:"command"`
	TimeoutSec       int             `json:"timeoutSec,omitempty"`
	Summary          string          `json:"summary,omitempty"`
	Arguments        json.RawMessage `json:"arguments,omitempty"`
	InputArtifactIDs []string        `json:"inputArtifactIds,omitempty"`
	OutputFilename   string          `json:"outputFilename,omitempty"`
	PublicOrigin     string          `json:"-"`
}

// JobView 是本地任务的完整对外展示 DTO（零 gorm 标签污染）。
type JobView struct {
	ID                 string          `json:"id"`
	UserID             string          `json:"userId"`
	OperationID        string          `json:"operationId"`
	DeviceID           string          `json:"deviceId"`
	DeviceName         string          `json:"deviceName,omitempty"`
	ProjectID          string          `json:"projectId,omitempty"`
	CanvasID           string          `json:"canvasId,omitempty"`
	AgentRunID         string          `json:"agentRunId,omitempty"`
	Command            string          `json:"command"`
	CapabilityRevision int64           `json:"capabilityRevision"`
	GrantRevision      int64           `json:"grantRevision"`
	RecoveryClass      string          `json:"recoveryClass"`
	Summary            string          `json:"summary"`
	CallHash           string          `json:"callHash"`
	TimeoutSec         int             `json:"timeoutSec"`
	ExecutionPhase     string          `json:"executionPhase"`
	ReconcileState     string          `json:"reconcileState"`
	CancelIntent       string          `json:"cancelIntent"`
	EffectState        string          `json:"effectState"`
	ElevationReason    string          `json:"elevationReason,omitempty"`
	ElevationDetail    string          `json:"elevationDetail,omitempty"`
	ElevationExpiresAt *time.Time      `json:"elevationExpiresAt,omitempty"`
	ActiveAttemptID    string          `json:"activeAttemptId,omitempty"`
	OutputTail         string          `json:"outputTail,omitempty"`
	OutputTruncated    bool            `json:"outputTruncated"`
	ProgressPct        int             `json:"progressPct"`
	ProgressMessage    string          `json:"progressMessage,omitempty"`
	Arguments          json.RawMessage `json:"arguments,omitempty"`
	Result             json.RawMessage `json:"result,omitempty"`
	InputArtifacts     []ArtifactRef   `json:"inputArtifacts,omitempty"`
	OutputArtifacts    []ArtifactRef   `json:"outputArtifacts,omitempty"`
	ExitCode           *int            `json:"exitCode,omitempty"`
	ErrorReason        string          `json:"errorReason,omitempty"`
	ErrorMessage       string          `json:"errorMessage,omitempty"`
	EventSeq           int64           `json:"eventSeq"`
	CreatedAt          time.Time       `json:"createdAt"`
	UpdatedAt          time.Time       `json:"updatedAt"`
	CompletedAt        *time.Time      `json:"completedAt,omitempty"`
}

type JobListResponse struct {
	Jobs []JobView `json:"jobs"`
}

type JobEventView struct {
	JobID     string    `json:"jobId"`
	Sequence  int64     `json:"sequence"`
	AttemptID string    `json:"attemptId,omitempty"`
	EventType string    `json:"eventType"`
	EventJSON string    `json:"eventJson"`
	CreatedAt time.Time `json:"createdAt"`
}

type JobEventListResponse struct {
	Events []JobEventView `json:"events"`
}

type JobCancelRequest struct {
	Reason string `json:"reason,omitempty"`
}

type JobReconcileRequest struct {
	Outcome string `json:"outcome"`
	Note    string `json:"note"`
}

// ArtifactView 是跨机中转产物的纯 DTO 视图。
type ArtifactView struct {
	ID             string     `json:"id"`
	UserID         string     `json:"userId"`
	SourceDeviceID string     `json:"sourceDeviceId,omitempty"`
	JobID          string     `json:"jobId,omitempty"`
	Filename       string     `json:"filename"`
	MimeType       string     `json:"mimeType,omitempty"`
	SizeBytes      int64      `json:"sizeBytes"`
	SHA256         string     `json:"sha256,omitempty"`
	ResourceID     string     `json:"resourceId,omitempty"`
	Status         string     `json:"status"`
	DownloadURL    string     `json:"downloadUrl,omitempty"`
	CompletedAt    *time.Time `json:"completedAt,omitempty"`
	CreatedAt      time.Time  `json:"createdAt"`
	UpdatedAt      time.Time  `json:"updatedAt"`
}

type ArtifactUploadIntentRequest struct {
	DeviceID string `json:"deviceId,omitempty"`
	JobID    string `json:"jobId,omitempty"`
	Filename string `json:"filename"`
	MimeType string `json:"mimeType,omitempty"`
}

type ReleaseArtifact struct {
	Platform  string `json:"platform"`
	Arch      string `json:"arch"`
	Label     string `json:"label"`
	Format    string `json:"format"`
	Filename  string `json:"filename"`
	URL       string `json:"url"`
	SizeLabel string `json:"sizeLabel,omitempty"`
}

type ReleaseManifest struct {
	Version        string            `json:"version"`
	BaseURL        string            `json:"baseUrl"`
	InstallScript  string            `json:"installScript"`
	WindowsScript  string            `json:"windowsScript"`
	ChecksumsURL   string            `json:"checksumsUrl"`
	DownloadReady  bool              `json:"downloadReady"`
	UnsignedNotice string            `json:"unsignedNotice,omitempty"`
	Artifacts      []ReleaseArtifact `json:"artifacts"`
}
