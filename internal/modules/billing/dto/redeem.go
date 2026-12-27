package dto

const (
	RedeemCodeUnused   = "unused"
	RedeemCodeRedeemed = "redeemed"
	RedeemCodeDisabled = "disabled"
)

// RedeemBatch 兑换码批次 DTO。
type RedeemBatch struct {
	ID                 string `json:"id"`
	AmountMicrocredits int64  `json:"amountMicrocredits"`
	Count              int    `json:"count"`
	Note               string `json:"note"`
	OnePerUser         bool   `json:"onePerUser"`
	AllowedCapability  string `json:"allowedCapability"` // "" | image | video
	CreatedBy          string `json:"createdBy"`
	CodesCipher        string `json:"-"`
	ExpiresAt          string `json:"expiresAt"`
	CreatedAt          string `json:"createdAt"`

	AvailableCount int `json:"availableCount"`
	RedeemedCount  int `json:"redeemedCount"`
	DisabledCount  int `json:"disabledCount"`
	ExpiredCount   int `json:"expiredCount"`
}
