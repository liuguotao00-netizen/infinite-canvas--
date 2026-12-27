package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	paymentdto "mfncanvas/internal/modules/payment/dto"
	paymentmodel "mfncanvas/internal/modules/payment/model"
	paymentrepository "mfncanvas/internal/modules/payment/repository"
	paymentsvc "mfncanvas/internal/modules/payment/service"
	payment "mfncanvas/internal/modules/payment/service/gateway"
	usersdto "mfncanvas/internal/modules/users/dto"
	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/pluginruntime"
)

// lifecycleTestProvider 实现完整支付 Provider 端口，按用例注入渠道响应并统计调用次数。
type lifecycleTestProvider struct {
	descriptor payment.Descriptor
	checkout   payment.CheckoutResult
	queryFn    func(payment.QueryRequest) (payment.Result, error)
	closeFn    func(payment.CloseRequest) (payment.Result, error)
	notice     payment.Notification

	mu       sync.Mutex
	creates  []payment.CreateRequest
	queries  []payment.QueryRequest
	closes   []payment.CloseRequest
	notifies int
}

func (p *lifecycleTestProvider) Descriptor() payment.Descriptor { return p.descriptor }
func (p *lifecycleTestProvider) ValidateConfig(payment.Config) error {
	return nil
}
func (p *lifecycleTestProvider) CreateOrder(_ context.Context, _ payment.Config, request payment.CreateRequest) (payment.CheckoutResult, error) {
	p.mu.Lock()
	p.creates = append(p.creates, request)
	p.mu.Unlock()
	result := p.checkout
	if result.Mode == "" {
		result.Mode = "redirect"
	}
	if result.Value == "" {
		result.Value = "https://pay.example/checkout"
	}
	return result, nil
}
func (p *lifecycleTestProvider) QueryOrder(_ context.Context, _ payment.Config, request payment.QueryRequest) (payment.Result, error) {
	p.mu.Lock()
	p.queries = append(p.queries, request)
	p.mu.Unlock()
	if p.queryFn != nil {
		return p.queryFn(request)
	}
	return payment.Result{MerchantOrderNo: request.MerchantOrderNo}, nil
}
func (p *lifecycleTestProvider) CloseOrder(_ context.Context, _ payment.Config, request payment.CloseRequest) (payment.Result, error) {
	p.mu.Lock()
	p.closes = append(p.closes, request)
	p.mu.Unlock()
	if p.closeFn != nil {
		return p.closeFn(request)
	}
	return payment.Result{MerchantOrderNo: request.MerchantOrderNo, Closed: true, ProviderStatus: "CLOSED"}, nil
}
func (p *lifecycleTestProvider) VerifyNotification(context.Context, payment.Config, http.Header, []byte) (payment.Notification, error) {
	p.mu.Lock()
	p.notifies++
	p.mu.Unlock()
	return p.notice, nil
}
func (p *lifecycleTestProvider) DownloadTradeBill(context.Context, payment.Config, time.Time) ([]payment.BillRecord, error) {
	return nil, nil
}

func (p *lifecycleTestProvider) createRequests() []payment.CreateRequest {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]payment.CreateRequest(nil), p.creates...)
}

func (p *lifecycleTestProvider) queryCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.queries)
}

func (p *lifecycleTestProvider) closeCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.closes)
}

type paymentLifecycleFixture struct {
	store    *gorm.DB
	svc      Service
	provider *lifecycleTestProvider
	cfgRow   *paymentmodel.PaymentProviderConfig
	user     usersdto.User
}

func newPaymentLifecycleFixture(t *testing.T, provider *lifecycleTestProvider, cfgPluginID, cfgPluginVersion string) paymentLifecycleFixture {
	t.Helper()
	store := openPaymentTestStore(t)
	now := paymentNowUTC()
	user := usersdto.User{ID: "u-life-" + kernel.PrefixedID("u"), Username: "life-user", Role: usersdto.UserRoleUser, Status: usersdto.UserStatusActive, CreatedAt: now}
	if err := store.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	if cfgPluginID == "" {
		cfgPluginID = provider.descriptor.PluginID
	}
	if cfgPluginVersion == "" {
		cfgPluginVersion = provider.descriptor.PluginVersion
	}
	cfgValues := payment.Config{
		"siteOrigin": "https://canvas.example.com", "appId": "app", "sellerId": "seller",
		"methods": `[{"id":"alipay","name":"支付宝"}]`,
	}
	cipher, err := payment.ConfigCipher(cfgValues)
	if err != nil {
		t.Fatal(err)
	}
	plain, _ := json.Marshal(cfgValues)
	digest := sha256.Sum256(plain)
	cfgRow := &paymentmodel.PaymentProviderConfig{
		ID:         "ppc-" + kernel.PrefixedID("cfg"),
		ProviderID: provider.descriptor.ID, PluginID: cfgPluginID, PluginVersion: cfgPluginVersion,
		Enabled: true, CloseAfterMinutes: 30, ConfigCipher: cipher, ConfigDigest: hex.EncodeToString(digest[:]),
		CreatedAt: now,
	}
	if err := paymentrepository.NewStore(store).CreatePaymentProviderConfig(cfgRow); err != nil {
		t.Fatal(err)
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
	return paymentLifecycleFixture{store: store, svc: New(store, center), provider: provider, cfgRow: cfgRow, user: user}
}

func (f paymentLifecycleFixture) newOrder(id, key string, status paymentdto.PaymentOrderStatus, expiresAt string) paymentmodel.PaymentOrder {
	now := paymentNowUTC()
	return paymentmodel.PaymentOrder{
		ID: id, UserID: f.user.ID, IdempotencyKey: key, MerchantOrderNo: "mch-" + id,
		ProductID: "prod-life", ProductName: "算力包", ProductKind: paymentdto.ProductKindCredits, ProductSnapshotAt: now,
		CreditsMicrocredits: 2_000_000, AmountFen: 100, Currency: "CNY", ChargeAmountFen: 100, ChargeCurrency: "CNY",
		Status: status, ProviderID: f.provider.descriptor.ID,
		PluginID: f.cfgRow.PluginID, PluginVersion: f.cfgRow.PluginVersion,
		ConfigVersion: f.cfgRow.ConfigDigest, ProviderConfigID: f.cfgRow.ID, ProviderConfigVersion: f.cfgRow.Version,
		PaymentMethod: "alipay", ExpiresAt: expiresAt, CreatedAt: now, UpdatedAt: now,
	}
}

func TestInFlightOrderRejectsMismatchedPluginVersionAcrossPaymentPaths(t *testing.T) {
	provider := &lifecycleTestProvider{
		descriptor: payment.Descriptor{
			ID: "alipay-page-pay", PluginID: "official-payment-alipay-page", PluginVersion: "2.0.0", Name: "支付宝", CheckoutMode: "redirect",
		},
		notice: payment.Notification{EventID: "evt-strict", Result: payment.Result{
			MerchantOrderNo: "mch-old-plugin", ProviderTradeNo: "trade-strict", AmountFen: 100, Currency: "CNY", Paid: true, PaidAt: time.Now().UTC(),
		}},
	}
	// 配置与订单钉住旧插件版本 1.0.0，当前运行时已升级到 2.0.0；所有路径都必须拒绝而不是静默用新插件履约。
	fixture := newPaymentLifecycleFixture(t, provider, "official-payment-alipay-page", "1.0.0")
	order := fixture.newOrder("old-plugin", "idem-old-plugin", paymentdto.PaymentOrderStatusPending, time.Now().UTC().Add(30*time.Minute).Format(time.RFC3339))
	order.MerchantOrderNo = "mch-old-plugin"
	if err := fixture.store.Create(&order).Error; err != nil {
		t.Fatal(err)
	}

	if _, err := fixture.svc.RefreshPaymentOrderPayContext(context.Background(), fixture.user.ID, order.ID); err == nil {
		t.Fatal("refresh must reject plugin version mismatch")
	}
	if provider.queryCount() != 0 || len(provider.createRequests()) != 0 {
		t.Fatalf("refresh must not call upstream on version mismatch: queries=%d creates=%d", provider.queryCount(), len(provider.createRequests()))
	}

	if _, err := fixture.svc.AdminSyncPaymentOrderContext(context.Background(), order.ID); err == nil {
		t.Fatal("admin sync must reject plugin version mismatch")
	}
	if provider.queryCount() != 0 {
		t.Fatalf("admin sync must not query upstream on version mismatch, queries=%d", provider.queryCount())
	}
	reloaded, ok, err := paymentrepository.NewStore(fixture.store).GetPaymentOrderByID(order.ID)
	if err != nil || !ok {
		t.Fatalf("reload order: ok=%v err=%v", ok, err)
	}
	if reloaded.LastQueriedAt == "" || !strings.HasSuffix(reloaded.LastQueriedAt, "Z") {
		t.Fatalf("failed sync must still record UTC last_queried_at for backoff, got %q", reloaded.LastQueriedAt)
	}

	if _, err := fixture.svc.AdminClosePaymentOrderContext(context.Background(), order.ID); err == nil {
		t.Fatal("admin close must reject plugin version mismatch")
	}
	if provider.closeCount() != 0 || provider.queryCount() != 0 {
		t.Fatalf("admin close must not call upstream on version mismatch: closes=%d queries=%d", provider.closeCount(), provider.queryCount())
	}

	run := &paymentdto.PaymentReconciliationRun{ID: "run-strict", ProviderID: provider.descriptor.ID, BillDate: "2026-12-24", Kind: "trade_bill"}
	items, _, recovered, failed, err := fixture.svc.comparePaymentTradeBill(fixture.store, context.Background(), run, time.Now().UTC(), []payment.BillRecord{
		{MerchantOrderNo: order.MerchantOrderNo, ProviderTradeNo: "trade-strict", AmountFen: 100, Currency: "CNY", PaidAt: time.Now().UTC()},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Result != "credit_failed" || recovered != 0 || failed != 1 {
		t.Fatalf("reconciliation must not re-submit with new plugin: items=%+v recovered=%d failed=%d", items, recovered, failed)
	}
	if provider.queryCount() != 0 {
		t.Fatalf("reconciliation must not query upstream on version mismatch, queries=%d", provider.queryCount())
	}

	if err := fixture.svc.AcceptPaymentNotificationContext(context.Background(), provider.descriptor.ID, fixture.cfgRow.ID, http.Header{}, []byte("raw-strict")); err == nil || !strings.Contains(err.Error(), "版本") {
		t.Fatalf("notification must reject plugin version mismatch, got %v", err)
	}
	var inbox int64
	if err := fixture.store.Model(&paymentmodel.PaymentNotification{}).Where("payment_order_id = ?", order.ID).Count(&inbox).Error; err != nil || inbox != 0 {
		t.Fatalf("rejected notification must not enqueue inbox: count=%d err=%v", inbox, err)
	}
	reloaded, _, _ = paymentrepository.NewStore(fixture.store).GetPaymentOrderByID(order.ID)
	if reloaded.Status != paymentdto.PaymentOrderStatusPending {
		t.Fatalf("order status = %s, want pending", reloaded.Status)
	}
}

func TestRefreshPaymentOrderPayPreservesExpiresAtAndCheckoutCap(t *testing.T) {
	now := time.Now().UTC()
	orderExpiresAt := now.Add(10 * time.Minute).Truncate(time.Second)
	provider := &lifecycleTestProvider{
		descriptor: payment.Descriptor{
			ID: "alipay-page-pay", PluginID: "official-payment-alipay-page", PluginVersion: "2.0.0", Name: "支付宝", CheckoutMode: "redirect",
		},
		checkout: payment.CheckoutResult{Mode: "redirect", Value: "https://pay.example/refreshed", ExpiresAt: orderExpiresAt.Add(2 * time.Hour)},
		queryFn: func(request payment.QueryRequest) (payment.Result, error) {
			return payment.Result{MerchantOrderNo: request.MerchantOrderNo}, nil
		},
	}
	fixture := newPaymentLifecycleFixture(t, provider, "", "")
	order := fixture.newOrder("refresh-expiry", "idem-refresh-expiry", paymentdto.PaymentOrderStatusPending, orderExpiresAt.Format(time.RFC3339))
	order.CheckoutValue = "https://pay.example/initial"
	order.CheckoutExpiresAt = order.ExpiresAt
	if err := fixture.store.Create(&order).Error; err != nil {
		t.Fatal(err)
	}

	for i := 0; i < 2; i++ {
		result, err := fixture.svc.RefreshPaymentOrderPayContext(context.Background(), fixture.user.ID, order.ID)
		if err != nil {
			t.Fatalf("refresh #%d: %v", i+1, err)
		}
		if result.OrderID != order.ID || result.QRCode != "https://pay.example/refreshed" {
			t.Fatalf("refresh #%d result = %+v", i+1, result)
		}
	}
	creates := provider.createRequests()
	if len(creates) != 2 {
		t.Fatalf("checkout calls = %d, want 2", len(creates))
	}
	for i, request := range creates {
		if !request.ExpiresAt.Equal(orderExpiresAt) {
			t.Fatalf("checkout #%d deadline = %s, want original %s", i+1, request.ExpiresAt, orderExpiresAt)
		}
	}
	stored, ok, err := paymentrepository.NewStore(fixture.store).GetPaymentOrderByID(order.ID)
	if err != nil || !ok {
		t.Fatalf("reload: ok=%v err=%v", ok, err)
	}
	if stored.ExpiresAt != orderExpiresAt.Format(time.RFC3339) {
		t.Fatalf("order expires_at = %q, want immutable %q", stored.ExpiresAt, orderExpiresAt.Format(time.RFC3339))
	}
	if stored.CheckoutExpiresAt != orderExpiresAt.Format(time.RFC3339) {
		t.Fatalf("checkout_expires_at = %q must be capped to order expires_at %q", stored.CheckoutExpiresAt, orderExpiresAt.Format(time.RFC3339))
	}
	if stored.CheckoutValue != "https://pay.example/refreshed" || stored.Status != paymentdto.PaymentOrderStatusPending {
		t.Fatalf("stored after refresh = %+v", stored)
	}

	expiredOrder := fixture.newOrder("refresh-expired", "idem-refresh-expired", paymentdto.PaymentOrderStatusPending, now.Add(-time.Minute).Format(time.RFC3339))
	if err := fixture.store.Create(&expiredOrder).Error; err != nil {
		t.Fatal(err)
	}
	beforeCreates := len(provider.createRequests())
	if _, err := fixture.svc.RefreshPaymentOrderPayContext(context.Background(), fixture.user.ID, expiredOrder.ID); err == nil || !strings.Contains(err.Error(), "过期") {
		t.Fatalf("expired order refresh must fail, got %v", err)
	}
	if len(provider.createRequests()) != beforeCreates {
		t.Fatalf("expired order refresh must not create checkout")
	}
}

func TestCreatePaymentOrderConcurrentActiveLimit(t *testing.T) {
	provider := &lifecycleTestProvider{
		descriptor: payment.Descriptor{
			ID: "alipay-page-pay", PluginID: "official-payment-alipay-page", PluginVersion: "2.0.0", Name: "支付宝", CheckoutMode: "redirect",
		},
		// 渠道返回更长期限，落库也必须钉在订单期限内。
		checkout: payment.CheckoutResult{Mode: "redirect", Value: "https://pay.example/concurrent", ExpiresAt: time.Now().UTC().Add(2 * time.Hour)},
	}
	fixture := newPaymentLifecycleFixture(t, provider, "", "")
	product := billingdto.TopupProduct{
		ID: "prod-life", Name: "算力包", Kind: billingdto.TopupProductKindCredits, AmountFen: 100, Currency: "CNY",
		CreditsMicrocredits: 2_000_000, Enabled: true, SaleStrategy: billingdto.TopupSaleStrategyUnlimited, UpdatedAt: paymentNowUTC(),
	}
	seedTopupProduct(t, fixture.store, product)

	const workers = 8
	start := make(chan struct{})
	errs := make([]error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			<-start
			_, errs[index] = fixture.svc.CreatePaymentOrderContext(context.Background(), fixture.user.ID, paymentsvc.CreatePaymentOrderRequest{
				ProductID: product.ID, ProviderID: provider.descriptor.ID, IdempotencyKey: fmt.Sprintf("idem-concurrent-%d", index),
			})
		}(i)
	}
	close(start)
	wg.Wait()

	success, conflicts, unexpected := 0, 0, 0
	for _, err := range errs {
		if err == nil {
			success++
			continue
		}
		var appErr *kernel.AppError
		if errors.As(err, &appErr) && appErr.Status == http.StatusConflict {
			conflicts++
			continue
		}
		unexpected++
		t.Errorf("unexpected create error: %v", err)
	}
	if success != maxActivePaymentOrdersPerUser || conflicts != workers-maxActivePaymentOrdersPerUser || unexpected != 0 {
		t.Fatalf("success=%d conflicts=%d unexpected=%d errs=%v", success, conflicts, unexpected, errs)
	}
	var active int64
	if err := fixture.store.Model(&paymentmodel.PaymentOrder{}).Where("user_id = ?", fixture.user.ID).Count(&active).Error; err != nil || active != maxActivePaymentOrdersPerUser {
		t.Fatalf("active orders = %d err=%v", active, err)
	}
	var orders []paymentmodel.PaymentOrder
	if err := fixture.store.Where("user_id = ?", fixture.user.ID).Find(&orders).Error; err != nil {
		t.Fatal(err)
	}
	for _, order := range orders {
		if order.Status != paymentdto.PaymentOrderStatusPending || order.CheckoutExpiresAt != order.ExpiresAt || order.ExpiresAt == "" {
			t.Fatalf("created order %s expiry/checkout = %q/%q status=%s", order.ID, order.ExpiresAt, order.CheckoutExpiresAt, order.Status)
		}
	}
}

func TestSyncPendingPaymentOrdersBackoffAndFairness(t *testing.T) {
	provider := &lifecycleTestProvider{
		descriptor: payment.Descriptor{
			ID: "alipay-page-pay", PluginID: "official-payment-alipay-page", PluginVersion: "2.0.0", Name: "支付宝", CheckoutMode: "redirect",
		},
		queryFn: func(request payment.QueryRequest) (payment.Result, error) {
			if request.MerchantOrderNo == "mch-old-query" {
				return payment.Result{}, payment.ErrOrderNotFound
			}
			return payment.Result{MerchantOrderNo: request.MerchantOrderNo}, nil
		},
	}
	fixture := newPaymentLifecycleFixture(t, provider, "", "")
	now := time.Now().UTC()
	expiresAt := now.Add(30 * time.Minute).Format(time.RFC3339)
	base := now.Add(-10 * time.Minute)
	orders := []paymentmodel.PaymentOrder{
		// A：旧插件版本，运行时校验提前失败，不可查询。
		func() paymentmodel.PaymentOrder {
			o := fixture.newOrder("old-runtime", "idem-old-runtime", paymentdto.PaymentOrderStatusPending, expiresAt)
			o.PluginVersion = "1.0.0"
			o.CreatedAt = base.Format(time.RFC3339)
			return o
		}(),
		// B：正常可查询。
		func() paymentmodel.PaymentOrder {
			o := fixture.newOrder("normal-b", "idem-normal-b", paymentdto.PaymentOrderStatusPending, expiresAt)
			o.CreatedAt = base.Add(time.Minute).Format(time.RFC3339)
			return o
		}(),
		// C：上游返回 ErrOrderNotFound 的提前失败订单。
		func() paymentmodel.PaymentOrder {
			o := fixture.newOrder("old-query", "idem-old-query", paymentdto.PaymentOrderStatusCreateFailed, expiresAt)
			o.MerchantOrderNo = "mch-old-query"
			o.CreatedAt = base.Add(2 * time.Minute).Format(time.RFC3339)
			return o
		}(),
		// D：正常可查询。
		func() paymentmodel.PaymentOrder {
			o := fixture.newOrder("normal-d", "idem-normal-d", paymentdto.PaymentOrderStatusPending, expiresAt)
			o.CreatedAt = base.Add(3 * time.Minute).Format(time.RFC3339)
			return o
		}(),
	}
	for i := range orders {
		if err := fixture.store.Create(&orders[i]).Error; err != nil {
			t.Fatal(err)
		}
	}

	wantOrder := []string{"old-runtime", "normal-b", "old-query", "normal-d"}
	wantFailed := []bool{true, false, true, false}
	for i, id := range wantOrder {
		result, err := fixture.svc.AdminSyncPendingPaymentOrdersContext(context.Background(), 1)
		if err != nil {
			t.Fatalf("sync #%d: %v", i+1, err)
		}
		if result.Scanned != 1 {
			t.Fatalf("sync #%d scanned=%d want 1", i+1, result.Scanned)
		}
		if wantFailed[i] {
			if result.FailedCount != 1 || len(result.Failed) != 1 || result.Failed[0].ID != id {
				t.Fatalf("sync #%d expected failed order %s, got %+v", i+1, id, result)
			}
		} else if result.Synced != 1 || result.FailedCount != 0 {
			t.Fatalf("sync #%d expected %s synced, got %+v", i+1, id, result)
		}
		stored, ok, loadErr := paymentrepository.NewStore(fixture.store).GetPaymentOrderByID(id)
		if loadErr != nil || !ok {
			t.Fatalf("reload %s: ok=%v err=%v", id, ok, loadErr)
		}
		queriedAt, parseErr := time.Parse(time.RFC3339, stored.LastQueriedAt)
		if parseErr != nil || time.Since(queriedAt) > time.Minute || time.Since(queriedAt) < -time.Minute {
			t.Fatalf("order %s last_queried_at=%q not recorded as recent UTC", id, stored.LastQueriedAt)
		}
	}
	// 立即重跑时四条订单都处于 30 秒退避窗口内，不应再扫描，也不应反复阻塞队首。
	throttled, err := fixture.svc.AdminSyncPendingPaymentOrdersContext(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if throttled.Scanned != 0 {
		t.Fatalf("orders inside backoff window must not be scanned again: %+v", throttled)
	}
	// A 从未触发上游查询，B 与 C 各查询一次，D 查询一次。
	if got := provider.queryCount(); got != 3 {
		t.Fatalf("upstream queries = %d, want 3 (B/C/D only)", got)
	}
}

func TestReconcileExpiredPaymentOrdersClosesAndRestoresOnRuntimeFailure(t *testing.T) {
	t.Run("closes through matching pinned runtime", func(t *testing.T) {
		provider := &lifecycleTestProvider{
			descriptor: payment.Descriptor{
				ID: "alipay-page-pay", PluginID: "official-payment-alipay-page", PluginVersion: "2.0.0", Name: "支付宝", CheckoutMode: "redirect",
			},
		}
		fixture := newPaymentLifecycleFixture(t, provider, "", "")
		order := fixture.newOrder("expired-close", "idem-expired-close", paymentdto.PaymentOrderStatusPending, time.Now().UTC().Add(-time.Minute).Format(time.RFC3339))
		if err := fixture.store.Create(&order).Error; err != nil {
			t.Fatal(err)
		}
		fixture.svc.reconcileExpiredPaymentOrders(fixture.store, context.Background())
		stored, ok, err := paymentrepository.NewStore(fixture.store).GetPaymentOrderByID(order.ID)
		if err != nil || !ok {
			t.Fatalf("reload: ok=%v err=%v", ok, err)
		}
		if stored.Status != paymentdto.PaymentOrderStatusClosed || stored.ClosedAt == "" {
			t.Fatalf("expired order status=%s closedAt=%q", stored.Status, stored.ClosedAt)
		}
		if provider.closeCount() != 1 {
			t.Fatalf("close calls = %d, want 1", provider.closeCount())
		}
	})

	t.Run("restores without switching plugin version", func(t *testing.T) {
		provider := &lifecycleTestProvider{
			descriptor: payment.Descriptor{
				ID: "alipay-page-pay", PluginID: "official-payment-alipay-page", PluginVersion: "2.0.0", Name: "支付宝", CheckoutMode: "redirect",
			},
		}
		fixture := newPaymentLifecycleFixture(t, provider, "official-payment-alipay-page", "1.0.0")
		order := fixture.newOrder("expired-old-plugin", "idem-expired-old-plugin", paymentdto.PaymentOrderStatusPending, time.Now().UTC().Add(-time.Minute).Format(time.RFC3339))
		if err := fixture.store.Create(&order).Error; err != nil {
			t.Fatal(err)
		}
		fixture.svc.reconcileExpiredPaymentOrders(fixture.store, context.Background())
		stored, ok, err := paymentrepository.NewStore(fixture.store).GetPaymentOrderByID(order.ID)
		if err != nil || !ok {
			t.Fatalf("reload: ok=%v err=%v", ok, err)
		}
		if stored.Status != paymentdto.PaymentOrderStatusPending || stored.LastError == "" {
			t.Fatalf("expired mismatched order must restore pending with runtime error, status=%s lastError=%q", stored.Status, stored.LastError)
		}
		if provider.queryCount() != 0 || provider.closeCount() != 0 {
			t.Fatalf("must not call mismatched plugin upstream: queries=%d closes=%d", provider.queryCount(), provider.closeCount())
		}
	})
}
