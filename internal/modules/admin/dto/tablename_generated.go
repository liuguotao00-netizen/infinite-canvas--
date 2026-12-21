// Code generated for explicit table ownership; DO NOT EDIT manually.
package dto

// TableName 显式声明持久化表名，保证模型与 00001 schema 及表归属唯一性检查一致。
func (PluginPlatformState) TableName() string { return "plugin_platform_states" }
func (UserPluginState) TableName() string     { return "user_plugin_states" }
func (Prompt) TableName() string              { return "prompts" }
func (PromptCategory) TableName() string      { return "prompt_categories" }
func (Tool) TableName() string                { return "tools" }
func (ToolFavorite) TableName() string        { return "tool_favorites" }
