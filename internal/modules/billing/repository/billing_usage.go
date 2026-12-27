package repository

// BillingTokenUsage 是结算证据里的 Token 分类用量投影。
type BillingTokenUsage struct {
	InputTokens      int64
	OutputTokens     int64
	CachedTokens     int64
	CacheWriteTokens int64
	Available        bool
}

// SettlementEvidence 由任务调用方在账单锁定后提供，计费仅消费业务量。
type SettlementEvidence struct {
	VideoSeconds int64
	Usage        BillingTokenUsage
}
