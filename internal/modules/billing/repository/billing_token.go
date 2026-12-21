package repository

import (
	"errors"
	"fmt"
	billingdto "mfncanvas/internal/modules/billing/dto"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/billingrules"
)

var ErrBillingUsageUnavailable = errors.New("billing usage unavailable")

type BillingTokenUsage struct {
	InputTokens      int64
	OutputTokens     int64
	CachedTokens     int64
	CacheWriteTokens int64
	Available        bool
}

func (store *Store) tokenSettlementUsage(order *billingdto.BillingOrder, fallback BillingTokenUsage) (BillingTokenUsage, string, error) {
	if order == nil {
		return BillingTokenUsage{}, "", ErrBillingUsageUnavailable
	}
	usage := BillingTokenUsage{
		InputTokens: order.InputTokens, OutputTokens: order.OutputTokens,
		CachedTokens: order.CachedTokens, CacheWriteTokens: order.CacheWriteTokens,
		Available: order.UsageAvailable,
	}
	if !usage.Available || (order.Capability == "video" && usage.OutputTokens <= 0) {
		if fallback.Available {
			usage = fallback
		}
	}
	if order.Capability == "video" {
		if usage.Available && usage.OutputTokens > 0 {
			return BillingTokenUsage{OutputTokens: usage.OutputTokens, Available: true}, billingrules.UsageSourceProvider, nil
		}
		if order.VideoFormulaTokens > 0 {
			return BillingTokenUsage{OutputTokens: order.VideoFormulaTokens, Available: true}, billingrules.UsageSourceVideoFormula, nil
		}
		return usage, billingrules.UsageSourceProvider, ErrBillingUsageUnavailable
	}
	if !usage.Available {
		return usage, billingrules.UsageSourceProvider, ErrBillingUsageUnavailable
	}
	return usage, billingrules.UsageSourceProvider, nil
}

func tokenUsageAmount(order *billingdto.BillingOrder, usage BillingTokenUsage) (actual int64, priceRule int, err error) {
	if order == nil || !usage.Available {
		return 0, 0, ErrBillingUsageUnavailable
	}
	if usage.InputTokens < 0 || usage.OutputTokens < 0 || usage.CachedTokens < 0 || usage.CacheWriteTokens < 0 {
		return 0, 0, errors.New("invalid token usage amount")
	}
	if order.Capability == "video" && usage.OutputTokens <= 0 {
		return 0, 0, ErrBillingUsageUnavailable
	}
	prices, rule, err := order.TokenPrices(usage.InputTokens)
	if err != nil {
		return 0, 0, err
	}
	terms := []kernel.TokenBillingTerm{{Tokens: usage.OutputTokens, PriceMicrocredits: prices.Output}}
	if order.Capability != "video" {
		plain := usage.InputTokens - usage.CachedTokens - usage.CacheWriteTokens
		if plain < 0 {
			plain = 0
		}
		terms = append(terms,
			kernel.TokenBillingTerm{Tokens: plain, PriceMicrocredits: prices.Input},
			kernel.TokenBillingTerm{Tokens: usage.CachedTokens, PriceMicrocredits: prices.Cached},
			kernel.TokenBillingTerm{Tokens: usage.CacheWriteTokens, PriceMicrocredits: prices.CacheWrite},
		)
	}
	amount, err := kernel.TokenBillingAmount(order.MultiplierBasisPoints, terms...)
	if err != nil {
		return 0, 0, fmt.Errorf("invalid token usage amount: %w", err)
	}
	return amount, rule, nil
}

func tokenConsumeNote(order *billingdto.BillingOrder, rule int, source string) string {
	note := "账单结算 " + order.ModelKey
	if rule > 0 {
		note = fmt.Sprintf("按分时与上下文价格第 %d 条结算；%s", rule, note)
	}
	if source == billingrules.UsageSourceVideoFormula {
		note = "按提交时的视频 Token 公式快照结算；" + note
	}
	return note
}
