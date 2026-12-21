package dto

type CreditLedgerType string

const (
	CreditLedgerAdminGrant      CreditLedgerType = "admin_grant"
	CreditLedgerAdminAdjust     CreditLedgerType = "admin_adjustment"
	CreditLedgerConsume         CreditLedgerType = "consume"
	CreditLedgerRefund          CreditLedgerType = "refund"
	CreditLedgerPaymentTopup    CreditLedgerType = "payment_topup"
	CreditLedgerRedeem          CreditLedgerType = "redeem"
	CreditLedgerSignupBonus     CreditLedgerType = "signup_bonus"
	CreditLedgerCheckinBonus    CreditLedgerType = "checkin_bonus"
	CreditLedgerMembershipBonus CreditLedgerType = "membership_bonus"
	CreditLedgerTeamTransfer    CreditLedgerType = "team_transfer"
	CreditLedgerReserve         CreditLedgerType = "reserve"
	CreditLedgerBilling         CreditLedgerType = "billing"
)

// CreditLedgerEntry 对齐影策 credit_ledger_entries；Amount/Balance 仅 API 展示，不落库。
type CreditLedgerEntry struct {
	ID                         string           `json:"id" gorm:"primaryKey;size:64"`
	AccountID                  string           `json:"accountId" gorm:"size:80;index"`
	UserID                     string           `json:"userId" gorm:"size:64;index;index:idx_credit_ledger_user_created,priority:1;index:idx_credit_ledger_user_type,priority:1"`
	TeamID                     string           `json:"teamId,omitempty" gorm:"size:64;index"`
	MembershipID               string           `json:"membershipId,omitempty" gorm:"size:64;index"`
	TransferID                 string           `json:"transferId,omitempty" gorm:"size:64;index"`
	Type                       CreditLedgerType `json:"type" gorm:"size:32;index;index:idx_credit_ledger_user_type,priority:2"`
	AmountMicrocredits         int64            `json:"amountMicrocredits"`
	AvailableDeltaMicrocredits int64            `json:"availableDeltaMicrocredits"`
	ReservedDeltaMicrocredits  int64            `json:"reservedDeltaMicrocredits"`
	AvailableAfterMicrocredits int64            `json:"availableAfterMicrocredits"`
	ReservedAfterMicrocredits  int64            `json:"reservedAfterMicrocredits"`
	BillingOrderID             string           `json:"billingOrderId,omitempty" gorm:"size:64;index"`
	PaymentOrderID             string           `json:"paymentOrderId,omitempty" gorm:"size:64;index"`
	RedeemCodeID               string           `json:"redeemCodeId,omitempty" gorm:"size:64;index"`
	ActorUserID                string           `json:"actorUserId,omitempty" gorm:"size:64;index"`
	Model                      string           `json:"model,omitempty" gorm:"size:120;index"`
	ChannelID                  string           `json:"channelId,omitempty" gorm:"size:64;index"`
	Scene                      string           `json:"scene,omitempty" gorm:"size:80;index"`
	Pool                       string           `json:"pool,omitempty" gorm:"size:16"`
	ReferenceKey               *string          `json:"referenceKey,omitempty" gorm:"size:180;uniqueIndex"`
	Note                       string           `json:"note,omitempty" gorm:"size:500"`
	CreatedAt                  string           `json:"createdAt" gorm:"size:64;index:idx_credit_ledger_user_created,priority:2"`

	Amount              float64 `json:"amount" gorm:"-"`
	Balance             float64 `json:"balance" gorm:"-"`
	BalanceMicrocredits int64   `json:"balanceMicrocredits" gorm:"-"`
	UserDisplayName     string  `json:"userDisplayName,omitempty" gorm:"->;-:migration"`

	BillingStatus        string `json:"billingStatus,omitempty" gorm:"-"`
	ReservedMicrocredits int64  `json:"reservedMicrocredits,omitempty" gorm:"-"`
	ChargedMicrocredits  int64  `json:"chargedMicrocredits,omitempty" gorm:"-"`
	RefundedMicrocredits int64  `json:"refundedMicrocredits,omitempty" gorm:"-"`
}

func (CreditLedgerEntry) TableName() string { return "credit_ledger_entries" }

type CreditLedgerList struct {
	Items []CreditLedgerEntry `json:"items"`
	Total int                 `json:"total"`
}
