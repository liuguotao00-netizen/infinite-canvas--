package repository

import (
	"mfncanvas/internal/model"
)

func CreateAdminAuditEvent(event *model.AdminAuditEvent) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Create(event).Error
}

func ListAdminAuditEvents(query model.Query) ([]model.AdminAuditEvent, int64, error) {
	db, err := DB()
	if err != nil {
		return nil, 0, err
	}
	query.Normalize()
	q := db.Model(&model.AdminAuditEvent{})
	if query.Keyword != "" {
		like := "%" + query.Keyword + "%"
		q = q.Where("action LIKE ? OR summary LIKE ? OR actor_user_id LIKE ?", like, like, like)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var items []model.AdminAuditEvent
	err = q.Order("created_at desc").Offset(query.Offset()).Limit(query.PageSize).Find(&items).Error
	return items, total, err
}
