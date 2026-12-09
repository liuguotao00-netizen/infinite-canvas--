package model

// CreditLotSource 算力分桶来源。
type CreditLotSource string

const (
	CreditLotSourceRechargePackage CreditLotSource = "recharge_package"
	CreditLotSourceAdminAdjust     CreditLotSource = "admin_adjust"
	CreditLotSourceAIRefund        CreditLotSource = "ai_refund"
	CreditLotSourceMigration       CreditLotSource = "migration"
	CreditLotSourceRedeem          CreditLotSource = "redeem"
)

// CreditLot 用户算力分桶（先到期先扣，永久桶最后；三池均有 lot）。
type CreditLot struct {
	ID                     string          `json:"id" gorm:"primaryKey"`
	UserID                 string          `json:"userId" gorm:"index:idx_credit_lots_user_pool_expire,priority:1"`
	Pool                   string          `json:"pool" gorm:"size:16;index:idx_credit_lots_user_pool_expire,priority:2"` // general|image|video
	Source                 CreditLotSource `json:"source" gorm:"size:32"`
	SourceID               string          `json:"sourceId" gorm:"size:191;index"`
	Amount                 float64         `json:"amount" gorm:"type:decimal(20,2)"`    // 兼容旧列
	Remaining              float64         `json:"remaining" gorm:"type:decimal(20,2)"` // 兼容旧列
	AmountMicrocredits     int64           `json:"amountMicrocredits"`
	RemainingMicrocredits  int64           `json:"remainingMicrocredits"`
	ExpireAt               string          `json:"expireAt" gorm:"size:64;index:idx_credit_lots_user_pool_expire,priority:3"`
	CreatedAt              string          `json:"createdAt" gorm:"size:64"`
}