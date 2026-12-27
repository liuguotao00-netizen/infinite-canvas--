package model

import "time"

// ResourceReference 是结构化资源引用表：按 (resource_id, owner_type, owner_id) 记录日志/任务/素材/工作流等
// 对存储资源的引用关系，替代对大 JSON/文本列的全表前导 % LIKE 与无限 OFFSET 扫描。
type ResourceReference struct {
	ID         string    `json:"id" gorm:"primaryKey;size:64"`
	ResourceID string    `json:"resourceId" gorm:"size:64;not null;uniqueIndex:ux_resource_references_owner_resource,priority:3;index:idx_resource_references_resource_user,priority:1"`
	OwnerType  string    `json:"ownerType" gorm:"size:32;not null;uniqueIndex:ux_resource_references_owner_resource,priority:1"`
	OwnerID    string    `json:"ownerId" gorm:"size:80;not null;uniqueIndex:ux_resource_references_owner_resource,priority:2"`
	UserID     string    `json:"userId" gorm:"size:64;not null;default:'';index:idx_resource_references_resource_user,priority:2"`
	CreatedAt  time.Time `json:"createdAt" gorm:"not null"`
}
