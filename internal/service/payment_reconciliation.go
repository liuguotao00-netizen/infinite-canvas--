package service

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
	"mfncanvas/internal/service/payment"
)

var paymentBillLocation = time.FixedZone("Asia/Shanghai", 8*60*60)

type RunPaymentReconciliationRequest struct {
	ProviderID string `json:"providerId"`
	BillDate   string `json:"billDate"`
}

func AdminRunPaymentTradeBillReconciliation(req RunPaymentReconciliationRequest) (*model.PaymentReconciliationRun, error) {
	return runPaymentTradeBillReconciliation(context.Background(), strings.TrimSpace(req.ProviderID), strings.TrimSpace(req.BillDate))
}

func runPaymentTradeBillReconciliation(ctx context.Context, providerID, billDateValue string) (*model.PaymentReconciliationRun, error) {
	if providerID == "" {
		return nil, paymentUserError(errors.New("请选择支付渠道"))
	}
	billDate, err := parsePaymentBillDate(billDateValue)
	if err != nil {
		return nil, paymentUserError(err)
	}
	registry, err := payment.DefaultRegistry()
	if err != nil {
		return nil, err
	}
	provider, ok := registry.Get(providerID)
	if !ok {
		return nil, paymentUserError(errors.New("未知支付渠道"))
	}
	cfg, err := repository.LatestPaymentProviderConfig(providerID)
	if err != nil {
		return nil, err
	}
	if cfg == nil || strings.TrimSpace(cfg.ConfigCipher) == "" {
		return nil, paymentUserError(errors.New("支付渠道尚未配置"))
	}
	values, err := payment.ParseConfigCipher(cfg.ConfigCipher)
	if err != nil {
		return nil, paymentUserError(err)
	}
	if err := provider.ValidateConfig(values); err != nil {
		return nil, paymentUserError(err)
	}

	started := now()
	run := &model.PaymentReconciliationRun{
		ID: newID("prr"), ProviderID: providerID, ConfigID: cfg.ID, BillDate: billDateValue,
		Kind: "trade_bill", Status: "running", StartedAt: started, CreatedAt: started,
	}
	if err := repository.CreatePaymentReconciliationRun(run, nil); err != nil {
		return nil, err
	}

	start := billDate.In(paymentBillLocation)
	end := start.AddDate(0, 0, 1)
	localCredited, err := repository.ListCreditedPaymentOrdersBetween(
		providerID, start.UTC().Format(time.RFC3339), end.UTC().Format(time.RFC3339),
	)
	if err != nil {
		return failPaymentReconciliation(run, err)
	}
	records, err := provider.DownloadTradeBill(ctx, values, billDate)
	if errors.Is(err, payment.ErrTradeBillNotFound) && len(localCredited) == 0 {
		records = []payment.BillRecord{}
		err = nil
	}
	if err != nil {
		return failPaymentReconciliation(run, err)
	}

	items, matched, recovered, failed, err := comparePaymentTradeBill(ctx, run, billDate, records, localCredited)
	if err != nil {
		return failPaymentReconciliation(run, err)
	}
	run.Scanned = len(records)
	run.MatchItems = matched
	run.RecoveredItems = recovered
	run.Failed = failed
	run.Paid = recovered
	run.Status = "completed"
	run.CompletedAt = now()
	if err := repository.UpdatePaymentReconciliationRun(run); err != nil {
		return failPaymentReconciliation(run, err)
	}
	if len(items) > 0 {
		db, dbErr := repository.DB()
		if dbErr != nil {
			return failPaymentReconciliation(run, dbErr)
		}
		if err := db.Create(&items).Error; err != nil {
			return failPaymentReconciliation(run, err)
		}
	}
	return run, nil
}

func comparePaymentTradeBill(
	ctx context.Context, run *model.PaymentReconciliationRun,
	billDate time.Time, records []payment.BillRecord, localCredited []model.PaymentOrder,
) ([]model.PaymentReconciliationItem, int, int, int, error) {
	items := make([]model.PaymentReconciliationItem, 0, len(records)+len(localCredited))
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
		item := model.PaymentReconciliationItem{
			ID: newID("pri"), RunID: run.ID, ProviderID: run.ProviderID,
			MerchantOrderNo: merchantOrderNo, CreatedAt: now(),
		}
		order, ok, err := repository.GetPaymentOrderByProviderMerchant(run.ProviderID, merchantOrderNo)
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
		if order.Status == model.PaymentOrderStatusCredited {
			item.Result = "matched"
			items = append(items, item)
			matched++
			continue
		}
		pinnedProvider, pinnedConfig, _, pinErr := paymentRuntimeForOrder(order)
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
		if err := FulfillPaymentOrder(merchantOrderNo, confirmed.ProviderTradeNo, "trade-bill:"+run.ID, paymentNotifyPaidAt(confirmed.PaidAt)); err != nil {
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
		items = append(items, model.PaymentReconciliationItem{
			ID: newID("pri"), RunID: run.ID, ProviderID: run.ProviderID, PaymentOrderID: order.ID,
			MerchantOrderNo: order.MerchantOrderNo, Result: "provider_record_missing",
			Detail: "本地订单已入账，但渠道成功交易账单中未找到对应记录", CreatedAt: now(),
		})
		failed++
	}
	return items, matched, recovered, failed, nil
}

func failPaymentReconciliation(run *model.PaymentReconciliationRun, cause error) (*model.PaymentReconciliationRun, error) {
	if run != nil {
		run.Status = "failed"
		run.Error = truncatePaymentError(cause)
		run.CompletedAt = now()
		_ = repository.UpdatePaymentReconciliationRun(run)
	}
	return run, paymentUserError(errors.New("支付渠道对账失败，请稍后重试"))
}

func truncatePaymentError(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, payment.ErrTradeBillNotFound) {
		return "TRADE_BILL_NOT_FOUND"
	}
	msg := strings.TrimSpace(err.Error())
	runes := []rune(msg)
	if len(runes) > 1000 {
		return string(runes[:1000])
	}
	return msg
}

func parsePaymentBillDate(value string) (time.Time, error) {
	parsed, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(value), paymentBillLocation)
	if err != nil {
		return time.Time{}, errors.New("账单日期格式必须为 YYYY-MM-DD")
	}
	today := time.Now().In(paymentBillLocation)
	today = time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, paymentBillLocation)
	if !parsed.Before(today) {
		return time.Time{}, errors.New("只能对账昨天及更早的账单")
	}
	if parsed.Before(today.AddDate(0, -3, 0)) {
		return time.Time{}, errors.New("首期仅支持最近三个月的账单对账")
	}
	return parsed, nil
}

func maybeRunDailyPaymentReconciliation(ctx context.Context) {
	nowLocal := time.Now().In(paymentBillLocation)
	if nowLocal.Hour() < 10 || (nowLocal.Hour() == 10 && nowLocal.Minute() < 15) {
		return
	}
	billDate := nowLocal.AddDate(0, 0, -1).Format("2006-01-02")
	registry, err := payment.DefaultRegistry()
	if err != nil {
		return
	}
	for _, desc := range registry.Descriptors() {
		cfg, err := repository.LatestPaymentProviderConfig(desc.ID)
		if err != nil || cfg == nil || strings.TrimSpace(cfg.ConfigCipher) == "" {
			continue
		}
		existing, err := repository.FindPaymentReconciliationRunByDate(desc.ID, billDate)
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
		if _, err := runPaymentTradeBillReconciliation(providerCtx, desc.ID, billDate); err != nil {
			log.Printf("daily payment trade bill reconcile failed: provider=%s err=%v", desc.ID, err)
		}
		cancel()
	}
}
