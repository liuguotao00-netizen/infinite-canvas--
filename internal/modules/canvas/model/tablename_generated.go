// Code generated for explicit table ownership; DO NOT EDIT manually.
package model

// TableName 显式声明持久化表名，保证模型与 00001 schema 及表归属唯一性检查一致。
func (CanvasProject) TableName() string         { return "canvas_projects" }
func (CanvasEditLease) TableName() string       { return "canvas_edit_leases" }
func (CanvasShare) TableName() string           { return "canvas_shares" }
func (CanvasMutationReceipt) TableName() string { return "canvas_mutation_receipts" }
