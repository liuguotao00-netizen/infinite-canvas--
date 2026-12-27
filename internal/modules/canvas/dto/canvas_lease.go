package dto

import "time"

// CanvasEditLease 是节点级编辑租约的对外 DTO（不含数据库持久化标签与内部持有凭证）。
type CanvasEditLease struct {
	NodeID    string    `json:"nodeId"`
	SessionID string    `json:"sessionId"`
	ExpiresAt time.Time `json:"expiresAt"`
}
