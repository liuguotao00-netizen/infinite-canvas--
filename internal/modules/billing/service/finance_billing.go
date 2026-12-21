package service

import (
	"errors"

	gorm "gorm.io/gorm"

	billingrepository "mfncanvas/internal/modules/billing/repository"

	billingdto "mfncanvas/internal/modules/billing/dto"
)

// RecordImageBillingUsage 固化图片供应商用量（结算前独立步骤）。
func RecordImageBillingUsage(store *gorm.DB, orderID string, usage *billingdto.ImageBillingUsage) error {
	return billingrepository.NewStore(store).RecordImageBillingUsage(orderID, usage)
}

func IsBillingPriceError(err error) bool {
	return errors.Is(err, ErrModelPriceNotConfigured) || errors.Is(err, ErrGroupFXNotConfigured)
}
