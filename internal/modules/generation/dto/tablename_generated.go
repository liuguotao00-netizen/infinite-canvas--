// Code generated for explicit table ownership; DO NOT EDIT manually.
package dto

// TableName 显式声明持久化表名，保证模型与 00001 schema 及表归属唯一性检查一致。
func (VideoGenerationLog) TableName() string { return "video_generation_logs" }
func (ImageGenerationLog) TableName() string { return "image_generation_logs" }
func (Task) TableName() string               { return "tasks" }
func (RouteAttempt) TableName() string       { return "route_attempts" }
func (TaskLog) TableName() string            { return "task_logs" }
func (TaskTextDelta) TableName() string      { return "task_text_delta" }
