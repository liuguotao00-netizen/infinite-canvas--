package service

import (
	"gorm.io/gorm"
)

func BillingAutoRefundEnabled(store *gorm.DB) (bool, error) {
	setting, err := loadBillingAutoRefundSetting(store)
	if err != nil {
		return false, err
	}
	return setting.Enabled, nil
}
