package application

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	billingdto "mfncanvas/internal/modules/billing/dto"
	paymentdto "mfncanvas/internal/modules/payment/dto"
	paymentmodel "mfncanvas/internal/modules/payment/model"
	paymentrepository "mfncanvas/internal/modules/payment/repository"
	paymentsvc "mfncanvas/internal/modules/payment/service"
	payment "mfncanvas/internal/modules/payment/service/gateway"
	kernel "mfncanvas/internal/platform/kernel"
)

func stateProvider() *lifecycleTestProvider {
	return &lifecycleTestProvider{
		descriptor: payment.Descriptor{
			ID: "alipay-page-pay", PluginID: "official-payment-alipay-page", PluginVersion: "2.0.0", Name: "支付宝", CheckoutMode: "redirect",
		},
		checkout: payment.CheckoutResult{Mode: "redirect", Value: "https://pay.example/state-checkout"},
	}
}

func seedStateOrder(t *testing.T, fixture paymentLifecycleFixture, id, key string, status paymentdto.PaymentOrderStatus, expiresAt, checkoutExpiresAt string) paymentmodel.PaymentOrder {
	t.Helper()
	order := fixture.newOrder(id, key, status, expiresAt)
	order.CheckoutExpiresAt = checkoutExpiresAt
	if status == paymentdto.PaymentOrderStatusPending || status == paymentdto.PaymentOrderStatusCreateFailed {
		order.CheckoutValue = "https://pay.example/old-checkout"
		order.CheckoutMode = "redirect"
	}
	if err := fixture.store.Create(&order).Error; err != nil {
		t.Fatal(err)
	}
	return order
}

func seedStateProduct(t *testing.T, fixture paymentLifecycleFixture) billingdto.TopupProduct {
	t.Helper()
	product := billingdto.TopupProduct{
		ID: "prod-state", Name: "算力包", Kind: billingdto.TopupProductKindCredits, AmountFen: 100, Currency: "CNY",
		CreditsMicrocredits: 2_000_000, Enabled: true, SaleStrategy: billingdto.TopupSaleStrategyUnlimited, UpdatedAt: paymentNowUTC(),
	}
	seedTopupProduct(t, fixture.store, product)
	return product
}

func isConflict(err error) bool {
	var appErr *kernel.AppError
	return errors.As(err, &appErr) && appErr.Status == http.StatusConflict
}

func TestResumeCreateFailedPaymentOrderRejectedWhenFiveActiveOrdersExist(t *testing.T) {
	provider := stateProvider()
	fixture := newPaymentLifecycleFixture(t, provider, "", "")
	now := time.Now().UTC()
	expiresAt := now.Add(20 * time.Minute).Format(time.RFC3339)
	// 五笔活跃订单覆盖 created/pending/closing 三种计数状态。
	statuses := []paymentdto.PaymentOrderStatus{
		paymentdto.PaymentOrderStatusCreated, paymentdto.PaymentOrderStatusPending,
		paymentdto.PaymentOrderStatusPending, paymentdto.PaymentOrderStatusClosing,
		paymentdto.PaymentOrderStatusCreated,
	}
	for i, status := range statuses {
		seedStateOrder(t, fixture, fmt.Sprintf("ord-active-%d", i), fmt.Sprintf("idem-active-%d", i), status, expiresAt, expiresAt)
	}
	failed := seedStateOrder(t, fixture, "ord-failed", "idem-failed", paymentdto.PaymentOrderStatusCreateFailed, expiresAt, now.Add(-time.Minute).Format(time.RFC3339))

	// 幂等重放 create_failed 订单会尝试恢复 pending，必须复核五单准入拒绝且不调用渠道。
	_, err := fixture.svc.CreatePaymentOrderContext(context.Background(), fixture.user.ID, paymentsvc.CreatePaymentOrderRequest{
		ProductID: failed.ProductID, ProviderID: failed.ProviderID, IdempotencyKey: failed.IdempotencyKey,
	})
	if err == nil || !isConflict(err) {
		t.Fatalf("resume with five active orders err = %v, want 409 conflict", err)
	}
	if got := len(provider.createRequests()); got != 0 {
		t.Fatalf("quota-rejected resume must not call checkout, creates=%d", got)
	}
	stored, ok, loadErr := paymentrepository.NewStore(fixture.store).GetPaymentOrderByID(failed.ID)
	if loadErr != nil || !ok {
		t.Fatalf("reload failed order: ok=%v err=%v", ok, loadErr)
	}
	if stored.Status != paymentdto.PaymentOrderStatusCreateFailed {
		t.Fatalf("failed order status = %s, want create_failed", stored.Status)
	}
	var active int64
	if err := fixture.store.Model(&paymentmodel.PaymentOrder{}).
		Where("user_id = ? AND status IN ?", fixture.user.ID, []paymentdto.PaymentOrderStatus{
			paymentdto.PaymentOrderStatusCreated, paymentdto.PaymentOrderStatusPending, paymentdto.PaymentOrderStatusClosing,
		}).Count(&active).Error; err != nil || active != 5 {
		t.Fatalf("active orders = %d err=%v, want 5", active, err)
	}
}

func TestConcurrentActivationOfCreateFailedAndNewOrderSharesFiveOrderLimit(t *testing.T) {
	provider := stateProvider()
	fixture := newPaymentLifecycleFixture(t, provider, "", "")
	product := seedStateProduct(t, fixture)
	now := time.Now().UTC()
	expiresAt := now.Add(20 * time.Minute).Format(time.RFC3339)
	for i := 0; i < 4; i++ {
		order := fixture.newOrder(fmt.Sprintf("ord-state-active-%d", i), fmt.Sprintf("idem-state-active-%d", i), paymentdto.PaymentOrderStatusPending, expiresAt)
		order.ProductID, order.ProductName, order.AmountFen, order.Currency = product.ID, product.Name, product.AmountFen, product.Currency
		order.ProductSnapshotAt, order.CreditsMicrocredits = product.UpdatedAt, product.CreditsMicrocredits
		order.ChargeAmountFen, order.ChargeCurrency = product.AmountFen, product.Currency
		if err := fixture.store.Create(&order).Error; err != nil {
			t.Fatal(err)
		}
	}
	failed := fixture.newOrder("ord-state-failed", "idem-state-failed", paymentdto.PaymentOrderStatusCreateFailed, expiresAt)
	failed.ProductID, failed.ProductName, failed.AmountFen, failed.Currency = product.ID, product.Name, product.AmountFen, product.Currency
	failed.ProductSnapshotAt, failed.CreditsMicrocredits = product.UpdatedAt, product.CreditsMicrocredits
	failed.ChargeAmountFen, failed.ChargeCurrency = product.AmountFen, product.Currency
	if err := fixture.store.Create(&failed).Error; err != nil {
		t.Fatal(err)
	}

	start := make(chan struct{})
	var wg sync.WaitGroup
	var refreshErr, createErr error
	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start
		_, refreshErr = fixture.svc.RefreshPaymentOrderPayContext(context.Background(), fixture.user.ID, failed.ID)
	}()
	go func() {
		defer wg.Done()
		<-start
		_, createErr = fixture.svc.CreatePaymentOrderContext(context.Background(), fixture.user.ID, paymentsvc.CreatePaymentOrderRequest{
			ProductID: product.ID, ProviderID: provider.descriptor.ID, IdempotencyKey: "idem-state-new",
		})
	}()
	close(start)
	wg.Wait()

	successes, conflicts := 0, 0
	for _, err := range []error{refreshErr, createErr} {
		if err == nil {
			successes++
		} else if isConflict(err) {
			conflicts++
		} else {
			t.Fatalf("unexpected concurrent activation error: %v", err)
		}
	}
	if successes != 1 || conflicts != 1 {
		t.Fatalf("successes=%d conflicts=%d refreshErr=%v createErr=%v", successes, conflicts, refreshErr, createErr)
	}
	var active int64
	if err := fixture.store.Model(&paymentmodel.PaymentOrder{}).
		Where("user_id = ? AND status IN ?", fixture.user.ID, []paymentdto.PaymentOrderStatus{
			paymentdto.PaymentOrderStatusCreated, paymentdto.PaymentOrderStatusPending, paymentdto.PaymentOrderStatusClosing,
		}).Count(&active).Error; err != nil || active != maxActivePaymentOrdersPerUser {
		t.Fatalf("active orders = %d err=%v, want %d", active, err, maxActivePaymentOrdersPerUser)
	}
	storedFailed, _, _ := paymentrepository.NewStore(fixture.store).GetPaymentOrderByID(failed.ID)
	if refreshErr == nil && storedFailed.Status != paymentdto.PaymentOrderStatusPending {
		t.Fatalf("successful refresh must activate failed order, got %s", storedFailed.Status)
	}
	if refreshErr != nil && storedFailed.Status != paymentdto.PaymentOrderStatusCreateFailed {
		t.Fatalf("rejected refresh must keep create_failed, got %s", storedFailed.Status)
	}
}

func TestConcurrentRefreshCreateFailedOrdersKeepsActiveLimit(t *testing.T) {
	provider := stateProvider()
	fixture := newPaymentLifecycleFixture(t, provider, "", "")
	now := time.Now().UTC()
	expiresAt := now.Add(20 * time.Minute).Format(time.RFC3339)
	for i := 0; i < 4; i++ {
		seedStateOrder(t, fixture, fmt.Sprintf("ord-state-a-%d", i), fmt.Sprintf("idem-state-a-%d", i), paymentdto.PaymentOrderStatusPending, expiresAt, expiresAt)
	}
	first := seedStateOrder(t, fixture, "ord-state-cf-1", "idem-state-cf-1", paymentdto.PaymentOrderStatusCreateFailed, expiresAt, expiresAt)
	second := seedStateOrder(t, fixture, "ord-state-cf-2", "idem-state-cf-2", paymentdto.PaymentOrderStatusCreateFailed, expiresAt, expiresAt)

	start := make(chan struct{})
	var wg sync.WaitGroup
	errs := make([]error, 2)
	wg.Add(2)
	for i, id := range []string{first.ID, second.ID} {
		go func(index int, orderID string) {
			defer wg.Done()
			<-start
			_, errs[index] = fixture.svc.RefreshPaymentOrderPayContext(context.Background(), fixture.user.ID, orderID)
		}(i, id)
	}
	close(start)
	wg.Wait()

	successes, conflicts := 0, 0
	for _, err := range errs {
		if err == nil {
			successes++
		} else if isConflict(err) {
			conflicts++
		} else {
			t.Fatalf("unexpected concurrent refresh error: %v", err)
		}
	}
	if successes != 1 || conflicts != 1 {
		t.Fatalf("successes=%d conflicts=%d errs=%v", successes, conflicts, errs)
	}
	var active, failedCount int64
	if err := fixture.store.Model(&paymentmodel.PaymentOrder{}).
		Where("user_id = ? AND status IN ?", fixture.user.ID, []paymentdto.PaymentOrderStatus{
			paymentdto.PaymentOrderStatusCreated, paymentdto.PaymentOrderStatusPending, paymentdto.PaymentOrderStatusClosing,
		}).Count(&active).Error; err != nil || active != maxActivePaymentOrdersPerUser {
		t.Fatalf("active orders = %d err=%v, want %d", active, err, maxActivePaymentOrdersPerUser)
	}
	if err := fixture.store.Model(&paymentmodel.PaymentOrder{}).
		Where("user_id = ? AND status = ?", fixture.user.ID, paymentdto.PaymentOrderStatusCreateFailed).Count(&failedCount).Error; err != nil || failedCount != 1 {
		t.Fatalf("create_failed orders = %d err=%v, want 1", failedCount, err)
	}
}

func TestResumeAndRefreshPaymentOrderDeadlineBoundaries(t *testing.T) {
	provider := stateProvider()
	fixture := newPaymentLifecycleFixture(t, provider, "", "")
	now := time.Now().UTC().Truncate(time.Second)
	orderExpiresAt := now.Add(10 * time.Minute)
	// 订单未过期但收银台较短期限已过：幂等重放必须拒绝，主动刷新可生成不晚于订单期限的新收银台。
	shortExpiredCheckout := now.Add(-time.Minute).Format(time.RFC3339)
	order := seedStateOrder(t, fixture, "ord-short-checkout", "idem-short-checkout", paymentdto.PaymentOrderStatusPending, orderExpiresAt.Format(time.RFC3339), shortExpiredCheckout)

	if _, err := fixture.svc.CreatePaymentOrderContext(context.Background(), fixture.user.ID, paymentsvc.CreatePaymentOrderRequest{
		ProductID: order.ProductID, ProviderID: order.ProviderID, IdempotencyKey: order.IdempotencyKey,
	}); err == nil || !strings.Contains(err.Error(), "过期") {
		t.Fatalf("resume with expired checkout window err = %v, want expired", err)
	}
	if got := len(provider.createRequests()); got != 0 {
		t.Fatalf("expired resume must not call checkout, creates=%d", got)
	}
	result, err := fixture.svc.RefreshPaymentOrderPayContext(context.Background(), fixture.user.ID, order.ID)
	if err != nil {
		t.Fatalf("refresh after checkout window expiry: %v", err)
	}
	if result.QRCode != "https://pay.example/state-checkout" {
		t.Fatalf("refresh result = %+v", result)
	}
	creates := provider.createRequests()
	if len(creates) != 1 || !creates[0].ExpiresAt.Equal(orderExpiresAt) {
		t.Fatalf("checkout deadlines = %+v, want original %s", creates, orderExpiresAt)
	}
	stored, _, _ := paymentrepository.NewStore(fixture.store).GetPaymentOrderByID(order.ID)
	if stored.ExpiresAt != orderExpiresAt.Format(time.RFC3339) || stored.CheckoutExpiresAt != orderExpiresAt.Format(time.RFC3339) {
		t.Fatalf("refresh extended order deadline: expires=%q checkout=%q", stored.ExpiresAt, stored.CheckoutExpiresAt)
	}

	// 订单期限本身过期：幂等重放与刷新都必须拒绝且不调用渠道。
	expired := seedStateOrder(t, fixture, "ord-expired", "idem-expired", paymentdto.PaymentOrderStatusPending, now.Add(-time.Minute).Format(time.RFC3339), now.Add(-2*time.Minute).Format(time.RFC3339))
	beforeCreates := len(provider.createRequests())
	if _, err := fixture.svc.CreatePaymentOrderContext(context.Background(), fixture.user.ID, paymentsvc.CreatePaymentOrderRequest{
		ProductID: expired.ProductID, ProviderID: expired.ProviderID, IdempotencyKey: expired.IdempotencyKey,
	}); err == nil || !strings.Contains(err.Error(), "过期") {
		t.Fatalf("expired resume err = %v, want expired", err)
	}
	if _, err := fixture.svc.RefreshPaymentOrderPayContext(context.Background(), fixture.user.ID, expired.ID); err == nil || !strings.Contains(err.Error(), "过期") {
		t.Fatalf("expired refresh err = %v, want expired", err)
	}
	failedExpired := seedStateOrder(t, fixture, "ord-cf-expired", "idem-cf-expired", paymentdto.PaymentOrderStatusCreateFailed, now.Add(-time.Minute).Format(time.RFC3339), now.Add(-time.Minute).Format(time.RFC3339))
	if _, err := fixture.svc.RefreshPaymentOrderPayContext(context.Background(), fixture.user.ID, failedExpired.ID); err == nil || !strings.Contains(err.Error(), "过期") {
		t.Fatalf("expired create_failed refresh err = %v, want expired", err)
	}
	if got := len(provider.createRequests()); got != beforeCreates {
		t.Fatalf("expired orders must not call checkout, creates=%d want %d", got, beforeCreates)
	}
}

func TestRefreshPaymentOrderRejectsProviderExpiredCheckout(t *testing.T) {
	provider := stateProvider()
	provider.checkout = payment.CheckoutResult{Mode: "redirect", Value: "https://pay.example/expired", ExpiresAt: time.Now().UTC().Add(-time.Minute)}
	fixture := newPaymentLifecycleFixture(t, provider, "", "")
	now := time.Now().UTC()
	orderExpiresAt := now.Add(10 * time.Minute).Format(time.RFC3339)
	order := seedStateOrder(t, fixture, "ord-expired-checkout-result", "idem-expired-checkout-result", paymentdto.PaymentOrderStatusPending, orderExpiresAt, orderExpiresAt)

	if _, err := fixture.svc.RefreshPaymentOrderPayContext(context.Background(), fixture.user.ID, order.ID); err == nil || !strings.Contains(err.Error(), "过期") {
		t.Fatalf("refresh with expired provider checkout err = %v, want expired", err)
	}
	stored, _, _ := paymentrepository.NewStore(fixture.store).GetPaymentOrderByID(order.ID)
	if stored.Status != paymentdto.PaymentOrderStatusPending || stored.CheckoutValue != "https://pay.example/old-checkout" || stored.CheckoutExpiresAt != orderExpiresAt || stored.ExpiresAt != orderExpiresAt {
		t.Fatalf("expired provider checkout must not overwrite stored order: %+v", stored)
	}
}

func TestCreatePaymentOrderRejectsProviderExpiredCheckout(t *testing.T) {
	provider := stateProvider()
	provider.checkout = payment.CheckoutResult{Mode: "redirect", Value: "https://pay.example/expired", ExpiresAt: time.Now().UTC().Add(-time.Minute)}
	fixture := newPaymentLifecycleFixture(t, provider, "", "")
	product := seedStateProduct(t, fixture)
	if _, err := fixture.svc.CreatePaymentOrderContext(context.Background(), fixture.user.ID, paymentsvc.CreatePaymentOrderRequest{
		ProductID: product.ID, ProviderID: provider.descriptor.ID, IdempotencyKey: "idem-create-expired-checkout",
	}); err == nil || !strings.Contains(err.Error(), "过期") {
		t.Fatalf("create with expired provider checkout err = %v, want expired", err)
	}
	created, err := paymentrepository.FindPaymentOrderByUserIdempotency(fixture.store, fixture.user.ID, "idem-create-expired-checkout")
	if err != nil || created == nil {
		t.Fatalf("load created order: err=%v", err)
	}
	if created.Status != paymentdto.PaymentOrderStatusCreateFailed || created.CheckoutValue != "" {
		t.Fatalf("expired checkout create order = status %s checkout %q, want create_failed without checkout", created.Status, created.CheckoutValue)
	}
}
