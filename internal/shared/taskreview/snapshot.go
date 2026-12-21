// Package taskreview 提供账单核对使用的任务只读投影类型。
// 仅包含任务生命周期与结算证据的有界字段，不暴露任务正文或凭据。
package taskreview

// Snapshot 是 generation 表所有者提供给 billing 核对的只读任务投影。
type Snapshot struct {
	ID                     string `gorm:"column:id"`
	UserID                 string `gorm:"column:user_id"`
	Status                 string `gorm:"column:status"`
	ProviderRequestID      string `gorm:"column:provider_request_id"`
	SettlementEvidenceJSON string `gorm:"column:settlement_evidence_json"`
	BillingOrderID         string `gorm:"column:billing_order_id"`
	ExecutionKind          string `gorm:"column:execution_kind"`
	UpdatedAt              string `gorm:"column:updated_at"`
}
