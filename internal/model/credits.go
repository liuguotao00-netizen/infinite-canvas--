package model

import "strings"

// CreditScale 1 算力点 = 1_000_000 microcredits（对齐 Yingce）。
const CreditScale int64 = 1_000_000

type CreditPool string

const (
	CreditPoolGeneral CreditPool = "general"
	CreditPoolImage   CreditPool = "image"
	CreditPoolVideo   CreditPool = "video"
)

const (
	CreditAccountPersonal   = "personal"
	CreditAccountTeamPool   = "team_pool"
	CreditAccountTeamMember = "team_member"
)

func PersonalAccountID(userID string) string {
	return CreditAccountPersonal + ":" + strings.TrimSpace(userID)
}

// CreditAccount 算力账户。个人为三池；团队池与成员账户只用通用池。
type CreditAccount struct {
	ID                         string `json:"id" gorm:"primaryKey"`
	Kind                       string `json:"kind" gorm:"size:24;index"`
	UserID                     string `json:"userId" gorm:"index;size:64"`
	TeamID                     string `json:"teamId,omitempty" gorm:"size:64;index"`
	MembershipID               string `json:"membershipId,omitempty" gorm:"size:64;index"`
	AvailableMicrocredits      int64  `json:"availableMicrocredits"`
	ReservedMicrocredits       int64  `json:"reservedMicrocredits"`
	ImageAvailableMicrocredits int64  `json:"imageAvailableMicrocredits"`
	ImageReservedMicrocredits  int64  `json:"imageReservedMicrocredits"`
	VideoAvailableMicrocredits int64  `json:"videoAvailableMicrocredits"`
	VideoReservedMicrocredits  int64  `json:"videoReservedMicrocredits"`
	Version                    int64  `json:"version"`
	CreatedAt                  string `json:"createdAt" gorm:"size:64"`
	UpdatedAt                  string `json:"updatedAt" gorm:"size:64"`
}

// CreditAccountPublic 对外返回的算力账户投影（不含 ID/用户等内部字段）。
type CreditAccountPublic struct {
	AvailableMicrocredits      int64 `json:"availableMicrocredits"`
	ReservedMicrocredits       int64 `json:"reservedMicrocredits"`
	ImageAvailableMicrocredits int64 `json:"imageAvailableMicrocredits"`
	ImageReservedMicrocredits  int64 `json:"imageReservedMicrocredits"`
	VideoAvailableMicrocredits int64 `json:"videoAvailableMicrocredits"`
	VideoReservedMicrocredits  int64 `json:"videoReservedMicrocredits"`
}

func CreditsToMicro(credits float64) int64 {
	if credits <= 0 {
		return 0
	}
	return int64(credits*float64(CreditScale) + 0.5)
}

func MicroToCredits(micro int64) float64 {
	return float64(micro) / float64(CreditScale)
}

func AccountAvailableTotal(account *CreditAccount) int64 {
	if account == nil {
		return 0
	}
	return account.AvailableMicrocredits + account.ImageAvailableMicrocredits + account.VideoAvailableMicrocredits
}

func AccountReservedTotal(account *CreditAccount) int64 {
	if account == nil {
		return 0
	}
	return account.ReservedMicrocredits + account.ImageReservedMicrocredits + account.VideoReservedMicrocredits
}

// FillCreditLedger 写入 available/reserved delta 与 after；AmountMicrocredits 默认取 availableDelta，预扣结算取 reservedDelta。
func FillCreditLedger(entry *CreditLedgerEntry, account *CreditAccount, availableDelta, reservedDelta int64) {
	if entry == nil {
		return
	}
	if entry.AccountID == "" && entry.UserID != "" && entry.TeamID == "" {
		entry.AccountID = "personal:" + entry.UserID
	}
	entry.AvailableDeltaMicrocredits = availableDelta
	entry.ReservedDeltaMicrocredits = reservedDelta
	if entry.AmountMicrocredits == 0 {
		if availableDelta != 0 {
			entry.AmountMicrocredits = availableDelta
		} else {
			entry.AmountMicrocredits = reservedDelta
		}
	}
	entry.Amount = MicroToCredits(entry.AmountMicrocredits)
	if account != nil {
		entry.AvailableAfterMicrocredits = account.AvailableMicrocredits
		entry.ReservedAfterMicrocredits = account.ReservedMicrocredits
		entry.BalanceMicrocredits = account.AvailableMicrocredits
		entry.Balance = MicroToCredits(entry.BalanceMicrocredits)
	}
}
