package service

import (
	paymentrepository "mfncanvas/internal/modules/payment/repository"

	gorm "gorm.io/gorm"

	kernel "mfncanvas/internal/platform/kernel"
)

func AdminListPaymentReconciliationRuns(store *gorm.DB, q kernel.Query) ([]PaymentReconcileRunView, int64, error) {
	q.Method = "trade_bill"
	rows, total, err := paymentrepository.NewStore(store).ListPaymentReconciliationRunsFiltered(q)
	if err != nil {
		return nil, 0, err
	}
	out := make([]PaymentReconcileRunView, 0, len(rows))
	for _, row := range rows {
		out = append(out, MarshalPaymentReconciliationRun(row))
	}
	return out, total, nil
}
