package analytics

import (
	billingdto "mfncanvas/internal/modules/billing/dto"
	usersdto "mfncanvas/internal/modules/users/dto"
	"mfncanvas/internal/platform/kernel"
	"sort"
)

// requireAdminAuth 对非管理员返回 403，避免权限错误被统一映射为 500。
func requireAdminAuth(actor usersdto.Actor) error {
	if actor.Role != "admin" {
		return kernel.Forbidden("权限不足")
	}
	return nil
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

func percentileInt32(values []int32, p float64) int64 {
	if len(values) == 0 {
		return 0
	}
	sorted := append([]int32(nil), values...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	if p <= 0 {
		return int64(sorted[0])
	}
	if p >= 1 {
		return int64(sorted[len(sorted)-1])
	}
	index := int(float64(len(sorted)-1) * p)
	return int64(sorted[index])
}

func estimateCostMicrocredits(order *billingdto.OrderMetric) int64 {
	if order == nil {
		return 0
	}
	return order.CostMicrocredits
}
