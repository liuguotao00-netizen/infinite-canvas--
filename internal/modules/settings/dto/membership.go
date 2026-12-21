package dto

// MembershipSalesSetting 会员销售总开关。四卡存在 TopupProduct（id=membership-{term}）。
type MembershipSalesSetting struct {
	SalesEnabled bool `json:"salesEnabled"`
}

// StorageSalesSetting 存储扩容销售总开关。
type StorageSalesSetting struct {
	SalesEnabled bool `json:"salesEnabled"`
}
