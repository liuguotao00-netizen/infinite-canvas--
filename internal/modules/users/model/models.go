package model

// Models 返回 users 模块全部持久化表模型（共 12 张表），供架构物理 schema 校验收集。
func Models() []any {
	return []any{
		&User{},
		&UserGroup{},
		&UserGroupChannel{},
		&Asset{},
		&AssetFolder{},
		&OfficialAsset{},
		&AgentSkill{},
		&AgentSkillFile{},
		&UserConfig{},
		&UserVoice{},
		&CharacterCard{},
		&ProductCard{},
	}
}
