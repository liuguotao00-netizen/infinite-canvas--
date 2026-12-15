package model

import (
	"encoding/json"
	"strconv"
	"strings"
)

// CanonicalSKUSelector stores selector values as strings so an API number and its
// textual equivalent cannot create two price rows for the same purchasable SKU.
func CanonicalSKUSelector(raw map[string]string) (map[string]string, string, error) {
	selector := make(map[string]string, len(raw))
	for rawKey, rawValue := range raw {
		key := strings.TrimSpace(rawKey)
		value := strings.TrimSpace(rawValue)
		if key == "" || value == "" {
			continue
		}
		selector[key] = value
	}
	encoded, err := json.Marshal(selector)
	if err != nil {
		return nil, "", err
	}
	return selector, string(encoded), nil
}

func DecodeSKUSelector(raw string) map[string]string {
	selector := map[string]string{}
	if strings.TrimSpace(raw) == "" {
		return selector
	}
	_ = json.Unmarshal([]byte(raw), &selector)
	return selector
}

// ChannelModelPriceTierSelector 返回价档规格选择器（优先内存 Selector，否则解析 SelectorJSON）。
func ChannelModelPriceTierSelector(tier ChannelModelPriceTier) map[string]string {
	if len(tier.Selector) > 0 {
		return tier.Selector
	}
	return DecodeSKUSelector(tier.SelectorJSON)
}

// HydrateChannelModelPriceTier 填充 API 用 selector/selectorKey，并从 selector 回填 legacy 列。
func HydrateChannelModelPriceTier(tier *ChannelModelPriceTier) {
	if tier == nil {
		return
	}
	if len(tier.Selector) == 0 {
		tier.Selector = DecodeSKUSelector(tier.SelectorJSON)
	}
	if strings.TrimSpace(tier.SelectorKey) == "" {
		if _, key, err := CanonicalSKUSelector(tier.Selector); err == nil {
			tier.SelectorKey = key
		}
	}
	if strings.TrimSpace(tier.SelectorJSON) == "" && tier.SelectorKey != "" {
		tier.SelectorJSON = tier.SelectorKey
	}
	if len(tier.Selector) == 0 {
		return
	}
	if strings.TrimSpace(tier.Resolution) == "" || tier.Resolution == "*" {
		if value := strings.TrimSpace(tier.Selector["vquality"]); value != "" && value != "*" {
			tier.Resolution = value
		}
	}
	if tier.VideoSeconds == 0 {
		if value := strings.TrimSpace(tier.Selector["videoSeconds"]); value != "" {
			if seconds, err := strconv.Atoi(value); err == nil {
				tier.VideoSeconds = seconds
			}
		}
	}
}

// HydrateLogicalModelPriceSKU 填充 API 用 selector/selectorKey。
func HydrateLogicalModelPriceSKU(sku *LogicalModelPriceSKU) {
	if sku == nil {
		return
	}
	if len(sku.Selector) == 0 {
		sku.Selector = DecodeSKUSelector(sku.SelectorJSON)
	}
	if strings.TrimSpace(sku.SelectorKey) == "" {
		if _, key, err := CanonicalSKUSelector(sku.Selector); err == nil {
			sku.SelectorKey = key
		}
	}
	if strings.TrimSpace(sku.SelectorJSON) == "" && sku.SelectorKey != "" {
		sku.SelectorJSON = sku.SelectorKey
	}
}
