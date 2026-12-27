package model

// Models 返回 channels 模块全部持久化表模型（共 9 张表），供架构物理 schema 校验收集。
func Models() []any {
	return []any{
		&ModelChannel{},
		&ChannelCatalogSnapshot{},
		&ChannelModel{},
		&ChannelModelPriceTier{},
		&ModelCapabilityTemplate{},
		&ChannelProtocolSelection{},
		&LogicalModel{},
		&LogicalModelRevision{},
		&LogicalModelRoute{},
	}
}
