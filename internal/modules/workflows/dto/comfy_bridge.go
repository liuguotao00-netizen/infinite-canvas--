package dto

import "time"

// ComfyBridge 是已认证 Comfy Bridge 的对外只读 DTO（不含数据库持久化标签）。
type ComfyBridge struct {
	ID               string     `json:"id"`
	OwnerScope       string     `json:"ownerScope"`
	OwnerID          string     `json:"ownerId"`
	Name             string     `json:"name"`
	TokenHash        string     `json:"-"`
	Enabled          bool       `json:"enabled"`
	LastSeenAt       *time.Time `json:"lastSeenAt,omitempty"`
	CapabilitiesJSON string     `json:"-"`
	CreatedAt        time.Time  `json:"createdAt"`
	UpdatedAt        time.Time  `json:"updatedAt"`
}
