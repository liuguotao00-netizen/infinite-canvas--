package model

// CreditPolicy 全局算力倍率（存 settings key=credit_policy）。
type CreditPolicy struct {
	DefaultMultiplierBPS     int64            `json:"defaultMultiplierBasisPoints"`
	ModelMultiplierBPS       map[string]int64 `json:"modelMultiplierBasisPoints"`
	SignupBonusMicrocredits  int64            `json:"signupBonusMicrocredits,omitempty"`
	CheckinBonusMicrocredits int64            `json:"checkinBonusMicrocredits,omitempty"`
}
