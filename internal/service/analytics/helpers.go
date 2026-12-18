package analytics

import (
	"errors"
	"math/big"
	"sort"
	"strings"
	"mfncanvas/internal/model"
)

func requireAdminAuth(actor model.AuthUser) error {
	if actor.Role != model.UserRoleAdmin {
		return errors.New("权限不足")
	}
	return nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func truncateRunes(value string, max int) string {
	runes := []rune(value)
	if len(runes) <= max {
		return value
	}
	return string(runes[:max])
}

func percentile(values []int64, p float64) int64 {
	if len(values) == 0 {
		return 0
	}
	sorted := append([]int64(nil), values...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	if p <= 0 {
		return sorted[0]
	}
	if p >= 1 {
		return sorted[len(sorted)-1]
	}
	index := int(float64(len(sorted)-1) * p)
	return sorted[index]
}

func estimateCostMicrocredits(order *model.BillingOrder) int64 {
	if order == nil || !order.CostPricing.Configured {
		return 0
	}
	qty := order.CostQuantity
	if qty <= 0 {
		qty = order.Quantity
	}
	if qty <= 0 {
		qty = 1
	}
	unit := order.CostPricing.UnitPriceMicrocredits
	if order.CostBillingMode == model.BillingModeToken && order.CostPricing.OutputTokenPriceMicrocredits > 0 {
		unit = order.CostPricing.OutputTokenPriceMicrocredits
	}
	if unit < 0 || qty < 0 {
		return 0
	}
	if unit == 0 || qty == 0 {
		return 0
	}
	product := new(big.Int).Mul(big.NewInt(unit), big.NewInt(qty))
	product.Mul(product, big.NewInt(10000))
	product.Add(product, big.NewInt(9_999))
	product.Quo(product, big.NewInt(10_000))
	if !product.IsInt64() {
		return 0
	}
	return product.Int64()
}
