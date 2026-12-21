package service

// AdminBillingOrderList 管理端账单分页结果。
type AdminBillingOrderList struct {
	Orders []AdminBillingOrderItem `json:"orders"`
	Total  int64                   `json:"total"`
}
