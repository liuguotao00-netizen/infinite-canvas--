package audit

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func newID(prefix string) string {
	return prefix + "-" + uuid.NewString()
}

func truncateRunes(value string, max int) string {
	runes := []rune(value)
	if len(runes) <= max {
		return value
	}
	return string(runes[:max])
}

// AdminAuditEvent 管理操作审计流水（只增），字段与 admin_audit_events 表一一对应。
type AdminAuditEvent struct {
	ID           string `json:"id" gorm:"primaryKey"`
	ActorUserID  string `json:"actorUserId" gorm:"index;size:64"`
	Action       string `json:"action" gorm:"index;size:64"`
	TargetType   string `json:"targetType" gorm:"size:32"`
	TargetID     string `json:"targetId" gorm:"size:64;index"`
	Summary      string `json:"summary" gorm:"size:500"`
	MetadataJSON string `json:"metadataJson" gorm:"type:text"`
	CreatedAt    string `json:"createdAt" gorm:"size:64;index"`
}

func (AdminAuditEvent) TableName() string { return "admin_audit_events" }

// ListQuery 只暴露审计分页所需的筛选条件，避免 shared 层依赖旧 model.Query。
type ListQuery struct {
	Keyword  string
	Page     int
	PageSize int
}

func (q *ListQuery) normalize() {
	if q.Page < 1 {
		q.Page = 1
	}
	if q.PageSize < 1 {
		q.PageSize = 20
	}
	if q.PageSize > 500 {
		q.PageSize = 500
	}
}

// AppendAdminAudit 写入一条管理员操作审计事件；summary 超过 500 字符会按 rune 截断。
func AppendAdminAudit(db *gorm.DB, actorUserID, action, targetType, targetID, summary string, metadata map[string]any) error {

	raw, _ := json.Marshal(metadata)
	event := &AdminAuditEvent{
		ID:           newID("audit"),
		ActorUserID:  actorUserID,
		Action:       action,
		TargetType:   targetType,
		TargetID:     targetID,
		Summary:      truncateRunes(summary, 500),
		MetadataJSON: string(raw),
		CreatedAt:    time.Now().UTC().Format(time.RFC3339),
	}
	return db.Create(event).Error
}

// AdminAuditEventList 管理端审计事件分页结果。
type AdminAuditEventList struct {
	Items []AdminAuditEvent `json:"items"`
	Total int64             `json:"total"`
}

// ListAdminAuditEvents 按关键词分页查询审计事件；关键词匹配 action/summary/actor_user_id。
func ListAdminAuditEvents(db *gorm.DB, query ListQuery) (AdminAuditEventList, error) {

	query.normalize()
	q := db.Model(&AdminAuditEvent{})
	if query.Keyword != "" {
		like := "%" + query.Keyword + "%"
		q = q.Where("action LIKE ? OR summary LIKE ? OR actor_user_id LIKE ?", like, like, like)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return AdminAuditEventList{}, err
	}
	var items []AdminAuditEvent
	offset := (query.Page - 1) * query.PageSize
	if err := q.Order("created_at desc").Offset(offset).Limit(query.PageSize).Find(&items).Error; err != nil {
		return AdminAuditEventList{}, err
	}
	return AdminAuditEventList{Items: items, Total: total}, nil
}

// ListAdminAuditEventsByTarget 按目标对象分页查询审计事件（用户详情页使用）。
func ListAdminAuditEventsByTarget(db *gorm.DB, targetType, targetID string, query ListQuery) (AdminAuditEventList, error) {

	query.normalize()
	q := db.Model(&AdminAuditEvent{}).Where("target_type = ? AND target_id = ?", targetType, targetID)
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return AdminAuditEventList{}, err
	}
	var items []AdminAuditEvent
	offset := (query.Page - 1) * query.PageSize
	if err := q.Order("created_at desc").Offset(offset).Limit(query.PageSize).Find(&items).Error; err != nil {
		return AdminAuditEventList{}, err
	}
	return AdminAuditEventList{Items: items, Total: total}, nil
}
func CountAdminAuditByTarget(db *gorm.DB, targetType, targetID string) (int64, error) {
	var total int64
	err := db.Model(&AdminAuditEvent{}).Where("target_type = ? AND target_id = ?", targetType, targetID).Count(&total).Error
	return total, err
}
