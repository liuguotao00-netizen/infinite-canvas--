// Code generated for explicit table ownership; DO NOT EDIT manually.
package model

// TableName 显式声明持久化表名，保证模型与 00001 schema 及表归属唯一性检查一致。
func (ChannelAPIKey) TableName() string            { return "channel_api_keys" }
func (ChannelCatalogSnapshot) TableName() string   { return "channel_catalog_snapshots" }
func (ChannelModel) TableName() string             { return "channel_models" }
func (ChannelModelPriceTier) TableName() string    { return "channel_model_price_tiers" }
func (ChannelProtocolSelection) TableName() string { return "channel_protocol_selections" }
func (ChannelRoutePolicy) TableName() string       { return "channel_route_policies" }
func (LogicalModel) TableName() string             { return "logical_models" }
func (LogicalModelRevision) TableName() string     { return "logical_model_revisions" }
func (LogicalModelRoute) TableName() string        { return "logical_model_routes" }
func (ModelCapabilityTemplate) TableName() string  { return "model_capability_templates" }
func (ModelChannel) TableName() string             { return "model_channels" }
