package repository

import (
	billingdto "mfncanvas/internal/modules/billing/dto"

	"gorm.io/gorm"
)

// SettlementEvidence 由任务调用方在账单锁定后提供，计费仅消费业务量。
type SettlementEvidence struct {
	VideoSeconds int64
	Usage        BillingTokenUsage
}
type EvidenceReader func(tx *gorm.DB, order *billingdto.BillingOrder) (SettlementEvidence, error)
