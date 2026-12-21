package auth

// HTTP 边界保留原始字段与序列化约定，不携带持久化标签。

type AuthSession struct {
	Token        string   `json:"token"`
	RefreshToken string   `json:"refreshToken"`
	ExpiresIn    int64    `json:"expiresIn"`
	User         AuthUser `json:"user"`
}

type CreditLedgerList struct {
	Items []CreditLedgerEntry `json:"items"`
	Total int                 `json:"total"`
}

type CreditLedgerEntry struct {
	ID                         string           `json:"id"`
	AccountID                  string           `json:"accountId"`
	UserID                     string           `json:"userId"`
	TeamID                     string           `json:"teamId,omitempty"`
	MembershipID               string           `json:"membershipId,omitempty"`
	TransferID                 string           `json:"transferId,omitempty"`
	Type                       CreditLedgerType `json:"type"`
	AmountMicrocredits         int64            `json:"amountMicrocredits"`
	AvailableDeltaMicrocredits int64            `json:"availableDeltaMicrocredits"`
	ReservedDeltaMicrocredits  int64            `json:"reservedDeltaMicrocredits"`
	AvailableAfterMicrocredits int64            `json:"availableAfterMicrocredits"`
	ReservedAfterMicrocredits  int64            `json:"reservedAfterMicrocredits"`
	BillingOrderID             string           `json:"billingOrderId,omitempty"`
	PaymentOrderID             string           `json:"paymentOrderId,omitempty"`
	RedeemCodeID               string           `json:"redeemCodeId,omitempty"`
	ActorUserID                string           `json:"actorUserId,omitempty"`
	Model                      string           `json:"model,omitempty"`
	ChannelID                  string           `json:"channelId,omitempty"`
	Scene                      string           `json:"scene,omitempty"`
	Pool                       string           `json:"pool,omitempty"`
	ReferenceKey               *string          `json:"referenceKey,omitempty"`
	Note                       string           `json:"note,omitempty"`
	CreatedAt                  string           `json:"createdAt"`
	Amount                     float64          `json:"amount"`
	Balance                    float64          `json:"balance"`
	BalanceMicrocredits        int64            `json:"balanceMicrocredits"`
	UserDisplayName            string           `json:"userDisplayName,omitempty"`
	BillingStatus              string           `json:"billingStatus,omitempty"`
	ReservedMicrocredits       int64            `json:"reservedMicrocredits,omitempty"`
	ChargedMicrocredits        int64            `json:"chargedMicrocredits,omitempty"`
	RefundedMicrocredits       int64            `json:"refundedMicrocredits,omitempty"`
}

type CreditLedgerType string
