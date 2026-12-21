// 本文件定义该 handler 子包专用的显式响应 DTO，避免跨包暴露未导出类型并防止响应字段漂移。
package payment

import (
	paymentsvc "mfncanvas/internal/modules/payment/service"
)

type paymentReconciliationRunsResponse struct {
	Runs     []paymentsvc.PaymentReconcileRunView `json:"runs"`
	Total    int64                                `json:"total"`
	Page     int                                  `json:"page"`
	PageSize int                                  `json:"pageSize"`
}

type paymentReconciliationItemsResponse struct {
	Run      paymentsvc.PaymentReconcileRunView    `json:"run"`
	Items    []paymentsvc.PaymentReconcileItemView `json:"items"`
	Total    int64                                 `json:"total"`
	Page     int                                   `json:"page"`
	PageSize int                                   `json:"pageSize"`
}
