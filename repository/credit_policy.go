package repository

import (
	"encoding/json"
	"errors"
	"time"

	"mfncanvas/model"

	"gorm.io/gorm"
)

func GetCreditPolicy() (model.CreditPolicy, error) {
	db, err := DB()
	if err != nil {
		return model.CreditPolicy{}, err
	}
	var row model.Setting
	err = db.Where("key = ?", model.SettingKeyCreditPolicy).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.CreditPolicy{DefaultMultiplierBPS: 10000, ModelMultiplierBPS: map[string]int64{}}, nil
	}
	if err != nil {
		return model.CreditPolicy{}, err
	}
	var policy model.CreditPolicy
	if len(row.Value) == 0 {
		return model.CreditPolicy{DefaultMultiplierBPS: 10000, ModelMultiplierBPS: map[string]int64{}}, nil
	}
	if err := json.Unmarshal(row.Value, &policy); err != nil {
		return model.CreditPolicy{}, err
	}
	if policy.DefaultMultiplierBPS <= 0 {
		policy.DefaultMultiplierBPS = 10000
	}
	if policy.ModelMultiplierBPS == nil {
		policy.ModelMultiplierBPS = map[string]int64{}
	}
	return policy, nil
}

func SaveCreditPolicy(policy model.CreditPolicy) error {
	db, err := DB()
	if err != nil {
		return err
	}
	if policy.DefaultMultiplierBPS <= 0 {
		policy.DefaultMultiplierBPS = 10000
	}
	if policy.ModelMultiplierBPS == nil {
		policy.ModelMultiplierBPS = map[string]int64{}
	}
	raw, err := json.Marshal(policy)
	if err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	var n int64
	if err := db.Model(&model.Setting{}).Where("key = ?", model.SettingKeyCreditPolicy).Count(&n).Error; err != nil {
		return err
	}
	if n == 0 {
		return db.Create(&model.Setting{Key: model.SettingKeyCreditPolicy, Value: raw, CreatedAt: now, UpdatedAt: now}).Error
	}
	return db.Model(&model.Setting{}).Where("key = ?", model.SettingKeyCreditPolicy).Updates(map[string]any{
		"value":      json.RawMessage(raw),
		"updated_at": now,
	}).Error
}
