package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"gorm.io/gorm"

	paymentmodel "mfncanvas/internal/modules/payment/model"
	paymentrepository "mfncanvas/internal/modules/payment/repository"
	payment "mfncanvas/internal/modules/payment/service/gateway"
	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/secret"
)

func paymentNotifyPaidAt(paidAt time.Time) string {
	if paidAt.IsZero() {
		return paymentNowUTC()
	}
	return paidAt.UTC().Format(time.RFC3339)
}

// AcceptPaymentNotificationContext 验签后写入收件箱并尝试立即履约；失败由 worker 重试。
func (svc Service) AcceptPaymentNotificationContext(ctx context.Context, providerID, configID string, headers http.Header, rawBody []byte) error {
	store := svc.store
	providerID = strings.TrimSpace(providerID)
	configID = strings.TrimSpace(configID)
	registry, err := svc.paymentRegistry()
	if err != nil {
		return err
	}
	provider, ok := registry.Get(providerID)
	if !ok {
		return errors.New("未知支付通知渠道")
	}
	cfgRow, err := paymentrepository.NewStore(store).GetPaymentProviderConfig(configID)
	if err != nil {
		return err
	}
	if cfgRow == nil || cfgRow.ProviderID != providerID {
		return errors.New("支付通知配置版本不存在")
	}
	config, err := payment.ParseConfigCipher(cfgRow.ConfigCipher)
	if err != nil {
		return err
	}
	verifyCtx, cancelVerify := context.WithTimeout(ctx, paymentQueryTimeout)
	notice, err := provider.VerifyNotification(verifyCtx, config, headers, rawBody)
	cancelVerify()
	if err != nil {
		return err
	}
	if !notice.Paid {
		// 验签通过的非成功通知（如支付宝 TRADE_CLOSED / WAIT_BUYER_PAY）记录收件箱与日志后返回 nil，
		// 供 HTTP 回调应答渠道要求的 200 success，避免返回 400 引发渠道重试风暴；
		// 持久化失败必须向上返回错误，严禁静默吞错。
		if err := recordNonPaidNotification(store, providerID, cfgRow.ID, notice, rawBody); err != nil {
			slog.Warn("record non-paid payment notification failed",
				"providerId", providerID,
				"configId", cfgRow.ID,
				"merchantOrderNo", strings.TrimSpace(notice.MerchantOrderNo),
				"err", err,
			)
			return err
		}
		return nil
	}
	order, ok, err := paymentrepository.NewStore(store).GetPaymentOrderByProviderMerchant(providerID, notice.MerchantOrderNo)
	if err != nil || !ok || order.ProviderConfigID != cfgRow.ID {
		return errors.New("支付通知订单不存在或配置版本不匹配")
	}
	// 回调也必须遵守订单钉住的配置版本与插件版本，不得借当前运行插件静默切换履约逻辑。
	if order.ProviderConfigVersion <= 0 || order.ProviderConfigVersion != cfgRow.Version ||
		strings.TrimSpace(order.ConfigVersion) == "" || order.ConfigVersion != cfgRow.ConfigDigest {
		return errors.New("支付通知订单配置版本不匹配")
	}
	desc := provider.Descriptor()
	if strings.TrimSpace(order.PluginID) == "" || strings.TrimSpace(order.PluginVersion) == "" ||
		strings.TrimSpace(cfgRow.PluginID) != strings.TrimSpace(order.PluginID) ||
		strings.TrimSpace(cfgRow.PluginVersion) != strings.TrimSpace(order.PluginVersion) ||
		strings.TrimSpace(desc.PluginID) != strings.TrimSpace(order.PluginID) ||
		strings.TrimSpace(desc.PluginVersion) != strings.TrimSpace(order.PluginVersion) {
		return errors.New("支付通知插件版本与订单钉住版本不一致")
	}
	if order.ChargeAmountFen <= 0 || strings.TrimSpace(order.ChargeCurrency) == "" {
		return errors.New("订单缺少实收金额快照")
	}
	if strings.TrimSpace(notice.ProviderTradeNo) == "" {
		return errors.New("支付通知缺少渠道流水号")
	}
	if existing := strings.TrimSpace(order.ProviderTradeNo); existing != "" && existing != strings.TrimSpace(notice.ProviderTradeNo) {
		return errors.New("支付通知流水与订单不一致")
	}
	if notice.AmountFen != order.ChargeAmountFen || strings.TrimSpace(notice.Currency) == "" || !strings.EqualFold(strings.TrimSpace(notice.Currency), strings.TrimSpace(order.ChargeCurrency)) {
		return errors.New("金额或币种不一致")
	}
	normalized, err := json.Marshal(notice.Result)
	if err != nil {
		return err
	}
	payloadCipher, err := secret.EncryptFor(secret.DomainPaymentNotificationPayload, string(rawBody))
	if err != nil {
		return err
	}
	digest := sha256.Sum256(rawBody)
	eventID := strings.TrimSpace(notice.EventID)
	if eventID == "" {
		eventID = strings.TrimSpace(notice.ProviderTradeNo)
	}
	if eventID == "" {
		eventID = notice.MerchantOrderNo + ":paid"
	}
	if len(eventID) > 160 {
		eventID = eventID[:160]
	}
	timestamp := paymentNowUTC()
	inbox := &paymentmodel.PaymentNotification{
		ID: kernel.PrefixedID("pnt"), ProviderID: providerID, ProviderEventID: eventID,
		ProviderConfigID: cfgRow.ID, MerchantOrderNo: order.MerchantOrderNo, PaymentOrderID: order.ID,
		PayloadDigest: hex.EncodeToString(digest[:]), PayloadCipher: payloadCipher, NormalizedJSON: string(normalized),
		Status: paymentmodel.PaymentNotificationPending, NextAttemptAt: timestamp, CreatedAt: timestamp, UpdatedAt: timestamp,
	}
	created, err := paymentrepository.NewStore(store).SaveVerifiedPaymentNotification(inbox)
	if err != nil {
		return err
	}
	if !created {
		return nil
	}
	if err := processPaymentNotification(store, inbox); err != nil {
		_ = paymentrepository.NewStore(store).RetryPaymentNotification(inbox.ID, err.Error(), time.Now().Add(5*time.Second))
	}
	return nil
}

func processPaymentNotification(store *gorm.DB, notification *paymentmodel.PaymentNotification) error {
	if notification == nil {
		return errors.New("支付通知无效")
	}
	var result payment.Result
	if err := json.Unmarshal([]byte(notification.NormalizedJSON), &result); err != nil {
		return err
	}
	if !result.Paid {
		return errors.New("支付通知不是成功状态")
	}
	if err := payment.FulfillPaymentOrder(store, result.MerchantOrderNo, result.ProviderTradeNo, "notification:"+notification.ID, paymentNotifyPaidAt(result.PaidAt)); err != nil {
		return err
	}
	return paymentrepository.NewStore(store).CompletePaymentNotification(notification.ID)
}

// recordNonPaidNotification 将验签通过但未支付的通知（如支付宝 TRADE_CLOSED / WAIT_BUYER_PAY）
// 以 processed 状态幂等留痕至收件箱与日志，不进入履约队列，确保渠道收到 200 success 停止重试。
// 缺省 EventID 时带 nonpaid:<status>: 前缀，避免与后续同交易号的真实付款通知在唯一键上碰撞丢单。
func recordNonPaidNotification(store *gorm.DB, providerID, configID string, notice payment.Notification, rawBody []byte) error {
	slog.Info("payment notification non-paid status accepted",
		"providerId", providerID,
		"configId", configID,
		"merchantOrderNo", strings.TrimSpace(notice.MerchantOrderNo),
		"providerTradeNo", strings.TrimSpace(notice.ProviderTradeNo),
		"providerStatus", strings.TrimSpace(notice.ProviderStatus),
		"closed", notice.Closed,
	)
	normalized, err := json.Marshal(notice.Result)
	if err != nil {
		return err
	}
	payloadCipher, err := secret.EncryptFor(secret.DomainPaymentNotificationPayload, string(rawBody))
	if err != nil {
		return err
	}
	digest := sha256.Sum256(rawBody)
	eventID := strings.TrimSpace(notice.EventID)
	if eventID == "" {
		status := strings.TrimSpace(notice.ProviderStatus)
		if status == "" {
			status = "non_paid"
		}
		if tradeNo := strings.TrimSpace(notice.ProviderTradeNo); tradeNo != "" {
			eventID = "nonpaid:" + status + ":" + tradeNo
		} else {
			eventID = "nonpaid:" + status + ":" + strings.TrimSpace(notice.MerchantOrderNo) + ":" + hex.EncodeToString(digest[:8])
		}
	}
	if len(eventID) > 160 {
		eventID = eventID[:160]
	}
	paymentOrderID := ""
	if order, ok, lookupErr := paymentrepository.NewStore(store).GetPaymentOrderByProviderMerchant(providerID, notice.MerchantOrderNo); lookupErr == nil && ok && order.ProviderConfigID == configID {
		paymentOrderID = order.ID
	}
	timestamp := paymentNowUTC()
	inbox := &paymentmodel.PaymentNotification{
		ID:               kernel.PrefixedID("pnt"),
		ProviderID:       providerID,
		ProviderEventID:  eventID,
		ProviderConfigID: configID,
		MerchantOrderNo:  strings.TrimSpace(notice.MerchantOrderNo),
		PaymentOrderID:   paymentOrderID,
		PayloadDigest:    hex.EncodeToString(digest[:]),
		PayloadCipher:    payloadCipher,
		NormalizedJSON:   string(normalized),
		Status:           paymentmodel.PaymentNotificationProcessed,
		ProcessedAt:      timestamp,
		NextAttemptAt:    timestamp,
		CreatedAt:        timestamp,
		UpdatedAt:        timestamp,
	}
	if _, err := paymentrepository.NewStore(store).SaveVerifiedPaymentNotification(inbox); err != nil {
		return err
	}
	return nil
}
