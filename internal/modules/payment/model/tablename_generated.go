// Code generated for explicit table ownership; DO NOT EDIT manually.
package model

// TableName 显式声明持久化表名，保证模型与 00001 schema 及表归属唯一性检查一致。
func (PaymentAnomaly) TableName() string            { return "payment_anomalies" }
func (PaymentNotification) TableName() string       { return "payment_notifications" }
func (PaymentOrder) TableName() string              { return "payment_orders" }
func (PaymentProviderConfig) TableName() string     { return "payment_provider_configs" }
func (PaymentReconciliationRun) TableName() string  { return "payment_reconciliation_runs" }
func (PaymentReconciliationItem) TableName() string { return "payment_reconciliation_items" }
