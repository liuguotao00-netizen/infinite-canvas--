package service

import (
	"strings"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	"mfncanvas/internal/platform/audit"
	"mfncanvas/internal/platform/kernel"
)

// SaveCreditPolicy 在单事务内保存算力策略并强制写入管理员审计；空 actorID 返回 403。
func SaveCreditPolicy(store *gorm.DB, actorID string, policy billingdto.CreditPolicy) (billingdto.CreditPolicy, error) {
	actorID = strings.TrimSpace(actorID)
	if actorID == "" {
		return billingdto.CreditPolicy{}, kernel.NewBusinessError(kernel.ReasonForbidden, "缺少操作者身份")
	}
	var saved billingdto.CreditPolicy
	if err := store.Transaction(func(tx *gorm.DB) error {
		if err := saveCreditPolicy(tx, policy); err != nil {
			return err
		}
		if err := audit.AppendAdminAudit(tx, actorID, "billing.credit_policy.update", "system_setting", "credit_policy", "更新算力策略", nil); err != nil {
			return err
		}
		var err error
		saved, err = loadCreditPolicy(tx)
		return err
	}); err != nil {
		return billingdto.CreditPolicy{}, err
	}
	return saved, nil
}
