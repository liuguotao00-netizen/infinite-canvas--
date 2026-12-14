package repository

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"mfncanvas/internal/model"
)

func ListLogicalModels(includeDisabled bool) ([]model.LogicalModel, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	tx := db.Preload("PriceTiers", func(db *gorm.DB) *gorm.DB {
		return db.Order("sort_order ASC, created_at ASC")
	}).Order("sort_order ASC, model_key ASC")
	if !includeDisabled {
		tx = tx.Where("enabled = ?", true)
	}
	var items []model.LogicalModel
	if err := tx.Find(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

func GetLogicalModelByKey(modelKey string) (*model.LogicalModel, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var item model.LogicalModel
	err = db.Preload("PriceTiers", func(db *gorm.DB) *gorm.DB {
		return db.Order("sort_order ASC, created_at ASC")
	}).Where("model_key = ?", strings.TrimSpace(modelKey)).First(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}

func GetLogicalModelByID(id string) (*model.LogicalModel, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var item model.LogicalModel
	err = db.Preload("PriceTiers").Where("id = ?", id).First(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}

func SaveLogicalModel(item *model.LogicalModel) error {
	db, err := DB()
	if err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	if item.ID == "" {
		item.ID = "lm-" + uuid.NewString()
		item.CreatedAt = now
	}
	item.UpdatedAt = now
	item.ModelKey = strings.TrimSpace(item.ModelKey)
	if item.PriceCurrency == "" {
		item.PriceCurrency = model.PriceCurrencyCredits
	}
	if item.BillingMode == "" {
		item.BillingMode = model.BillingModeFixedRequest
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if item.PricePolicy != model.PricePolicyUnified {
			if err := tx.Where("model_id = ?", item.ID).Delete(&model.ModelPriceTier{}).Error; err != nil {
				return err
			}
			item.PriceTiers = nil
			return tx.Omit("PriceTiers", "Routes", "CapabilitySpec", "DefaultOptions").Save(item).Error
		}
		if err := tx.Where("model_id = ?", item.ID).Delete(&model.ModelPriceTier{}).Error; err != nil {
			return err
		}
		for i := range item.PriceTiers {
			tier := &item.PriceTiers[i]
			if tier.ID == "" {
				tier.ID = "tier-" + uuid.NewString()
				tier.CreatedAt = now
			}
			tier.ModelID = item.ID
			tier.UpdatedAt = now
		}
		tiers := item.PriceTiers
		item.PriceTiers = nil
		if err := tx.Omit("PriceTiers", "Routes", "CapabilitySpec", "DefaultOptions").Save(item).Error; err != nil {
			return err
		}
		if len(tiers) == 0 {
			return nil
		}
		return tx.Create(&tiers).Error
	})
}

func DeleteLogicalModel(id string) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("model_id = ?", id).Delete(&model.ModelPriceTier{}).Error; err != nil {
			return err
		}
		return tx.Where("id = ?", id).Delete(&model.LogicalModel{}).Error
	})
}

func SaveModelPriceTier(tier *model.ModelPriceTier) error {
	db, err := DB()
	if err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	if tier.ID == "" {
		tier.ID = "tier-" + uuid.NewString()
		tier.CreatedAt = now
	}
	tier.UpdatedAt = now
	if tier.BillingMode == "" {
		tier.BillingMode = model.BillingModeFixedRequest
	}
	return db.Save(tier).Error
}

func DeleteModelPriceTier(id string) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Where("id = ?", id).Delete(&model.ModelPriceTier{}).Error
}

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
