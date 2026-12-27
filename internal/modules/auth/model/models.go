package model

// Models 返回 auth 模块全部持久化表模型（共 4 张表），供架构物理 schema 校验收集。
func Models() []any {
	return []any{
		&UserSession{},
		&LoginLog{},
		&RiskEvent{},
		&SmsSendRecord{},
	}
}
