package model

import "time"

// ClientDiagnosticReport 客户端诊断上报持久化表模型（按 7 天策略定时清理）。
type ClientDiagnosticReport struct {
	ID          string    `gorm:"primaryKey;size:64;not null"`
	UserID      string    `gorm:"size:64;not null;default:'';index:idx_client_diagnostic_reports_user_created,priority:1"`
	Username    string    `gorm:"size:128;not null;default:''"`
	ProjectID   string    `gorm:"size:64;not null;default:'';index:idx_client_diagnostic_reports_project_created,priority:1"`
	Route       string    `gorm:"size:255;not null;default:''"`
	Fingerprint string    `gorm:"size:64;not null;default:'';index:idx_client_diagnostic_reports_fingerprint_created,priority:1"`
	Summary     string    `gorm:"size:255;not null;default:''"`
	ErrorCount  int       `gorm:"type:integer;not null;default:0"`
	UserAgent   string    `gorm:"size:512;not null;default:''"`
	PayloadJSON string    `gorm:"type:text;not null;default:'{}'"`
	CreatedAt   time.Time `gorm:"type:timestamptz;not null;default:CURRENT_TIMESTAMP;index:idx_client_diagnostic_reports_created_at,sort:desc;index:idx_client_diagnostic_reports_user_created,priority:2,sort:desc;index:idx_client_diagnostic_reports_project_created,priority:2,sort:desc;index:idx_client_diagnostic_reports_fingerprint_created,priority:2,sort:desc"`
}

// TableName 显式声明持久化表名，保证与 00001_init.sql 及表归属唯一性检查一致。
func (ClientDiagnosticReport) TableName() string { return "client_diagnostic_reports" }
