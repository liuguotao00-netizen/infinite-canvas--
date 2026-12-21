// Code generated for explicit table ownership; DO NOT EDIT manually.
package model

// TableName 显式声明持久化表名，保证模型与 00001 schema 及表归属唯一性检查一致。
func (ComfyBridge) TableName() string        { return "comfy_bridges" }
func (ComfyBridgeRequest) TableName() string { return "comfy_bridge_requests" }
func (CreativeWorkflow) TableName() string   { return "creative_workflows" }
