package dto

// SkillFile 描述模块化技能包中的单个文件（SKILL.md 或 references/*.md）。
type SkillFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// SkillBundlePayload 是 GET /api/bridge/download/skill-bundle.json 返回的多文件技能包。
type SkillBundlePayload struct {
	Name         string      `json:"name"`
	Version      string      `json:"version"`
	ServerOrigin string      `json:"serverOrigin"`
	Files        []SkillFile `json:"files"`
}

// AuthenticatedDevice 是经无 Cookie Bearer 鉴权后注入请求上下文的设备身份快照（纯 DTO，零 gorm 依赖）。
type AuthenticatedDevice struct {
	ID                 string `json:"id"`
	UserID             string `json:"userId"`
	Name               string `json:"name"`
	PublicKey          string `json:"-"`
	Status             string `json:"status"`
	Paused             bool   `json:"paused"`
	ConnectionEpoch    int64  `json:"connectionEpoch"`
	CapabilityRevision int64  `json:"capabilityRevision"`
	GrantRevision      int64  `json:"grantRevision"`
}

// WalletBalance 是设备 API 查询的当前绑定账号算力余额投影。
type WalletBalance struct {
	BalanceMicrocredits int64   `json:"balanceMicrocredits"`
	FrozenMicrocredits  int64   `json:"frozenMicrocredits"`
	BalanceCredits      float64 `json:"balanceCredits"`
	FrozenCredits       float64 `json:"frozenCredits"`
	CreditsEnabled      bool    `json:"creditsEnabled"`
}

// WhoAmIResponse 是 GET /api/bridge/v1/whoami 的显式响应。
type WhoAmIResponse struct {
	UserID          string          `json:"userId"`
	Username        string          `json:"username,omitempty"`
	UserDisplayName string          `json:"userDisplayName,omitempty"`
	UserEmail       string          `json:"userEmail,omitempty"`
	Role            string          `json:"role,omitempty"`
	DeviceID        string          `json:"deviceId"`
	DeviceName      string          `json:"deviceName,omitempty"`
	GrantRevision   int64           `json:"grantRevision"`
	Wallet          *WalletBalance  `json:"wallet,omitempty"`
	Features        map[string]bool `json:"features,omitempty"`
}

// CanvasSummary 是设备端浏览在线画布列表的精简摘要。
type CanvasSummary struct {
	ID              string `json:"id"`
	Title           string `json:"title"`
	Revision        int64  `json:"revision"`
	NodeCount       int    `json:"nodeCount"`
	ConnectionCount int    `json:"connectionCount"`
	UpdatedAt       string `json:"updatedAt"`
}

type CanvasListResponse struct {
	Canvases []CanvasSummary `json:"canvases"`
	Page     int             `json:"page"`
	PageSize int             `json:"pageSize"`
	Total    int64           `json:"total"`
}

type CreateCanvasRequest struct {
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
}

type CreateCanvasResponse struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Revision  int64  `json:"revision"`
	NodeCount int    `json:"nodeCount"`
	UpdatedAt string `json:"updatedAt"`
}

type GetCanvasOptions struct {
	Mode   string
	NodeID string
}

// CanvasReadResponse 统一覆盖 summary / full / 单 nodeId 三种读取模式的显式响应 DTO。
type CanvasReadResponse struct {
	ID              string           `json:"id,omitempty"`
	CanvasID        string           `json:"canvasId,omitempty"`
	Mode            string           `json:"mode,omitempty"`
	Title           string           `json:"title"`
	Description     string           `json:"description,omitempty"`
	Revision        int64            `json:"revision"`
	NodeCount       int              `json:"nodeCount,omitempty"`
	ConnectionCount int              `json:"connectionCount,omitempty"`
	TruncatedNodes  bool             `json:"truncatedNodes,omitempty"`
	Nodes           []map[string]any `json:"nodes,omitempty"`
	Connections     []map[string]any `json:"connections,omitempty"`
	Node            map[string]any   `json:"node,omitempty"`
	UpdatedAt       string           `json:"updatedAt,omitempty"`
}

// CanvasOpRequest 是 POST /api/bridge/v1/canvases/:id/ops 的原子批量操作请求。
type CanvasOpRequest struct {
	MutationID       string           `json:"mutationId,omitempty"`
	ExpectedRevision int64            `json:"expectedRevision,omitempty"`
	Ops              []map[string]any `json:"ops"`
}

type CanvasOpSummary struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Revision  int64  `json:"revision"`
	NodeCount int    `json:"nodeCount"`
	UpdatedAt string `json:"updatedAt"`
}

type CanvasOpResponse struct {
	CanvasID   string          `json:"canvasId"`
	MutationID string          `json:"mutationId,omitempty"`
	Applied    int             `json:"applied"`
	Revision   int64           `json:"revision"`
	Summary    CanvasOpSummary `json:"summary"`
}

type AssetItemView struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Kind      string `json:"kind"`
	Category  string `json:"category"`
	Status    string `json:"status"`
	UpdatedAt string `json:"updatedAt"`
}

type AssetListResponse struct {
	Assets []AssetItemView `json:"assets"`
}

type TaskView struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Status   string `json:"status"`
	Stage    string `json:"stage,omitempty"`
	Progress int    `json:"progress"`
	Error    string `json:"error,omitempty"`
	Result   any    `json:"result,omitempty"`
}

type ResourceItemView struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"`
	Filename   string `json:"filename"`
	ObjectKey  string `json:"objectKey"`
	MimeType   string `json:"mimeType"`
	SizeBytes  int64  `json:"sizeBytes"`
	Width      int    `json:"width,omitempty"`
	Height     int    `json:"height,omitempty"`
	DurationMs int64  `json:"durationMs,omitempty"`
	Status     string `json:"status"`
	CreatedAt  string `json:"createdAt"`
}

type ResourceListResponse struct {
	Resources []ResourceItemView `json:"resources"`
	Total     int                `json:"total"`
}

type ModelItemView struct {
	ID               string         `json:"id"`
	LogicalModelID   string         `json:"logicalModelId,omitempty"`
	ModelKey         string         `json:"modelKey"`
	DisplayName      string         `json:"displayName"`
	Capability       string         `json:"capability"`
	Provider         string         `json:"provider,omitempty"`
	ChannelID        string         `json:"channelId,omitempty"`
	Description      string         `json:"description,omitempty"`
	BillingMode      string         `json:"billingMode,omitempty"`
	CapabilityBounds map[string]any `json:"capabilityBounds,omitempty"`
	Parameters       map[string]any `json:"parameters,omitempty"`
}

type ModelListResponse struct {
	Models []ModelItemView `json:"models"`
	Total  int             `json:"total"`
}

type ModelSchemaResponse struct {
	Model ModelItemView `json:"model"`
}
