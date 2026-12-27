// Code generated for explicit table ownership; DO NOT EDIT manually.
package model

// TableName 显式声明持久化表名，保证模型与 00001 schema 及表归属唯一性检查一致。
func (LoginLog) TableName() string      { return "login_logs" }
func (RiskEvent) TableName() string     { return "risk_events" }
func (SmsSendRecord) TableName() string { return "sms_send_records" }
func (UserSession) TableName() string   { return "user_sessions" }
