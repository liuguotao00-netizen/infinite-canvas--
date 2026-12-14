package service

import (
	"encoding/json"
	"math"
	"strings"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

// ReferenceVideoUsage 描述一次视频请求中的参考视频（用于报价/预授权）。
type ReferenceVideoUsage struct {
	Count             int64
	Seconds           int64 // 参考视频总秒数（毫秒向上取整）
	AllDurationsKnown bool
}

// ReferenceVideoUsageFromInput 从 create_task / 工作流 input 解析参考视频时长。
func ReferenceVideoUsageFromInput(input map[string]any) ReferenceVideoUsage {
	if input == nil {
		return ReferenceVideoUsage{}
	}
	raw, _ := input["referenceVideos"].([]any)
	if len(raw) == 0 {
		return ReferenceVideoUsage{}
	}
	return referenceVideoUsageFromSlice(raw)
}

func referenceVideoDurationMs(media map[string]any) int64 {
	if media == nil {
		return 0
	}
	if v, ok := media["durationMs"]; ok {
		if ms := parsePositiveInt64(v); ms > 0 {
			return ms
		}
	}
	return 0
}

// ReferenceVideoUsageFromAIBody 从 AI 代理 JSON / multipart 请求解析参考视频。
func ReferenceVideoUsageFromAIBody(body []byte, contentType string) ReferenceVideoUsage {
	contentType = strings.ToLower(strings.TrimSpace(contentType))
	if strings.HasPrefix(contentType, "multipart/form-data") {
		return ReferenceVideoUsage{}
	}
	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil || len(payload) == 0 {
		return ReferenceVideoUsage{}
	}
	if raw, ok := payload["referenceVideos"]; ok {
		switch typed := raw.(type) {
		case []any:
			return referenceVideoUsageFromSlice(typed)
		}
	}
	if inner, ok := payload["input"].(map[string]any); ok {
		if raw, ok := inner["referenceVideos"].([]any); ok {
			return referenceVideoUsageFromSlice(raw)
		}
	}
	return ReferenceVideoUsage{}
}

func referenceVideoUsageFromSlice(raw []any) ReferenceVideoUsage {
	if len(raw) == 0 {
		return ReferenceVideoUsage{}
	}
	usage := ReferenceVideoUsage{Count: int64(len(raw)), AllDurationsKnown: true}
	var totalMs int64
	for _, item := range raw {
		media, _ := item.(map[string]any)
		ms := referenceVideoDurationMs(media)
		if ms <= 0 {
			usage.AllDurationsKnown = false
			continue
		}
		if ms > math.MaxInt64-totalMs {
			usage.AllDurationsKnown = false
			continue
		}
		totalMs += ms
	}
	if usage.AllDurationsKnown {
		usage.Seconds = (totalMs + 999) / 1000
	}
	return usage
}

func validateReferenceVideoUsageForReserve(enabled bool, usage ReferenceVideoUsage) error {
	if !enabled || usage.Count <= 0 {
		return nil
	}
	if !usage.AllDurationsKnown {
		return BadAuthRequest("参考视频时长无法确认，暂不能按参考视频计费提交，请确保参考视频已上传并包含时长信息")
	}
	return nil
}

// ValidateReferenceVideoUsageForReserve 预授权前校验参考视频时长（开启参考视频计费时）。
func ValidateReferenceVideoUsageForReserve(cm *model.ChannelModel, usage ReferenceVideoUsage) error {
	if cm == nil {
		return nil
	}
	return validateReferenceVideoUsageForReserve(cm.ReferenceVideoBilling, usage)
}

// ChannelModelForBilling 加载启用中的渠道模型（含价格档），供计费路径使用。
func ChannelModelForBilling(channelID, modelKey string) (*model.ChannelModel, error) {
	row, found, err := repository.GetChannelModel(strings.TrimSpace(channelID), strings.TrimSpace(modelKey))
	if err != nil {
		return nil, err
	}
	if !found || !row.Enabled {
		return nil, BadAuthRequest("渠道模型未启用")
	}
	if err := repository.AttachChannelModelPriceTiers(&row); err != nil {
		return nil, err
	}
	return &row, nil
}

func referenceVideoBilled(cm *model.ChannelModel, billingMode string, count int64) bool {
	if cm == nil || count <= 0 || !cm.ReferenceVideoBilling {
		return false
	}
	switch billingMode {
	case model.BillingModePerSecond, model.BillingModeToken:
		return true
	default:
		return false
	}
}

func applyReferenceVideoModelTierPrices(tier *model.ModelPriceTier, billingMode string) *model.ModelPriceTier {
	if tier == nil {
		return tier
	}
	priced := *tier
	switch billingMode {
	case model.BillingModePerSecond:
		priced.UnitPriceMicrocredits = tier.ReferenceVideoUnitPriceMicrocredits
		cost := priced.CostPricing
		cost.UnitPriceMicrocredits = tier.CostPricing.ReferenceVideoUnitPriceMicrocredits
		priced.CostPricing = cost
	case model.BillingModeToken:
		priced.OutputTokenPriceMicrocredits = tier.ReferenceVideoOutputTokenPriceMicrocredits
		cost := priced.CostPricing
		cost.OutputTokenPriceMicrocredits = tier.CostPricing.ReferenceVideoOutputTokenPriceMicrocredits
		priced.CostPricing = cost
	}
	return &priced
}

