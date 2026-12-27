package model

// Models 返回 billing 模块全部持久化表模型（共 7 张表，不含 billing/team 扩展骨架），供架构物理 schema 校验收集。
func Models() []any {
	return []any{
		&CreditAccount{},
		&CreditLedgerEntry{},
		&BillingOrder{},
		&TopupProduct{},
		&MembershipPeriod{},
		&RedeemBatch{},
		&RedeemCode{},
	}
}
