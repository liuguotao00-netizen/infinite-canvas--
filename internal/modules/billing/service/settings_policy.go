package service

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	settingsservice "mfncanvas/internal/modules/settings/service"
)

// loadCreditPolicy 通过 settings 公开能力读取算力策略；仓储不再直连 settings。
func loadCreditPolicy(store *gorm.DB) (billingdto.CreditPolicy, error) {
	if store == nil {
		return billingdto.CreditPolicy{}, errors.New("读取算力策略缺少数据库连接")
	}
	row, found, err := settingsservice.ReadPolicy(store, settingsservice.CreditPolicy)
	if err != nil {
		return billingdto.CreditPolicy{}, err
	}
	if !found || len(row.Value) == 0 {
		return billingdto.CreditPolicy{DefaultMultiplierBPS: 10000, ModelMultiplierBPS: map[string]int64{}}, nil
	}
	var policy billingdto.CreditPolicy
	if err := json.Unmarshal(row.Value, &policy); err != nil {
		return billingdto.CreditPolicy{}, err
	}
	if policy.DefaultMultiplierBPS <= 0 {
		policy.DefaultMultiplierBPS = 10000
	}
	if policy.ModelMultiplierBPS == nil {
		policy.ModelMultiplierBPS = map[string]int64{}
	}
	return policy, nil
}

// CreditPolicyMultiplier 返回模型算力倍率；未配置该模型时回落全局默认倍率。
func CreditPolicyMultiplier(store *gorm.DB, modelKey string) (int64, error) {
	policy, err := GetCreditPolicy(store)
	if err != nil {
		return 0, err
	}
	if value := policy.ModelMultiplierBPS[strings.TrimSpace(modelKey)]; value > 0 {
		return value, nil
	}
	return policy.DefaultMultiplierBPS, nil
}

func saveCreditPolicy(store *gorm.DB, policy billingdto.CreditPolicy) error {
	if store == nil {
		return errors.New("保存算力策略缺少数据库连接")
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
	return settingsservice.WritePolicy(store, settingsservice.CreditPolicy, raw, time.Now().UTC().Format(time.RFC3339))
}

func loadBillingAutoRefundSetting(store *gorm.DB) (billingdto.BillingAutoRefundSetting, error) {
	if store == nil {
		return billingdto.BillingAutoRefundSetting{}, errors.New("读取自动退回配置缺少数据库连接")
	}
	row, found, err := settingsservice.ReadPolicy(store, settingsservice.AutoRefund)
	if err != nil {
		return billingdto.BillingAutoRefundSetting{}, err
	}
	if !found {
		return billingdto.BillingAutoRefundSetting{}, nil
	}
	var setting billingdto.BillingAutoRefundSetting
	if len(row.Value) > 0 && json.Unmarshal(row.Value, &setting) != nil {
		return billingdto.BillingAutoRefundSetting{}, errors.New("自动退回配置格式无效")
	}
	if row.UpdatedAt != "" {
		setting.UpdatedAt = row.UpdatedAt
	}
	return setting, nil
}

func saveBillingAutoRefundSetting(store *gorm.DB, setting billingdto.BillingAutoRefundSetting) error {
	if store == nil {
		return errors.New("保存自动退回配置缺少数据库连接")
	}
	raw, err := json.Marshal(billingdto.BillingAutoRefundSetting{Enabled: setting.Enabled})
	if err != nil {
		return err
	}
	return settingsservice.WritePolicy(store, settingsservice.AutoRefund, raw, time.Now().UTC().Format(time.RFC3339))
}
