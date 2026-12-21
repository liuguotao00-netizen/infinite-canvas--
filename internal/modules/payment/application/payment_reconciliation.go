package application

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"gorm.io/gorm"

	paymentdto "mfncanvas/internal/modules/payment/dto"
	paymentrepository "mfncanvas/internal/modules/payment/repository"
	paymentsvc "mfncanvas/internal/modules/payment/service"
	payment "mfncanvas/internal/modules/payment/service/gateway"
	kernel "mfncanvas/internal/platform/kernel"
)

// AdminRunPaymentTradeBillReconciliationContext 使用请求 ctx 执行对账（外部账单下载继承取消/超时）。
func (svc Service) AdminRunPaymentTradeBillReconciliationContext(ctx context.Context, req paymentsvc.RunPaymentReconciliationRequest) (*paymentdto.PaymentReconciliationRun, error) {
	store := svc.store
	opCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	return svc.runPaymentTradeBillReconciliation(store, opCtx, strings.TrimSpace(req.ProviderID), strings.TrimSpace(req.BillDate))
}

func (svc Service) runPaymentTradeBillReconciliation(store *gorm.DB, ctx context.Context, providerID, billDateValue string) (*paymentdto.PaymentReconciliationRun, error) {
	if providerID == "" {
		return nil, paymentUserError(paymentSafe("请选择支付渠道"))
	}
	billDate, err := paymentsvc.ParsePaymentBillDate(billDateValue)
	if err != nil {
		return nil, paymentUserError(err)
	}
	registry, err := svc.paymentRegistry()
	if err != nil {
		return nil, err
	}
	provider, ok := registry.Get(providerID)
	if !ok {
		return nil, paymentUserError(paymentSafe("未知支付渠道"))
	}
	cfg, err := paymentrepository.NewStore(store).LatestPaymentProviderConfig(providerID)
	if err != nil {
		return nil, err
	}
	if cfg == nil || strings.TrimSpace(cfg.ConfigCipher) == "" {
		return nil, paymentUserError(paymentSafe("支付渠道尚未配置"))
	}
	values, err := payment.ParseConfigCipher(cfg.ConfigCipher)
	if err != nil {
		return nil, paymentUserError(err)
	}
	if err := provider.ValidateConfig(values); err != nil {
		return nil, paymentUserError(err)
	}

	started := kernel.Now()
	run := &paymentdto.PaymentReconciliationRun{
		ID: kernel.PrefixedID("prr"), ProviderID: providerID, ConfigID: cfg.ID, BillDate: billDateValue,
		Kind: "trade_bill", Status: "running", StartedAt: started, CreatedAt: started,
	}
	if err := paymentrepository.NewStore(store).CreatePaymentReconciliationRun(run, nil); err != nil {
		return nil, err
	}

	start := billDate.In(paymentsvc.PaymentBillLocation)
	end := start.AddDate(0, 0, 1)
	localCredited, err := paymentrepository.NewStore(store).ListCreditedPaymentOrdersBetween(
		providerID, start.UTC().Format(time.RFC3339), end.UTC().Format(time.RFC3339),
	)
	if err != nil {
		return failPaymentReconciliation(store, run, err)
	}
	records, err := provider.DownloadTradeBill(ctx, values, billDate)
	if errors.Is(err, payment.ErrTradeBillNotFound) && len(localCredited) == 0 {
		records = []payment.BillRecord{}
		err = nil
	}
	if err != nil {
		return failPaymentReconciliation(store, run, err)
	}

	items, matched, recovered, failed, err := svc.comparePaymentTradeBill(store, ctx, run, billDate, records, localCredited)
	if err != nil {
		return failPaymentReconciliation(store, run, err)
	}
	run.Scanned = len(records)
	run.MatchItems = matched
	run.RecoveredItems = recovered
	run.Failed = failed
	run.Paid = recovered
	run.Status = "completed"
	run.CompletedAt = kernel.Now()
	if err := paymentrepository.NewStore(store).CompletePaymentReconciliationRun(run, items); err != nil {
		return failPaymentReconciliation(store, run, err)
	}
	return run, nil
}

func (svc Service) comparePaymentTradeBill(store *gorm.DB,
	ctx context.Context, run *paymentdto.PaymentReconciliationRun,
	billDate time.Time, records []payment.BillRecord, localCredited []paymentdto.PaymentOrder,
) ([]paymentdto.PaymentReconciliationItem, int, int, int, error) {
	items := make([]paymentdto.PaymentReconciliationItem, 0, len(records)+len(localCredited))
	seen := make(map[string]struct{}, len(records))
	matched, recovered, failed := 0, 0, 0
	for _, record := range records {
		merchantOrderNo := strings.TrimSpace(record.MerchantOrderNo)
		if merchantOrderNo == "" {
			continue
		}
		if _, dup := seen[merchantOrderNo]; dup {
			continue
		}
		seen[merchantOrderNo] = struct{}{}
		item := paymentdto.PaymentReconciliationItem{
			ID: kernel.PrefixedID("pri"), RunID: run.ID, ProviderID: run.ProviderID,
			MerchantOrderNo: merchantOrderNo, CreatedAt: kernel.Now(),
		}
		order, ok, err := paymentrepository.NewStore(store).GetPaymentOrderByProviderMerchant(run.ProviderID, merchantOrderNo)
		if err != nil {
			return nil, 0, 0, 0, err
		}
		if !ok {
			item.Result = "local_order_not_found"
			item.Detail = "渠道账单存在成功交易，但本地订单不存在"
			items = append(items, item)
			failed++
			continue
		}
		item.PaymentOrderID = order.ID
		if order.ChargeAmountFen <= 0 || strings.TrimSpace(order.ChargeCurrency) == "" {
			item.Result = "amount_mismatch"
			item.Detail = "本地订单缺少实收金额快照"
			items = append(items, item)
			failed++
			continue
		}
		chargeFen := order.ChargeAmountFen
		chargeCurrency := order.ChargeCurrency
		if record.AmountFen != chargeFen || (record.Currency != "" && record.Currency != chargeCurrency) {
			item.Result = "amount_mismatch"
			item.Detail = fmt.Sprintf("渠道金额 %d %s，本地实收金额 %d %s", record.AmountFen, record.Currency, chargeFen, chargeCurrency)
			items = append(items, item)
			failed++
			continue
		}
		if order.ProviderTradeNo != "" && order.ProviderTradeNo != record.ProviderTradeNo {
			item.Result = "trade_no_mismatch"
			item.Detail = "渠道交易号与本地已记录交易号不一致"
			items = append(items, item)
			failed++
			continue
		}
		if order.Status == paymentdto.PaymentOrderStatusCredited {
			item.Result = "matched"
			items = append(items, item)
			matched++
			continue
		}
		if order.Status == paymentdto.PaymentOrderStatusClosed {
			if fulfillErr := payment.FulfillPaymentOrder(store, merchantOrderNo, record.ProviderTradeNo, "trade-bill:"+run.ID, paymentNotifyPaidAt(record.PaidAt)); fulfillErr != nil {
				item.Result = "credit_failed"
				item.Detail = "登记关单支付异常失败：" + fulfillErr.Error()
				items = append(items, item)
				failed++
				continue
			}
			item.Result = "closed_order_paid"
			item.Detail = "本地订单已关闭但渠道已支付，已登记支付异常待人工处理"
			items = append(items, item)
			failed++
			continue
		}
		pinnedProvider, pinnedConfig, _, pinErr := svc.paymentRuntimeForOrder(store, order)
		if pinErr != nil {
			item.Result = "credit_failed"
			item.Detail = "订单钉住配置不可用：" + pinErr.Error()
			items = append(items, item)
			failed++
			continue
		}
		confirmed, confirmErr := pinnedProvider.QueryOrder(ctx, pinnedConfig, payment.QueryRequest{MerchantOrderNo: merchantOrderNo})
		if confirmErr != nil || !confirmed.Paid || strings.TrimSpace(confirmed.MerchantOrderNo) != merchantOrderNo {
			item.Result = "credit_failed"
			item.Detail = "渠道账单显示已支付，但签名查单未确认"
			items = append(items, item)
			failed++
			continue
		}
		if confirmed.AmountFen != chargeFen || (confirmed.Currency != "" && confirmed.Currency != chargeCurrency) {
			item.Result = "amount_mismatch"
			item.Detail = "签名查单金额与本地实收金额不一致"
			items = append(items, item)
			failed++
			continue
		}
		if strings.TrimSpace(confirmed.ProviderTradeNo) == "" || confirmed.ProviderTradeNo != record.ProviderTradeNo {
			item.Result = "trade_no_mismatch"
			item.Detail = "渠道账单交易号与签名查单交易号不一致"
			items = append(items, item)
			failed++
			continue
		}
		if err := payment.FulfillPaymentOrder(store, merchantOrderNo, confirmed.ProviderTradeNo, "trade-bill:"+run.ID, paymentNotifyPaidAt(confirmed.PaidAt)); err != nil {
			item.Result = "credit_failed"
			item.Detail = "自动补发权益失败：" + err.Error()
			items = append(items, item)
			failed++
			continue
		}
		item.Result = "recovered"
		item.Detail = "已根据渠道账单自动补发权益"
		items = append(items, item)
		recovered++
		_ = billDate
	}
	for _, order := range localCredited {
		if _, ok := seen[order.MerchantOrderNo]; ok {
			continue
		}
		items = append(items, paymentdto.PaymentReconciliationItem{
			ID: kernel.PrefixedID("pri"), RunID: run.ID, ProviderID: run.ProviderID, PaymentOrderID: order.ID,
			MerchantOrderNo: order.MerchantOrderNo, Result: "provider_record_missing",
			Detail: "本地订单已入账，但渠道成功交易账单中未找到对应记录", CreatedAt: kernel.Now(),
		})
		failed++
	}
	return items, matched, recovered, failed, nil
}

func failPaymentReconciliation(store *gorm.DB, run *paymentdto.PaymentReconciliationRun, cause error) (*paymentdto.PaymentReconciliationRun, error) {
	if run != nil {
		run.Status = "failed"
		run.Error = paymentsvc.TruncatePaymentError(cause)
		run.CompletedAt = kernel.Now()
		_ = paymentrepository.NewStore(store).UpdatePaymentReconciliationRun(run)
	}
	return run, paymentUserError(paymentSafe("支付渠道对账失败，请稍后重试"))
}

func (svc Service) maybeRunDailyPaymentReconciliation(store *gorm.DB, ctx context.Context) {
	nowLocal := time.Now().In(paymentsvc.PaymentBillLocation)
	if nowLocal.Hour() < 10 || (nowLocal.Hour() == 10 && nowLocal.Minute() < 15) {
		return
	}
	billDate := nowLocal.AddDate(0, 0, -1).Format("2006-01-02")
	registry, err := svc.paymentRegistry()
	if err != nil {
		return
	}
	for _, desc := range registry.Descriptors() {
		cfg, err := paymentrepository.NewStore(store).LatestPaymentProviderConfig(desc.ID)
		if err != nil || cfg == nil || strings.TrimSpace(cfg.ConfigCipher) == "" {
			continue
		}
		existing, err := paymentrepository.NewStore(store).FindPaymentReconciliationRunByDate(desc.ID, billDate)
		if err != nil {
			continue
		}
		if existing != nil {
			if existing.Status == "completed" {
				continue
			}
			if existing.Status == "running" || existing.Status == "failed" {
				completedAt := existing.CompletedAt
				if completedAt == "" {
					completedAt = existing.StartedAt
				}
				if t, parseErr := time.Parse(time.RFC3339, completedAt); parseErr == nil && t.After(time.Now().Add(-30*time.Minute)) {
					continue
				}
			}
		}
		providerCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		if _, err := svc.runPaymentTradeBillReconciliation(store, providerCtx, desc.ID, billDate); err != nil {
			slog.Warn(fmt.Sprintf("daily payment trade bill reconcile failed: provider=%s err=%v", desc.ID, err))
		}
		cancel()
	}
}
