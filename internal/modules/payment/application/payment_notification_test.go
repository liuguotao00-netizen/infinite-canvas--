package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	billingdto "mfncanvas/internal/modules/billing/dto"
	"mfncanvas/internal/modules/payment/dto"
	paymentmodel "mfncanvas/internal/modules/payment/model"
	paymentrepository "mfncanvas/internal/modules/payment/repository"
	paymentsvc "mfncanvas/internal/modules/payment/service"
	payment "mfncanvas/internal/modules/payment/service/gateway"
	usersdto "mfncanvas/internal/modules/users/dto"
	"mfncanvas/internal/shared/pluginruntime"
)

type notifyTestProvider struct {
	*raceTestProvider
	notice payment.Notification
}

func (p *notifyTestProvider) VerifyNotification(context.Context, payment.Config, http.Header, []byte) (payment.Notification, error) {
	return p.notice, nil
}

func TestPaymentNotificationDuplicateEventIsIdempotent(t *testing.T) {
	store := openPaymentTestStore(t)
	now := time.Now().UTC().Format(time.RFC3339)
	user := usersdto.User{ID: "u-notify", Username: "notify-user", Role: usersdto.UserRoleUser, Status: usersdto.UserStatusActive, CreatedAt: now}
	if err := store.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	merchant := "mch-notify-1"
	provider := &notifyTestProvider{
		raceTestProvider: &raceTestProvider{descriptor: payment.Descriptor{
			ID: "alipay-page-pay", PluginID: "official-payment-alipay-page", PluginVersion: "1.0.0", Name: "支付宝", CheckoutMode: "redirect",
		}},
		notice: payment.Notification{EventID: "evt-1", Result: payment.Result{
			MerchantOrderNo: merchant, ProviderTradeNo: "trade-notify-1", AmountFen: 100, Currency: "CNY", Paid: true, PaidAt: time.Now().UTC(),
		}},
	}
	registry, err := payment.NewRegistry(provider)
	if err != nil {
		t.Fatal(err)
	}
	center, err := pluginruntime.New(t.TempDir(), pluginruntime.WithPaymentRegistryBuilder(func(string, []pluginruntime.PaymentPluginSpec) (pluginruntime.PaymentBuildResult, error) {
		return pluginruntime.PaymentBuildResult{Registry: registry, Invalid: map[string]string{}, Digests: map[string]string{}}, nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	cfgValues := payment.Config{"siteOrigin": "https://canvas.example.com", "appId": "app", "sellerId": "seller"}
	cipher, err := payment.ConfigCipher(cfgValues)
	if err != nil {
		t.Fatal(err)
	}
	plain, _ := json.Marshal(cfgValues)
	digest := sha256.Sum256(plain)
	cfgRow := &paymentmodel.PaymentProviderConfig{
		ID: "ppc-notify", ProviderID: provider.descriptor.ID, PluginID: provider.descriptor.PluginID, PluginVersion: provider.descriptor.PluginVersion,
		Enabled: true, CloseAfterMinutes: 30, ConfigCipher: cipher, ConfigDigest: hex.EncodeToString(digest[:]), CreatedAt: now,
	}
	if err := paymentrepository.NewStore(store).CreatePaymentProviderConfig(cfgRow); err != nil {
		t.Fatal(err)
	}
	order := paymentmodel.PaymentOrder{
		ID: "ord-notify-1", UserID: user.ID, IdempotencyKey: "idem-notify-1", MerchantOrderNo: merchant,
		ProductID: "prod-1", ProductName: "算力包", ProductKind: dto.ProductKindCredits, ProductSnapshotAt: now,
		CreditsMicrocredits: 2_000_000, AmountFen: 100, Currency: "CNY", ChargeAmountFen: 100, ChargeCurrency: "CNY",
		Status: dto.PaymentOrderStatusPending, ProviderID: provider.descriptor.ID, PluginID: provider.descriptor.PluginID,
		PluginVersion: provider.descriptor.PluginVersion, ConfigVersion: cfgRow.ConfigDigest,
		ProviderConfigID: cfgRow.ID, ProviderConfigVersion: cfgRow.Version,
		ExpiresAt: time.Now().UTC().Add(30 * time.Minute).Format(time.RFC3339), CreatedAt: now, UpdatedAt: now,
	}
	if err := store.Create(&order).Error; err != nil {
		t.Fatal(err)
	}
	svc := New(store, center)
	for i := 0; i < 2; i++ {
		if err := svc.AcceptPaymentNotificationContext(context.Background(), provider.descriptor.ID, cfgRow.ID, http.Header{}, []byte("raw-notify")); err != nil {
			t.Fatalf("notification #%d: %v", i, err)
		}
	}
	var notificationCount int64
	if err := store.Model(&paymentmodel.PaymentNotification{}).Where("provider_id = ? AND provider_event_id = ?", provider.descriptor.ID, "evt-1").Count(&notificationCount).Error; err != nil || notificationCount != 1 {
		t.Fatalf("notification rows = %d err=%v", notificationCount, err)
	}
	var credited paymentmodel.PaymentOrder
	if err := store.Where("id = ?", order.ID).First(&credited).Error; err != nil {
		t.Fatal(err)
	}
	if credited.Status != dto.PaymentOrderStatusCredited || credited.ProviderTradeNo != "trade-notify-1" {
		t.Fatalf("credited order = %#v", credited)
	}
	var ledgerCount int64
	if err := store.Table("credit_ledger_entries").Where("payment_order_id = ?", order.ID).Count(&ledgerCount).Error; err != nil || ledgerCount != 1 {
		t.Fatalf("ledger rows = %d err=%v", ledgerCount, err)
	}
}

// MED-05：支付宝非成功终态异步通知（TRADE_CLOSED）验签通过后记录收件箱 processed 并返回 nil，
// 使 HTTP 回调响应支付宝要求的 200 success，避免返回 400 触发重试风暴，同时绝不入账发权益。
func TestAlipayNonPaidTerminalNotificationRecordsProcessedAndReturnsSuccess(t *testing.T) {
	store := openPaymentTestStore(t)
	now := time.Now().UTC().Format(time.RFC3339)
	user := usersdto.User{ID: "u-notify-closed", Username: "notify-closed", Role: usersdto.UserRoleUser, Status: usersdto.UserStatusActive, CreatedAt: now}
	if err := store.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	merchant := "mch-alipay-closed-1"
	provider := &notifyTestProvider{
		raceTestProvider: &raceTestProvider{descriptor: payment.Descriptor{
			ID: "alipay-page-pay", PluginID: "official-payment-alipay-page", PluginVersion: "1.0.0", Name: "支付宝", CheckoutMode: "redirect",
			NotificationSuccess: payment.NotificationResponse{Status: 200, ContentType: "text/plain; charset=utf-8", Body: "success"},
			NotificationFailure: payment.NotificationResponse{Status: 400, ContentType: "text/plain; charset=utf-8", Body: "failure"},
		}},
		notice: payment.Notification{EventID: "evt-closed-1", Result: payment.Result{
			MerchantOrderNo: merchant, ProviderTradeNo: "ali-trade-closed-1", ProviderStatus: "TRADE_CLOSED",
			AmountFen: 100, Currency: "CNY", Paid: false, Closed: true,
		}},
	}
	registry, err := payment.NewRegistry(provider)
	if err != nil {
		t.Fatal(err)
	}
	center, err := pluginruntime.New(t.TempDir(), pluginruntime.WithPaymentRegistryBuilder(func(string, []pluginruntime.PaymentPluginSpec) (pluginruntime.PaymentBuildResult, error) {
		return pluginruntime.PaymentBuildResult{Registry: registry, Invalid: map[string]string{}, Digests: map[string]string{}}, nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	cfgValues := payment.Config{"siteOrigin": "https://canvas.example.com", "appId": "app", "sellerId": "seller"}
	cipher, err := payment.ConfigCipher(cfgValues)
	if err != nil {
		t.Fatal(err)
	}
	plain, _ := json.Marshal(cfgValues)
	digest := sha256.Sum256(plain)
	cfgRow := &paymentmodel.PaymentProviderConfig{
		ID: "ppc-notify-closed", ProviderID: provider.descriptor.ID, PluginID: provider.descriptor.PluginID, PluginVersion: provider.descriptor.PluginVersion,
		Enabled: true, CloseAfterMinutes: 30, ConfigCipher: cipher, ConfigDigest: hex.EncodeToString(digest[:]), CreatedAt: now,
	}
	if err := paymentrepository.NewStore(store).CreatePaymentProviderConfig(cfgRow); err != nil {
		t.Fatal(err)
	}
	order := paymentmodel.PaymentOrder{
		ID: "ord-notify-closed", UserID: user.ID, IdempotencyKey: "idem-notify-closed", MerchantOrderNo: merchant,
		ProductID: "prod-1", ProductName: "算力包", ProductKind: dto.ProductKindCredits, ProductSnapshotAt: now,
		CreditsMicrocredits: 2_000_000, AmountFen: 100, Currency: "CNY", ChargeAmountFen: 100, ChargeCurrency: "CNY",
		Status: dto.PaymentOrderStatusPending, ProviderID: provider.descriptor.ID, PluginID: provider.descriptor.PluginID,
		PluginVersion: provider.descriptor.PluginVersion, ConfigVersion: cfgRow.ConfigDigest,
		ProviderConfigID: cfgRow.ID, ProviderConfigVersion: cfgRow.Version,
		ExpiresAt: time.Now().UTC().Add(30 * time.Minute).Format(time.RFC3339), CreatedAt: now, UpdatedAt: now,
	}
	if err := store.Create(&order).Error; err != nil {
		t.Fatal(err)
	}
	svc := New(store, center)
	if err := svc.AcceptPaymentNotificationContext(context.Background(), provider.descriptor.ID, cfgRow.ID, http.Header{}, []byte("trade_status=TRADE_CLOSED")); err != nil {
		t.Fatalf("verified non-paid terminal notification must return nil for 200 success, got %v", err)
	}
	status, _, body := svc.PaymentNotificationResponse(provider.descriptor.ID, true)
	if status != 200 || body != "success" {
		t.Fatalf("alipay success response = (%d, %q), want (200, success)", status, body)
	}
	var inbox paymentmodel.PaymentNotification
	if err := store.Where("provider_id = ? AND provider_event_id = ?", provider.descriptor.ID, "evt-closed-1").First(&inbox).Error; err != nil {
		t.Fatalf("non-paid notification must be recorded: %v", err)
	}
	if inbox.Status != paymentmodel.PaymentNotificationProcessed || inbox.PaymentOrderID != order.ID {
		t.Fatalf("inbox = %+v, want processed linked to %s", inbox, order.ID)
	}
	var reloaded paymentmodel.PaymentOrder
	if err := store.Where("id = ?", order.ID).First(&reloaded).Error; err != nil {
		t.Fatal(err)
	}
	if reloaded.Status != dto.PaymentOrderStatusPending {
		t.Fatalf("non-paid notification must not credit order: status=%s", reloaded.Status)
	}
}

// MED-05：支付订单、商品、通知、查单与对账中的空币种一律严格 fail-closed 拒单/拒绝入账。
func TestPaymentEmptyCurrencyFailsClosedAcrossPaths(t *testing.T) {
	store := openPaymentTestStore(t)
	now := time.Now().UTC().Format(time.RFC3339)
	user := usersdto.User{ID: "u-empty-cur", Username: "empty-cur", Role: usersdto.UserRoleUser, Status: usersdto.UserStatusActive, CreatedAt: now}
	if err := store.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	// 1. 商品空币种创建订单必须 fail-closed 拒单。
	product := billingdto.TopupProduct{
		ID: "prod-empty-cur", Name: "无币种包", Kind: billingdto.TopupProductKindCredits, Enabled: true,
		Currency: "", AmountFen: 100, CreditsMicrocredits: 1_000_000,
		SaleStrategy: billingdto.TopupSaleStrategyUnlimited, UpdatedAt: now,
	}
	seedTopupProduct(t, store, product)
	provider := &notifyTestProvider{
		raceTestProvider: &raceTestProvider{descriptor: payment.Descriptor{
			ID: "alipay-page-pay", PluginID: "official-payment-alipay-page", PluginVersion: "1.0.0", Name: "支付宝", CheckoutMode: "redirect",
		}},
		notice: payment.Notification{EventID: "evt-empty-cur", Result: payment.Result{
			MerchantOrderNo: "mch-empty-cur", ProviderTradeNo: "trade-empty-cur", AmountFen: 100, Currency: "", Paid: true, PaidAt: time.Now().UTC(),
		}},
	}
	registry, err := payment.NewRegistry(provider)
	if err != nil {
		t.Fatal(err)
	}
	center, err := pluginruntime.New(t.TempDir(), pluginruntime.WithPaymentRegistryBuilder(func(string, []pluginruntime.PaymentPluginSpec) (pluginruntime.PaymentBuildResult, error) {
		return pluginruntime.PaymentBuildResult{Registry: registry, Invalid: map[string]string{}, Digests: map[string]string{}}, nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	cfgValues := payment.Config{"siteOrigin": "https://canvas.example.com", "appId": "app", "sellerId": "seller"}
	cipher, err := payment.ConfigCipher(cfgValues)
	if err != nil {
		t.Fatal(err)
	}
	plain, _ := json.Marshal(cfgValues)
	digest := sha256.Sum256(plain)
	cfgRow := &paymentmodel.PaymentProviderConfig{
		ID: "ppc-empty-cur", ProviderID: provider.descriptor.ID, PluginID: provider.descriptor.PluginID, PluginVersion: provider.descriptor.PluginVersion,
		Enabled: true, CloseAfterMinutes: 30, ConfigCipher: cipher, ConfigDigest: hex.EncodeToString(digest[:]), CreatedAt: now,
	}
	if err := paymentrepository.NewStore(store).CreatePaymentProviderConfig(cfgRow); err != nil {
		t.Fatal(err)
	}
	svc := New(store, center)
	if _, err := svc.CreatePaymentOrderContext(context.Background(), user.ID, paymentsvc.CreatePaymentOrderRequest{
		ProductID: product.ID, ProviderID: provider.descriptor.ID, IdempotencyKey: "idem-empty-cur",
	}); err == nil || !strings.Contains(err.Error(), "币种") {
		t.Fatalf("empty product currency must be rejected, got %v", err)
	}

	// 2. 支付通知返回空币种必须 fail-closed 拒绝入账。
	order := paymentmodel.PaymentOrder{
		ID: "ord-empty-cur", UserID: user.ID, IdempotencyKey: "idem-ord-empty-cur", MerchantOrderNo: "mch-empty-cur",
		ProductID: "prod-1", ProductName: "算力包", ProductKind: dto.ProductKindCredits, ProductSnapshotAt: now,
		CreditsMicrocredits: 2_000_000, AmountFen: 100, Currency: "CNY", ChargeAmountFen: 100, ChargeCurrency: "CNY",
		Status: dto.PaymentOrderStatusPending, ProviderID: provider.descriptor.ID, PluginID: provider.descriptor.PluginID,
		PluginVersion: provider.descriptor.PluginVersion, ConfigVersion: cfgRow.ConfigDigest,
		ProviderConfigID: cfgRow.ID, ProviderConfigVersion: cfgRow.Version,
		ExpiresAt: time.Now().UTC().Add(30 * time.Minute).Format(time.RFC3339), CreatedAt: now, UpdatedAt: now,
	}
	if err := store.Create(&order).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.AcceptPaymentNotificationContext(context.Background(), provider.descriptor.ID, cfgRow.ID, http.Header{}, []byte("raw")); err == nil || !strings.Contains(err.Error(), "币种") {
		t.Fatalf("notification with empty currency must be rejected, got %v", err)
	}

	// 3. 查单校验空币种必须 fail-closed 拒绝。
	if err := validatePaidQueryResult(dto.PaymentOrder(order), payment.Result{
		MerchantOrderNo: order.MerchantOrderNo, ProviderTradeNo: "trade-q-1", AmountFen: 100, Currency: "", Paid: true,
	}); err == nil || !strings.Contains(err.Error(), "币种") {
		t.Fatalf("paid query result with empty currency must be rejected, got %v", err)
	}

	// 4. 对账账单记录空币种必须判 amount_mismatch，不得自动补发。
	run := &dto.PaymentReconciliationRun{ID: "run-empty-cur", ProviderID: provider.descriptor.ID, BillDate: "2026-12-24", Kind: "trade_bill"}
	items, matched, recovered, failed, err := svc.comparePaymentTradeBill(store, context.Background(), run, time.Now().UTC(), []payment.BillRecord{
		{MerchantOrderNo: order.MerchantOrderNo, ProviderTradeNo: "trade-bill-1", AmountFen: 100, Currency: "", PaidAt: time.Now().UTC()},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if matched != 0 || recovered != 0 || failed != 1 || len(items) != 1 || items[0].Result != "amount_mismatch" {
		t.Fatalf("empty currency bill record must fail as amount_mismatch: items=%+v matched=%d recovered=%d failed=%d", items, matched, recovered, failed)
	}
}
