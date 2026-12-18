package analytics

import (
	"net/http"
	"strings"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

// EnrichAPICallLog 影策硬切：从响应体（JSON 或 SSE）补全用量与上游 ID，再估算费用。
func EnrichAPICallLog(log *model.ApiCallLog, responseBody []byte) (bool, error) {
	if log == nil {
		return false, nil
	}
	capability := strings.TrimSpace(log.Capability)
	usage := ParseTokenUsageFromResponse(responseBody, capability)
	if usage.Available {
		log.InputTokens = usage.InputTokens
		log.OutputTokens = usage.OutputTokens
		log.CachedTokens = usage.CachedTokens
		log.CacheWriteTokens = usage.CacheWriteTokens
		log.UsageAvailable = true
	}
	if log.ProviderRequestID == "" {
		for _, payload := range ProviderResponsePayloads(responseBody) {
			if id := firstPayloadString(payload, "id", "task_id", "taskId", "request_id"); id != "" {
				log.ProviderRequestID = id
				break
			}
		}
	}
	if log.ProviderStatus == "" {
		for _, payload := range ProviderResponsePayloads(responseBody) {
			if status := firstPayloadString(payload, "status", "task_status", "state"); status != "" {
				log.ProviderStatus = truncateRunes(status, 32)
				break
			}
		}
	}
	if log.MediaCount <= 0 {
		log.MediaCount = countAPICallResponseMedia(responseBody)
	}
	estimateAPICallCost(log)
	return usage.Available, nil
}

// providerRequestIsBillable 只把会新建上游生成的 POST 记为可计费。
// 取消、上传和 cache-* 不产生生成费用；其余方法（GET 回查、DELETE 取消）也不计费。
func ProviderRequestIsBillable(method, requestKind string) bool {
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

func estimateAPICallCost(log *model.ApiCallLog) {
	if log == nil {
		return
	}
	if !log.Billable && !log.UsageAvailable {
		return
	}
	if log.Status == model.ApiCallStatusFailed && !log.UsageAvailable {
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

func countAPICallResponseMedia(responseBody []byte) int {
	count := 0
	for _, payload := range ProviderResponsePayloads(responseBody) {
		for _, key := range []string{"data", "images", "videos", "audios"} {
			if items, ok := payload[key].([]any); ok && len(items) > count {
				count = len(items)
			}
		}
		if output, ok := payload["output"].(map[string]any); ok {
			if items, ok := output["images"].([]any); ok && len(items) > count {
				count = len(items)
			}
			if items, ok := output["videos"].([]any); ok && len(items) > count {
				count = len(items)
			}
		}
	}
	return count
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
