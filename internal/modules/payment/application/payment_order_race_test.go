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
	paymentmodel "mfncanvas/internal/modules/payment/model"
	paymentrepository "mfncanvas/internal/modules/payment/repository"
	payment "mfncanvas/internal/modules/payment/service/gateway"
	usersdto "mfncanvas/internal/modules/users/dto"
	"mfncanvas/internal/shared/pluginruntime"
)

type raceTestProvider struct {
	descriptor payment.Descriptor
	onQuery    func()
}

func (p *raceTestProvider) Descriptor() payment.Descriptor      { return p.descriptor }
func (p *raceTestProvider) ValidateConfig(payment.Config) error { return nil }
func (p *raceTestProvider) CreateOrder(context.Context, payment.Config, payment.CreateRequest) (payment.CheckoutResult, error) {
	return payment.CheckoutResult{Mode: "redirect", Value: "https://pay.example/checkout"}, nil
}
func (p *raceTestProvider) QueryOrder(_ context.Context, _ payment.Config, request payment.QueryRequest) (payment.Result, error) {
	if p.onQuery != nil {
		p.onQuery()
	}
	return payment.Result{MerchantOrderNo: request.MerchantOrderNo}, nil
}
func (p *raceTestProvider) CloseOrder(context.Context, payment.Config, payment.CloseRequest) (payment.Result, error) {
	return payment.Result{Closed: true}, nil
}
func (p *raceTestProvider) VerifyNotification(context.Context, payment.Config, http.Header, []byte) (payment.Notification, error) {
	return payment.Notification{}, nil
}
func (p *raceTestProvider) DownloadTradeBill(context.Context, payment.Config, time.Time) ([]payment.BillRecord, error) {
	return nil, nil
}

func TestRefreshPaymentOrderPaySucceedsWhenNotificationCreditsFirst(t *testing.T) {
	store := openPaymentTestStore(t)
	now := time.Now().UTC().Format(time.RFC3339)
	user := usersdto.User{ID: "u-race", Username: "race-user", Role: usersdto.UserRoleUser, Status: usersdto.UserStatusActive, CreatedAt: now}
	if err := store.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	provider := &raceTestProvider{descriptor: payment.Descriptor{
		ID: "alipay-page-pay", PluginID: "official-payment-alipay-page", PluginVersion: "1.0.0",
		Name: "支付宝", CheckoutMode: "redirect",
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
	cfgValues := payment.Config{"siteOrigin": "https://canvas.example.com", "appId": "app", "sellerId": "seller"}
	cipher, err := payment.ConfigCipher(cfgValues)
	if err != nil {
		t.Fatal(err)
	}
	plain, _ := json.Marshal(cfgValues)
	digest := sha256.Sum256(plain)
	cfgRow := &paymentmodel.PaymentProviderConfig{
		ID: "ppc-race", ProviderID: provider.descriptor.ID, PluginID: provider.descriptor.PluginID, PluginVersion: provider.descriptor.PluginVersion,
		Enabled: true, CloseAfterMinutes: 30, ConfigCipher: cipher, ConfigDigest: hex.EncodeToString(digest[:]),
		CreatedAt: now,
	}
	if err := paymentrepository.NewStore(store).CreatePaymentProviderConfig(cfgRow); err != nil {
		t.Fatal(err)
	}
	merchant := "mch-race-1"
	order := paymentmodel.PaymentOrder{
		ID: "ord-race-1", UserID: user.ID, IdempotencyKey: "idem-race-1", MerchantOrderNo: merchant,
		ProductID: "prod-1", ProductName: "算力包", ProductKind: dto.ProductKindCredits, ProductSnapshotAt: now,
		CreditsMicrocredits: 2_000_000, AmountFen: 100, Currency: "CNY", ChargeAmountFen: 100, ChargeCurrency: "CNY",
		Status: dto.PaymentOrderStatusPending, ProviderID: provider.descriptor.ID, PluginID: provider.descriptor.PluginID,
		PluginVersion: provider.descriptor.PluginVersion, ConfigVersion: cfgRow.ConfigDigest,
		ProviderConfigID: cfgRow.ID, ProviderConfigVersion: cfgRow.Version, PaymentMethod: "alipay",
		ExpiresAt: time.Now().UTC().Add(30 * time.Minute).Format(time.RFC3339), CreatedAt: now, UpdatedAt: now,
	}
	if err := store.Create(&order).Error; err != nil {
		t.Fatal(err)
	}
	provider.onQuery = func() {
		// 模拟通知/其他 worker 先完成履约，收银台随后保存旧 pending 状态。
		if err := payment.FulfillPaymentOrder(store, merchant, "trade-race-1", "notify:race", now); err != nil {
			t.Errorf("concurrent fulfill failed: %v", err)
		}
	}
	svc := New(store, center)
	result, err := svc.RefreshPaymentOrderPayContext(context.Background(), user.ID, order.ID)
	if err != nil {
		t.Fatalf("refresh after notification must succeed: %v", err)
	}
	if result.OrderID != order.ID || result.ProviderID != order.ProviderID {
		t.Fatalf("result = %#v", result)
	}
	var stored paymentmodel.PaymentOrder
	if err := store.Where("id = ?", order.ID).First(&stored).Error; err != nil {
		t.Fatal(err)
	}
	if stored.Status != dto.PaymentOrderStatusCredited {
		t.Fatalf("order status = %s, want credited", stored.Status)
	}
}
