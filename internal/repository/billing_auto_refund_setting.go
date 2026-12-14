package repository

import (
	"encoding/json"
	"errors"
	"time"

	"gorm.io/gorm"

	"mfncanvas/internal/model"
)

func GetBillingAutoRefundSetting() (model.BillingAutoRefundSetting, error) {
	db, err := DB()
	if err != nil {
		return model.BillingAutoRefundSetting{}, err
	}
	var row model.Setting
	err = db.Where("key = ?", model.SettingKeyBillingAutoRefund).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.BillingAutoRefundSetting{}, nil
	}
	if err != nil {
		return model.BillingAutoRefundSetting{}, err
	}
	var setting model.BillingAutoRefundSetting
	if len(row.Value) > 0 && json.Unmarshal(row.Value, &setting) != nil {
		return model.BillingAutoRefundSetting{}, errors.New("自动退回配置格式无效")
	}
	if row.UpdatedAt != "" {
		setting.UpdatedAt = row.UpdatedAt
	}
	return setting, nil
}

func SaveBillingAutoRefundSetting(setting model.BillingAutoRefundSetting) error {
	db, err := DB()
	if err != nil {
		return err
	}
	raw, err := json.Marshal(model.BillingAutoRefundSetting{Enabled: setting.Enabled})
	if err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	var n int64
	if err := db.Model(&model.Setting{}).Where("key = ?", model.SettingKeyBillingAutoRefund).Count(&n).Error; err != nil {
		return err
	}
	if n == 0 {
		return db.Create(&model.Setting{Key: model.SettingKeyBillingAutoRefund, Value: raw, CreatedAt: now, UpdatedAt: now}).Error
	}
	return db.Model(&model.Setting{}).Where("key = ?", model.SettingKeyBillingAutoRefund).Updates(map[string]any{
		"value": raw, "updated_at": now,
	}).Error
}