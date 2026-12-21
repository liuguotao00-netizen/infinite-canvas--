package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"mfncanvas/internal/modules/payment/dto"
	paymentrepository "mfncanvas/internal/modules/payment/repository"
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
	cfgRow := &dto.PaymentProviderConfig{
		ID: "ppc-notify", ProviderID: provider.descriptor.ID, PluginID: provider.descriptor.PluginID, PluginVersion: provider.descriptor.PluginVersion,
		Enabled: true, CloseAfterMinutes: 30, ConfigCipher: cipher, ConfigDigest: hex.EncodeToString(digest[:]), SummaryJSON: "{}", CreatedAt: now,
	}
	if err := paymentrepository.NewStore(store).CreatePaymentProviderConfig(cfgRow); err != nil {
		t.Fatal(err)
	}
	order := dto.PaymentOrder{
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
	if err := store.Model(&dto.PaymentNotification{}).Where("provider_id = ? AND provider_event_id = ?", provider.descriptor.ID, "evt-1").Count(&notificationCount).Error; err != nil || notificationCount != 1 {
		t.Fatalf("notification rows = %d err=%v", notificationCount, err)
	}
	var credited dto.PaymentOrder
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
