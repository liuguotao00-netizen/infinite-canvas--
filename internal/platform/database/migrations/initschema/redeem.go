package initschema

const (
	RedeemCodeUnused   = "unused"
	RedeemCodeRedeemed = "redeemed"
	RedeemCodeDisabled = "disabled"
)

// RedeemBatch 兑换码批次。
type RedeemBatch struct {
	ID                 string `json:"id" gorm:"primaryKey"`
	AmountMicrocredits int64  `json:"amountMicrocredits"`
	Count              int    `json:"count"`
	Note               string `json:"note" gorm:"size:500"`
	OnePerUser         bool   `json:"onePerUser"`
	AllowedCapability  string `json:"allowedCapability" gorm:"size:16"` // "" | image | video
	CreatedBy          string `json:"createdBy" gorm:"size:64"`
	CodesCipher        string `json:"-" gorm:"type:text"`
	ExpiresAt          string `json:"expiresAt" gorm:"size:64"`
	CreatedAt          string `json:"createdAt" gorm:"size:64"`

	AvailableCount int `json:"availableCount" gorm:"-"`
	RedeemedCount  int `json:"redeemedCount" gorm:"-"`
	DisabledCount  int `json:"disabledCount" gorm:"-"`
	ExpiredCount   int `json:"expiredCount" gorm:"-"`
}

// RedeemCode 单条兑换码。
type RedeemCode struct {
	ID                 string `json:"id" gorm:"primaryKey"`
	BatchID            string `json:"batchId" gorm:"index;size:64"`
	CodeHash           string `json:"-" gorm:"uniqueIndex;size:64"`
	CodeSuffix         string `json:"codeSuffix" gorm:"size:8"`
	AmountMicrocredits int64  `json:"amountMicrocredits"`
	Status             string `json:"status" gorm:"size:16;index"`
	RedeemedBy         string `json:"redeemedBy" gorm:"size:64;index"`
	RedeemedAt         string `json:"redeemedAt" gorm:"size:64"`
	RedeemedIP         string `json:"redeemedIp" gorm:"size:64"`
	ExpiresAt          string `json:"expiresAt" gorm:"size:64"`
	CreatedAt          string `json:"createdAt" gorm:"size:64"`
}
