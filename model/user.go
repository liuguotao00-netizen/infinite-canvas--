package model

type UserRole string

const (
	UserRoleGuest UserRole = "guest"
	UserRoleUser  UserRole = "user"
	UserRoleAdmin UserRole = "admin"
)

type UserStatus string

const (
	UserStatusActive UserStatus = "active"
	UserStatusBan    UserStatus = "ban"
)

// User 系统用户。
type User struct {
	ID                string     `json:"id" gorm:"primaryKey"`
	Username          string     `json:"username" gorm:"size:64;uniqueIndex"`
	Password          string     `json:"password,omitempty" gorm:"size:60"`
	Phone             string     `json:"phone" gorm:"size:32;index"`
	AvatarURL         string     `json:"avatarUrl"`
	Role               UserRole   `json:"role" gorm:"size:32"`
	Credits            float64    `json:"credits" gorm:"-"` // API 投影；持久余额见 CreditAccount
	AllowCustomChannel bool       `json:"allowCustomChannel"`
	UserGroup          string     `json:"userGroup" gorm:"size:40;index"` // 基础组 code；空=default
	MembershipUntil    string     `json:"membershipUntil" gorm:"size:64"` // 会员权益链游标
	WechatID           string     `json:"wechatId" gorm:"size:191"`
	Status             UserStatus `json:"status" gorm:"size:32"`
	LastLoginAt        string     `json:"lastLoginAt" gorm:"size:64"`
	PasswordUpdatedAt  string     `json:"passwordUpdatedAt" gorm:"size:64"`
	Extra              string     `json:"extra" gorm:"type:text"`
	CreatedAt          string     `json:"createdAt" gorm:"size:64"`
	UpdatedAt          string     `json:"updatedAt" gorm:"size:64"`
}

// UserList 用户分页结果。
type UserList struct {
	Items []User `json:"items"`
	Total int    `json:"total"`
}

// AuthUser 用户公开信息。
type AuthUser struct {
	ID                 string          `json:"id"`
	Username           string          `json:"username"`
	PhoneMasked        string          `json:"phoneMasked"`
	AvatarURL          string          `json:"avatarUrl"`
	Role               UserRole        `json:"role"`
	Credits            float64         `json:"credits"`
	AllowCustomChannel bool            `json:"allowCustomChannel"`
	HasPassword        bool            `json:"hasPassword"`
	UserGroup          PublicUserGroup `json:"userGroup"`
	CreatedAt          string          `json:"createdAt"`
	UpdatedAt          string          `json:"updatedAt"`
}

// AuthSession 登录会话信息。
type AuthSession struct {
	Token        string   `json:"token"`
	RefreshToken string   `json:"refreshToken"`
	ExpiresIn    int64    `json:"expiresIn"`
	User         AuthUser `json:"user"`
}

func PublicUser(user User) AuthUser {
	return AuthUser{
		ID:                 user.ID,
		Username:           user.Username,
		PhoneMasked:        MaskPhone(user.Phone),
		AvatarURL:          user.AvatarURL,
		Role:               user.Role,
		Credits:            user.Credits,
		AllowCustomChannel: user.AllowCustomChannel,
		HasPassword:        user.Password != "",
		CreatedAt:          user.CreatedAt,
		UpdatedAt:          user.UpdatedAt,
	}
}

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
	CreditLedgerReserve CreditLedgerType = "reserve"
	CreditLedgerBilling CreditLedgerType = "billing"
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

// MaskPhone 输出 138****8000 形式的脱敏手机号。
func MaskPhone(phone string) string {
	if len(phone) < 7 {
		return phone
	}
	return phone[:3] + "****" + phone[len(phone)-4:]
}
