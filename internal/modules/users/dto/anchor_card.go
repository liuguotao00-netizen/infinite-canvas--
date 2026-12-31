package dto

import "mfncanvas/internal/shared/anchorcard"

// CharacterCardDTO 是对外暴露的角色卡完整响应契约（Definition 直接复用 shared/anchorcard 唯一权威模型，零重复定义）。
type CharacterCardDTO struct {
	ID               string                   `json:"id"`
	UserID           string                   `json:"userId"`
	Name             string                   `json:"name"`
	Role             string                   `json:"role"`
	CoverResourceKey string                   `json:"coverResourceKey"`
	SelectedOutfitID string                   `json:"selectedOutfitId"`
	VoiceID          string                   `json:"voiceId"`
	Definition       anchorcard.CharacterCard `json:"definition"`
	Revision         int                      `json:"revision"`
	CreatedAt        string                   `json:"createdAt"`
	UpdatedAt        string                   `json:"updatedAt"`
}

// SaveCharacterCardRequest 是创建或更新角色卡的请求载荷（PATCH 场景使用 expectedRevision 执行乐观锁）。
type SaveCharacterCardRequest struct {
	// PresetID 仅限服务端内部（如 Agent 审批冻结恢复）指定确定性 ccard_* ID，json:"-" 禁止外部 HTTP 传入。
	PresetID         string                   `json:"-"`
	Name             string                   `json:"name"`
	Role             string                   `json:"role"`
	Definition       anchorcard.CharacterCard `json:"definition"`
	ExpectedRevision int                      `json:"expectedRevision,omitempty"`
}

// CharacterCardListFilter 描述角色卡列表查询条件。
type CharacterCardListFilter struct {
	Query  string
	Limit  int
	Offset int
}

// CharacterCardListResponse 是角色卡列表分页响应载荷。
type CharacterCardListResponse struct {
	Items []CharacterCardDTO `json:"items"`
	Total int64              `json:"total"`
}

// ProductCardDTO 是对外暴露的商品卡完整响应契约（Definition 直接复用 shared/anchorcard 唯一权威模型，零重复定义）。
type ProductCardDTO struct {
	ID               string                 `json:"id"`
	UserID           string                 `json:"userId"`
	Name             string                 `json:"name"`
	CoverResourceKey string                 `json:"coverResourceKey"`
	Definition       anchorcard.ProductCard `json:"definition"`
	Revision         int                    `json:"revision"`
	CreatedAt        string                 `json:"createdAt"`
	UpdatedAt        string                 `json:"updatedAt"`
}

// SaveProductCardRequest 是创建或更新商品卡的请求载荷（PATCH 场景使用 expectedRevision 执行乐观锁）。
type SaveProductCardRequest struct {
	// PresetID 仅限服务端内部（如 Agent 审批冻结恢复）指定确定性 pcard_* ID，json:"-" 禁止外部 HTTP 传入。
	PresetID         string                 `json:"-"`
	Name             string                 `json:"name"`
	Definition       anchorcard.ProductCard `json:"definition"`
	ExpectedRevision int                    `json:"expectedRevision,omitempty"`
}

// ProductCardListFilter 描述商品卡列表查询与分页参数。
type ProductCardListFilter struct {
	Query  string
	Limit  int
	Offset int
}

// ProductCardListResponse 是商品卡列表分页响应载荷。
type ProductCardListResponse struct {
	Items []ProductCardDTO `json:"items"`
	Total int64            `json:"total"`
}
