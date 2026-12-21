package service

import (
	audit "mfncanvas/internal/platform/audit"

	gorm "gorm.io/gorm"
)

func ListAdminAuditEvents(store *gorm.DB, query audit.ListQuery) (audit.AdminAuditEventList, error) {
	return audit.ListAdminAuditEvents(store, query)
}
