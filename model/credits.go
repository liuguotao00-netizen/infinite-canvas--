package model

// CreditScale 1 算力点 = 1_000_000 microcredits（对齐 Yingce）。
const CreditScale int64 = 1_000_000

type CreditPool string

const (
	CreditPoolGeneral CreditPool = "general"
	CreditPoolImage   CreditPool = "image"
	CreditPoolVideo   CreditPool = "video"
)

// CreditAccount 个人三池算力账户（单位：microcredits）。
type CreditAccount struct {
	ID                         string `json:"id" gorm:"primaryKey"`
	UserID                     string `json:"userId" gorm:"uniqueIndex;size:64"`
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

func CreditsToMicro(credits float64) int64 {
	if credits <= 0 {
		return 0
	}
	return int64(credits*float64(CreditScale) + 0.5)
}

func MicroToCredits(micro int64) float64 {
	return float64(micro) / float64(CreditScale)
}
