package dto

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

// PoolInsufficientMessage 返回指定算力池余额不足时对用户展示的稳定文案。
func PoolInsufficientMessage(pool CreditPool) string {
	switch pool {
	case CreditPoolImage:
		return "图片算力不足"
	case CreditPoolVideo:
		return "视频算力不足"
	default:
		return "算力点不足"
	}
}

// CreditAccount 算力账户 DTO。个人为三池；团队池与成员账户只用通用池。
type CreditAccount struct {
	ID                         string `json:"id"`
	Kind                       string `json:"kind"`
	UserID                     string `json:"userId"`
	TeamID                     string `json:"teamId,omitempty"`
	MembershipID               string `json:"membershipId,omitempty"`
	AvailableMicrocredits      int64  `json:"availableMicrocredits"`
	ReservedMicrocredits       int64  `json:"reservedMicrocredits"`
	ImageAvailableMicrocredits int64  `json:"imageAvailableMicrocredits"`
	ImageReservedMicrocredits  int64  `json:"imageReservedMicrocredits"`
	VideoAvailableMicrocredits int64  `json:"videoAvailableMicrocredits"`
	VideoReservedMicrocredits  int64  `json:"videoReservedMicrocredits"`
	Version                    int64  `json:"version"`
	CreatedAt                  string `json:"createdAt"`
	UpdatedAt                  string `json:"updatedAt"`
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

func MicroToCredits(micro int64) float64 {
	return float64(micro) / float64(CreditScale)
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
		avail := account.AvailableMicrocredits
		reserved := account.ReservedMicrocredits
		switch CreditPool(strings.ToLower(strings.TrimSpace(entry.Pool))) {
		case CreditPoolImage:
			avail = account.ImageAvailableMicrocredits
			reserved = account.ImageReservedMicrocredits
		case CreditPoolVideo:
			avail = account.VideoAvailableMicrocredits
			reserved = account.VideoReservedMicrocredits
		}
		entry.AvailableAfterMicrocredits = avail
		entry.ReservedAfterMicrocredits = reserved
		entry.BalanceMicrocredits = avail
		entry.Balance = MicroToCredits(entry.BalanceMicrocredits)
	}
}
