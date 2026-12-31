package dto

import (
	"context"
	"encoding/json"
)

// AnchorCardSearchRequest 描述 Agent 检索跨画布角色卡库与商品卡库的请求参数。
type AnchorCardSearchRequest struct {
	UserID string
	Kind   string // character | product | all
	CardID string // 精确查询单卡 ID（可选）
	Query  string
	Limit  int
}

// AnchorCardRecord 是跨画布角色卡或商品卡的纯 DTO 快照（零 gorm tag，保持 agent 零业务模块依赖）。
type AnchorCardRecord struct {
	ID              string          `json:"id"`
	Kind            string          `json:"kind"` // character | product
	Name            string          `json:"name"`
	Role            string          `json:"role,omitempty"`
	SelectedOutfit  string          `json:"selectedOutfitId,omitempty"`
	VoiceID         string          `json:"voiceId,omitempty"`
	CoverStorageKey string          `json:"coverStorageKey,omitempty"`
	Revision        int             `json:"revision"`
	Definition      json.RawMessage `json:"definition"`
}

// AnchorCardSearchResult 描述跨画布卡库检索响应。
type AnchorCardSearchResult struct {
	Items []AnchorCardRecord `json:"items"`
	Total int                `json:"total"`
}

// AnchorMediaResourceCheck 描述单条待校验的媒体资源归属与类型要求。
type AnchorMediaResourceCheck struct {
	StorageKey   string // 形如 resource:<id>
	ExpectedKind string // image | audio
}

// AnchorVoiceInfo 描述从用户个人音色库解析得到的音色展示名与样本资源键。
type AnchorVoiceInfo struct {
	VoiceID           string `json:"voiceId"`
	VoiceName         string `json:"voiceName"`
	SampleResourceKey string `json:"sampleResourceKey,omitempty"`
	SampleURL         string `json:"sampleUrl,omitempty"`
}

// SaveAnchorCharacterCardRequest 描述 Agent 同步写入或乐观锁更新角色卡库的请求。
type SaveAnchorCharacterCardRequest struct {
	UserID           string          `json:"userId"`
	CardID           string          `json:"cardId,omitempty"` // 新建时可指定确定性预分配 ID（ccard_*），更新时为已有卡 ID
	Create           bool            `json:"create"`           // true=确定性新建（崩溃重放同 ID 且 Revision==1 幂等返回），false=乐观锁更新
	ExpectedRevision int             `json:"expectedRevision,omitempty"`
	Name             string          `json:"name"`
	Role             string          `json:"role,omitempty"`
	CoverStorageKey  string          `json:"coverStorageKey,omitempty"`
	SelectedOutfitID string          `json:"selectedOutfitId,omitempty"`
	VoiceID          string          `json:"voiceId,omitempty"`
	Definition       json.RawMessage `json:"definition"`
}

// SaveAnchorProductCardRequest 描述 Agent 同步写入或乐观锁更新商品卡库的请求。
type SaveAnchorProductCardRequest struct {
	UserID           string          `json:"userId"`
	CardID           string          `json:"cardId,omitempty"` // 新建时可指定确定性预分配 ID（pcard_*），更新时为已有卡 ID
	Create           bool            `json:"create"`           // true=确定性新建（崩溃重放同 ID 且 Revision==1 幂等返回），false=乐观锁更新
	ExpectedRevision int             `json:"expectedRevision,omitempty"`
	Name             string          `json:"name"`
	CoverStorageKey  string          `json:"coverStorageKey,omitempty"`
	Definition       json.RawMessage `json:"definition"`
}

// FrozenAnchorCardSync 随 frozenCanvas 持久化在审批尝试中，仅在用户批准/自动推进认领后幂等落盘卡库。
type FrozenAnchorCardSync struct {
	Kind      string                          `json:"kind"` // character | product
	Character *SaveAnchorCharacterCardRequest `json:"character,omitempty"`
	Product   *SaveAnchorProductCardRequest   `json:"product,omitempty"`
}

// AnchorCardPort 抽象跨画布角色卡库、商品卡库与媒体资源归属校验，由 bootstrap 组合根注入。
type AnchorCardPort interface {
	SearchCards(ctx context.Context, req AnchorCardSearchRequest) (AnchorCardSearchResult, error)
	GetCard(ctx context.Context, userID, kind, cardID string) (AnchorCardRecord, error)
	VerifyMediaResources(ctx context.Context, userID string, checks []AnchorMediaResourceCheck) error
	ResolveUserVoice(ctx context.Context, userID, voiceID string) (AnchorVoiceInfo, error)
	SaveCharacterCard(ctx context.Context, req SaveAnchorCharacterCardRequest) (AnchorCardRecord, error)
	SaveProductCard(ctx context.Context, req SaveAnchorProductCardRequest) (AnchorCardRecord, error)
}
