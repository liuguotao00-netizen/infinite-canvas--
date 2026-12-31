// Code generated for explicit table ownership; DO NOT EDIT manually.
package model

// TableName 显式声明持久化表名，保证模型与 00001 schema 及表归属唯一性检查一致。
func (AgentSkill) TableName() string       { return "agent_skills" }
func (AgentSkillFile) TableName() string   { return "agent_skill_files" }
func (Asset) TableName() string            { return "assets" }
func (AssetFolder) TableName() string      { return "asset_folders" }
func (CharacterCard) TableName() string    { return "character_cards" }
func (OfficialAsset) TableName() string    { return "official_assets" }
func (ProductCard) TableName() string      { return "product_cards" }
func (User) TableName() string             { return "users" }
func (UserConfig) TableName() string       { return "user_configs" }
func (UserGroup) TableName() string        { return "user_groups" }
func (UserGroupChannel) TableName() string { return "user_group_channels" }
func (UserVoice) TableName() string        { return "user_voices" }
