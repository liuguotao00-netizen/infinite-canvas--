package service

import "mfncanvas/internal/repository"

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
