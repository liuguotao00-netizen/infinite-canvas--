package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
	"time"

	billingdto "mfncanvas/internal/modules/billing/dto"
	"mfncanvas/internal/modules/payment/dto"
	paymentrepository "mfncanvas/internal/modules/payment/repository"
	paymentsvc "mfncanvas/internal/modules/payment/service"
	payment "mfncanvas/internal/modules/payment/service/gateway"
	usersdto "mfncanvas/internal/modules/users/dto"
	"mfncanvas/internal/shared/pluginruntime"
)

func TestCreatePaymentOrderRejectsIncompatiblePluginConfig(t *testing.T) {
	store := openPaymentTestStore(t)
	now := time.Now().UTC().Format(time.RFC3339)
	user := usersdto.User{ID: "u-upgrade", Username: "upgrade-user", Role: usersdto.UserRoleUser, Status: usersdto.UserStatusActive, CreatedAt: now}
	if err := store.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	product := billingdto.TopupProduct{
		ID: "prod-upgrade", Name: "算力包", Kind: billingdto.TopupProductKindCredits, AmountFen: 100, Currency: "CNY",
		CreditsMicrocredits: 2_000_000, Enabled: true, SaleStrategy: billingdto.TopupSaleStrategyUnlimited, UpdatedAt: now,
	}
	if err := store.Create(&product).Error; err != nil {
		t.Fatal(err)
	}
	provider := &raceTestProvider{descriptor: payment.Descriptor{
		ID: "alipay-page-pay", PluginID: "official-payment-alipay-page", PluginVersion: "2.0.0", Name: "支付宝", CheckoutMode: "redirect",
	}}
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
	cfgValues := payment.Config{"siteOrigin": "https://canvas.example.com", "appId": "app", "sellerId": "seller", "methods": `[{"id":"alipay","name":"支付宝"}]`}
	cipher, err := payment.ConfigCipher(cfgValues)
	if err != nil {
		t.Fatal(err)
	}
	plain, _ := json.Marshal(cfgValues)
	digest := sha256.Sum256(plain)
	cfgRow := &dto.PaymentProviderConfig{
		ID: "ppc-old-plugin", ProviderID: "alipay-page-pay", PluginID: "official-payment-alipay-page", PluginVersion: "1.0.0",
		Enabled: true, CloseAfterMinutes: 30, ConfigCipher: cipher, ConfigDigest: hex.EncodeToString(digest[:]), SummaryJSON: "{}", CreatedAt: now,
	}
	if err := paymentrepository.NewStore(store).CreatePaymentProviderConfig(cfgRow); err != nil {
		t.Fatal(err)
	}
	svc := New(store, center)
	_, err = svc.CreatePaymentOrderContext(context.Background(), user.ID, paymentsvc.CreatePaymentOrderRequest{
		ProductID: product.ID, ProviderID: "alipay-page-pay", Method: "alipay", IdempotencyKey: "idem-upgrade",
	})
	if err == nil || !strings.Contains(err.Error(), "插件版本不匹配") {
		t.Fatalf("outdated plugin config must block order creation: %v", err)
	}
	var count int64
	if err := store.Model(&dto.PaymentOrder{}).Where("user_id = ?", user.ID).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("no order should be created, count=%d err=%v", count, err)
	}
}
