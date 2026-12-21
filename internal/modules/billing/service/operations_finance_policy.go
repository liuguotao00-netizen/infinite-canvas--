package service

import (
	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
)

func SaveCreditPolicy(store *gorm.DB, policy billingdto.CreditPolicy) (billingdto.CreditPolicy, error) {
	if err := saveCreditPolicy(store, policy); err != nil {
		return billingdto.CreditPolicy{}, err
	}
	return loadCreditPolicy(store)
}
