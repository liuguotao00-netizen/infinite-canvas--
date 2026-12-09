package service

import (
	"errors"
	"strings"

	"mfncanvas/model"
	"mfncanvas/repository"
)

func guessLogicalCapability(modelKey string) string {
	lower := strings.ToLower(modelKey)
	switch {
	case strings.HasPrefix(lower, "workflow:"):
		return "workflow"
	case strings.Contains(lower, "video"):
		return "video"
	case strings.Contains(lower, "audio") || strings.Contains(lower, "tts"):
		return "audio"
	case strings.Contains(lower, "image") || strings.Contains(lower, "dall") || strings.Contains(lower, "seedream") || strings.Contains(lower, "flux"):
		return "image"
	default:
		return "text"
	}
}

// SyncLogicalModelsFromChannels 把渠道已拉取的模型/工作流补进模型管理（仅创建缺失项，不改已有价格）。
func SyncLogicalModelsFromChannels() (int, error) {
	settings, err := repository.GetSettings()
	if err != nil {
		return 0, err
	}
	settings = normalizeSettings(settings)
	existing, err := repository.ListLogicalModels(true)
	if err != nil {
		return 0, err
	}
	seen := map[string]bool{}
	for _, item := range existing {
		seen[strings.TrimSpace(item.ModelKey)] = true
	}
	keys := make([]string, 0, 64)
	add := func(key string) {
		key = strings.TrimSpace(key)
		if key == "" || seen[key] {
			return
		}
		seen[key] = true
		keys = append(keys, key)
	}
	for _, channel := range settings.Private.Channels {
		for _, name := range channel.Models {
			add(name)
		}
		if !isWorkflowChannelProtocol(channel.Protocol) {
			continue
		}
		for _, entry := range channel.Workflows {
			if !entry.Enabled || entry.Provider != channel.Protocol {
				continue
			}
			add(workflowBillingName(WorkflowRef{
				Scope: "system", ChannelID: channel.ID, Kind: entry.Kind, WorkflowID: entry.WorkflowID,
			}))
		}
	}
	for _, name := range settings.Public.ModelChannel.AvailableModels {
		add(name)
	}
	created := 0
	for _, key := range keys {
		item := model.LogicalModel{
			ModelKey:      key,
			DisplayName:   key,
			Capability:    guessLogicalCapability(key),
			PriceCurrency: model.PriceCurrencyCredits,
			BillingMode:   model.BillingModeFixedRequest,
			Enabled:       true,
			PriceTiers: []model.ModelPriceTier{{
				Name:            "默认",
				BillingMode:     model.BillingModeFixedRequest,
				PriceConfigured: false,
				Enabled:         true,
			}},
		}
		if err := repository.SaveLogicalModel(&item); err != nil {
			return created, err
		}
		created++
	}
	return created, nil
}

func ListLogicalModels(includeDisabled bool) ([]model.LogicalModel, error) {
	return repository.ListLogicalModels(includeDisabled)
}

func GetLogicalModel(id string) (*model.LogicalModel, error) {
	return repository.GetLogicalModelByID(strings.TrimSpace(id))
}

func SaveLogicalModel(item model.LogicalModel) (*model.LogicalModel, error) {
	item.ModelKey = strings.TrimSpace(item.ModelKey)
	if item.ModelKey == "" {
		return nil, errors.New("模型标识不能为空")
	}
	if item.DisplayName == "" {
		item.DisplayName = item.ModelKey
	}
	currency, err := normalizePriceCurrency(item.PriceCurrency)
	if err != nil {
		return nil, err
	}
	item.PriceCurrency = currency
	if item.BillingMode == "" {
		item.BillingMode = model.BillingModeFixedRequest
	}
	for i := range item.PriceTiers {
		tier := &item.PriceTiers[i]
		if tier.BillingMode == "" {
			tier.BillingMode = item.BillingMode
		}
		if tier.UnitPriceMicrocredits > 0 || tier.ImagePricing != nil || tier.OutputTokenPriceMicrocredits > 0 {
			tier.PriceConfigured = true
		}
		if !tier.Enabled && tier.ID == "" {
			tier.Enabled = true
		}
	}
	if err := repository.SaveLogicalModel(&item); err != nil {
		return nil, err
	}
	return repository.GetLogicalModelByID(item.ID)
}

func DeleteLogicalModel(id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return errors.New("模型 ID 无效")
	}
	return repository.DeleteLogicalModel(id)
}

func GetCreditPolicy() (model.CreditPolicy, error) {
	return repository.GetCreditPolicy()
}

func SaveCreditPolicy(policy model.CreditPolicy) (model.CreditPolicy, error) {
	if policy.DefaultMultiplierBPS <= 0 {
		policy.DefaultMultiplierBPS = 10000
	}
	if policy.ModelMultiplierBPS == nil {
		policy.ModelMultiplierBPS = map[string]int64{}
	}
	if err := repository.SaveCreditPolicy(policy); err != nil {
		return model.CreditPolicy{}, err
	}
	return repository.GetCreditPolicy()
}

func AdminFinanceKPI(limit int) (map[string]any, error) {
	if limit <= 0 {
		limit = 5000
	}
	orders, err := repository.ListSettledBillingOrders(limit)
	if err != nil {
		return nil, err
	}
	return FinanceKPIFromOrders(orders), nil
}
