package service

import (
	"net/http"
	"strings"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

// EnrichAPICallLog 影策硬切：从响应体（JSON 或 SSE）补全用量与上游 ID，再估算费用。
func EnrichAICallLog(log *model.AICallLog, responseBody []byte, capability string) {
	if log == nil {
		return
	}
	capability = firstNonEmpty(strings.TrimSpace(capability), strings.TrimSpace(log.Capability))
	log.Capability = capability
	usage := ParseTokenUsageFromResponse(responseBody, capability)
	if usage.Available {
		log.InputTokens = usage.InputTokens
		log.OutputTokens = usage.OutputTokens
		log.CachedTokens = usage.CachedTokens
		log.CacheWriteTokens = usage.CacheWriteTokens
		log.UsageAvailable = true
	}
	if log.ProviderRequestID == "" {
		for _, payload := range providerResponsePayloads(responseBody) {
			if id := firstPayloadString(payload, "id", "task_id", "taskId", "request_id"); id != "" {
				log.ProviderRequestID = id
				break
			}
		}
	}
	estimateAICallCost(log)
}

// providerRequestIsBillable 只把会新建上游生成的 POST 记为可计费。
// 取消、上传和 cache-* 不产生生成费用；其余方法（GET 回查、DELETE 取消）也不计费。
func providerRequestIsBillable(method, requestKind string) bool {
	if !strings.EqualFold(strings.TrimSpace(method), http.MethodPost) {
		return false
	}
	kind := strings.ToLower(strings.TrimSpace(requestKind))
	switch {
	case kind == "cancel", kind == "upload", strings.HasPrefix(kind, "cache-"):
		return false
	default:
		return true
	}
}

func estimateAICallCost(log *model.AICallLog) {
	if log == nil {
		return
	}
	if !log.Billable && !log.UsageAvailable {
		return
	}
	if log.Status == model.AICallStatusFailed && !log.UsageAvailable {
		return
	}
	channelID := strings.TrimSpace(log.ChannelID)
	modelKey := strings.TrimSpace(log.Model)
	if channelID == "" || modelKey == "" {
		return
	}
	row, found, err := repository.GetChannelModel(channelID, modelKey)
	if err != nil || !found {
		return
	}
	if err := repository.AttachChannelModelPriceTiers(&row); err != nil {
		return
	}
	tiers := row.PriceTiers
	if len(tiers) == 0 {
		return
	}
	tier := tiers[0]
	for _, candidate := range tiers {
		if candidate.Enabled && candidate.PriceConfigured {
			tier = candidate
			break
		}
	}
	if !tier.Enabled || !tier.PriceConfigured {
		return
	}
	var cost int64
	if log.Billable {
		cost = tier.UnitPriceMicrocredits
	}
	if log.UsageAvailable {
		cost += log.InputTokens * tier.InputTokenPriceMicrocredits / 1_000_000
		cost += log.OutputTokens * tier.OutputTokenPriceMicrocredits / 1_000_000
		cost += log.CachedTokens * tier.CachedTokenPriceMicrocredits / 1_000_000
		cost += log.CacheWriteTokens * tier.CacheWriteTokenPriceMicrocredits / 1_000_000
	}
	log.EstimatedCostMicros = cost
	log.CostAvailable = true
	log.Currency = firstNonEmpty(strings.TrimSpace(row.PriceCurrency), "credits")
}

func firstPayloadString(payload map[string]any, keys ...string) string {
	for _, key := range keys {
		if value, ok := payload[key]; ok {
			if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}
	return ""
}
