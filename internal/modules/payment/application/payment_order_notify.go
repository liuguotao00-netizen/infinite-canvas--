package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"gorm.io/gorm"

	paymentdto "mfncanvas/internal/modules/payment/dto"
	paymentrepository "mfncanvas/internal/modules/payment/repository"
	payment "mfncanvas/internal/modules/payment/service/gateway"
	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/secret"
)

func paymentNotifyPaidAt(paidAt time.Time) string {
	if paidAt.IsZero() {
		return kernel.Now()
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
		return nil
	}
	order, ok, err := paymentrepository.NewStore(store).GetPaymentOrderByProviderMerchant(providerID, notice.MerchantOrderNo)
	if err != nil || !ok || order.ProviderConfigID != cfgRow.ID {
		return errors.New("支付通知订单不存在或配置版本不匹配")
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
	if notice.AmountFen != order.ChargeAmountFen || (notice.Currency != "" && !strings.EqualFold(notice.Currency, order.ChargeCurrency)) {
		return errors.New("金额不一致")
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
	timestamp := kernel.Now()
	inbox := &paymentdto.PaymentNotification{
		ID: kernel.PrefixedID("pnt"), ProviderID: providerID, ProviderEventID: eventID,
		ProviderConfigID: cfgRow.ID, MerchantOrderNo: order.MerchantOrderNo, PaymentOrderID: order.ID,
		PayloadDigest: hex.EncodeToString(digest[:]), PayloadCipher: payloadCipher, NormalizedJSON: string(normalized),
		Status: paymentdto.PaymentNotificationPending, NextAttemptAt: timestamp, CreatedAt: timestamp, UpdatedAt: timestamp,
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

func processPaymentNotification(store *gorm.DB, notification *paymentdto.PaymentNotification) error {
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
