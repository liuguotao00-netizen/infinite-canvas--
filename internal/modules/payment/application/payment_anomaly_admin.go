package application

import (
	"strings"
	"time"

	"gorm.io/gorm"

	paymentdto "mfncanvas/internal/modules/payment/dto"
	paymentrepository "mfncanvas/internal/modules/payment/repository"
	paymentsvc "mfncanvas/internal/modules/payment/service"
	audit "mfncanvas/internal/platform/audit"
	kernel "mfncanvas/internal/platform/kernel"
)

// AdminListPaymentAnomalies 管理端分页查询支付异常，返回真实总数。
func (svc Service) AdminListPaymentAnomalies(query paymentsvc.PaymentAnomalyQuery) (paymentdto.PaymentAnomalyList, error) {
	status := strings.TrimSpace(query.Status)
	switch status {
	case "", paymentdto.PaymentAnomalyStatusOpen, paymentdto.PaymentAnomalyStatusResolved, paymentdto.PaymentAnomalyStatusIgnored:
	default:
		return paymentdto.PaymentAnomalyList{}, kernel.BadRequest("支付异常状态筛选无效")
	}
	from := strings.TrimSpace(query.From)
	to := strings.TrimSpace(query.To)
	for label, value := range map[string]string{"from": from, "to": to} {
		if value == "" {
			continue
		}
		if _, err := time.Parse("2006-01-02", value); err != nil {
			return paymentdto.PaymentAnomalyList{}, kernel.BadRequest("日期筛选格式必须为 YYYY-MM-DD：" + label)
		}
	}
	if from != "" && to != "" && from > to {
		return paymentdto.PaymentAnomalyList{}, kernel.BadRequest("开始日期不能晚于结束日期")
	}
	page, pageSize := query.Page, query.PageSize
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}
	items, total, err := paymentrepository.NewStore(svc.store).ListPaymentAnomalies(
		status, strings.TrimSpace(query.ProviderID), strings.TrimSpace(query.OrderID), from, to, page, pageSize,
	)
	if err != nil {
		return paymentdto.PaymentAnomalyList{}, err
	}
	if items == nil {
		items = []paymentdto.PaymentAnomaly{}
	}
	return paymentdto.PaymentAnomalyList{Items: items, Total: total, Page: page, PageSize: pageSize}, nil
}

// AdminPaymentAnomaly 管理端支付异常详情。
func (svc Service) AdminPaymentAnomaly(id string) (paymentdto.PaymentAnomaly, error) {
	row, err := paymentrepository.NewStore(svc.store).GetPaymentAnomaly(strings.TrimSpace(id))
	if err != nil {
		return paymentdto.PaymentAnomaly{}, err
	}
	if row == nil {
		return paymentdto.PaymentAnomaly{}, paymentUserError(kernel.NotFound("支付异常不存在"))
	}
	return *row, nil
}

// AdminResolvePaymentAnomaly 人工处理支付异常：仅 open -> resolved|ignored，必须填写备注，CAS + 审计。
func (svc Service) AdminResolvePaymentAnomaly(actorID, id string, request paymentsvc.ResolvePaymentAnomalyRequest) (*paymentdto.PaymentAnomaly, error) {
	id = strings.TrimSpace(id)
	actorID = strings.TrimSpace(actorID)
	status := strings.TrimSpace(request.Status)
	if status != paymentdto.PaymentAnomalyStatusResolved && status != paymentdto.PaymentAnomalyStatusIgnored {
		return nil, kernel.BadRequest("处理状态只能为 resolved 或 ignored")
	}
	resolution := strings.TrimSpace(request.Resolution)
	switch resolution {
	case paymentdto.PaymentAnomalyResolutionManualRefund, paymentdto.PaymentAnomalyResolutionWaived, paymentdto.PaymentAnomalyResolutionOther:
	default:
		return nil, kernel.BadRequest("处理方式只能为 manual_refund、waived 或 other")
	}
	note := strings.TrimSpace(request.ResolutionNote)
	if note == "" {
		return nil, kernel.BadRequest("请填写处理备注")
	}
	if len([]rune(note)) > 1000 {
		return nil, kernel.BadRequest("处理备注不能超过 1000 个字符")
	}
	externalRefundNo := strings.TrimSpace(request.ExternalRefundNo)
	if len(externalRefundNo) > 128 {
		return nil, kernel.BadRequest("外部退款凭证号不能超过 128 个字符")
	}
	if actorID == "" {
		return nil, kernel.Forbidden("权限不足")
	}
	var updated *paymentdto.PaymentAnomaly
	err := svc.store.Transaction(func(tx *gorm.DB) error {
		storeTx := paymentrepository.NewStore(tx)
		row, err := storeTx.GetPaymentAnomaly(id)
		if err != nil {
			return err
		}
		if row == nil {
			return kernel.NotFound("支付异常不存在")
		}
		if row.Status != paymentdto.PaymentAnomalyStatusOpen {
			return kernel.Conflict("支付异常已处理，不能重复处理")
		}
		resolved, err := storeTx.ResolvePaymentAnomalyTx(tx, id, status, resolution, note, externalRefundNo, actorID, time.Now().UTC())
		if err != nil {
			return err
		}
		if !resolved {
			return kernel.Conflict("支付异常已被并发处理，请刷新后重试")
		}
		if err := audit.AppendAdminAudit(tx, actorID, "payment_anomaly.resolve", "payment_anomaly", id, "人工处理支付异常", map[string]any{
			"orderId": row.OrderID, "providerId": row.ProviderID, "kind": row.Kind,
			"status": status, "resolution": resolution, "externalRefundNo": externalRefundNo,
		}); err != nil {
			return err
		}
		fresh, err := storeTx.GetPaymentAnomaly(id)
		if err != nil {
			return err
		}
		if fresh == nil {
			return paymentUserError(kernel.NotFound("支付异常不存在"))
		}
		updated = fresh
		return nil
	})
	if err != nil {
		return nil, err
	}
	return updated, nil
}
