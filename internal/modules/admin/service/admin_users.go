package service

// AdminUserDetailCounts 用户详情关联计数。
type AdminUserDetailCounts struct {
	Ledger   int64 `json:"ledger"`
	Tasks    int64 `json:"tasks"`
	APICalls int64 `json:"apiCalls"`
	Audit    int64 `json:"audit"`
	Recharge int64 `json:"recharge"`
}

// AdminBulkDisableResult 批量禁用结果。
type AdminBulkDisableResult struct {
	Disabled int `json:"disabled"`
}
