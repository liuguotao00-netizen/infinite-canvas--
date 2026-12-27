// Code generated for explicit table ownership; DO NOT EDIT manually.
package model

// TableName 显式声明持久化表名，保证模型与 00001 schema 及表归属唯一性检查一致。
func (PluginPlatformState) TableName() string { return "plugin_platform_states" }
func (UserPluginState) TableName() string     { return "user_plugin_states" }
func (PluginRegistryEntry) TableName() string { return "plugin_registry_entries" }
func (PluginPackageBlob) TableName() string   { return "plugin_package_blobs" }
func (Prompt) TableName() string              { return "prompts" }
func (PromptCategory) TableName() string      { return "prompt_categories" }
