package repository

import billingdto "mfncanvas/internal/modules/billing/dto"

func BillingOrderSettlementUpdates(order *billingdto.BillingOrder, now string) map[string]any {
	if order == nil {
		return nil
	}
	return map[string]any{
		"status":                       order.Status,
		"actual_amount_microcredits":   order.ActualAmountMicrocredits,
		"refunded_amount_microcredits": order.RefundedAmountMicrocredits,
		"uncapped_amount_microcredits": order.UncappedAmountMicrocredits,
		"quantity":                     order.Quantity,
		"business_quantity":            order.BusinessQuantity,
		"input_tokens":                 order.InputTokens,
		"output_tokens":                order.OutputTokens,
		"cached_tokens":                order.CachedTokens,
		"cache_write_tokens":           order.CacheWriteTokens,
		"token_price_rule":             order.TokenPriceRule,
		"usage_source":                 order.UsageSource,
		"usage_available":              order.UsageAvailable,
		"image_usage_json":             order.ImageUsageJSON,
		"cost_quantity":                order.CostQuantity,
		"cost_amount_microcredits":     order.CostAmountMicrocredits,
		"provider_request_id":          order.ProviderRequestID,
		"settled_at":                   order.SettledAt,
		"updated_at":                   now,
	}
}

func BillingOrderRefundUpdates(order *billingdto.BillingOrder, note, now string) map[string]any {
	if order == nil {
		return nil
	}
	return map[string]any{
		"status":                       billingdto.BillingStatusRefunded,
		"refunded_amount_microcredits": order.RefundedAmountMicrocredits,
		"note":                         note,
		"refunded_at":                  now,
		"updated_at":                   now,
	}
}
