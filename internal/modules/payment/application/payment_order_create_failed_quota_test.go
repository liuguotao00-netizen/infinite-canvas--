package application

import (
	"context"
	"fmt"
	"testing"
	"time"

	paymentdto "mfncanvas/internal/modules/payment/dto"
	paymentrepository "mfncanvas/internal/modules/payment/repository"
	paymentsvc "mfncanvas/internal/modules/payment/service"
)

// TestCreateNewOrderRejectedWhenFiveCreateFailedOrdersExist 验证 5 笔 create_failed 订单占满单用户五单上限：
//   - 新建第 6 笔订单必须返回 409 拒绝（防刷爆未支付单/占库存）；
//   - 对已在五单名额内的既有 create_failed 订单，仍允许发起恢复/继续支付。
func TestCreateNewOrderRejectedWhenFiveCreateFailedOrdersExist(t *testing.T) {
	provider := stateProvider()
	fixture := newPaymentLifecycleFixture(t, provider, "", "")
	product := seedStateProduct(t, fixture)
	now := time.Now().UTC()
	expiresAt := now.Add(20 * time.Minute).Format(time.RFC3339)

	var firstFailedID string
	for i := 0; i < maxActivePaymentOrdersPerUser; i++ {
		order := fixture.newOrder(
			fmt.Sprintf("ord-cf-limit-%d", i),
			fmt.Sprintf("idem-cf-limit-%d", i),
			paymentdto.PaymentOrderStatusCreateFailed,
			expiresAt,
		)
		order.ProductID, order.ProductName, order.AmountFen, order.Currency = product.ID, product.Name, product.AmountFen, product.Currency
		order.ProductSnapshotAt, order.CreditsMicrocredits = product.UpdatedAt, product.CreditsMicrocredits
		order.ChargeAmountFen, order.ChargeCurrency = product.AmountFen, product.Currency
		if err := fixture.store.Create(&order).Error; err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			firstFailedID = order.ID
		}
	}

	// 新建第 6 笔必须被 409 拦截，且不调用支付网关。
	if _, err := fixture.svc.CreatePaymentOrderContext(context.Background(), fixture.user.ID, paymentsvc.CreatePaymentOrderRequest{
		ProductID: product.ID, ProviderID: provider.descriptor.ID, IdempotencyKey: "idem-cf-sixth",
	}); err == nil || !isConflict(err) {
		t.Fatalf("creating 6th order when 5 create_failed orders exist err = %v, want 409 conflict", err)
	}
	if got := len(provider.createRequests()); got != 0 {
		t.Fatalf("quota-rejected 6th order must not call checkout, got %d", got)
	}

	// 恢复已在五单名额内的既有 create_failed 订单仍应放行成功。
	resumed, err := fixture.svc.RefreshPaymentOrderPayContext(context.Background(), fixture.user.ID, firstFailedID)
	if err != nil {
		t.Fatalf("resuming existing create_failed order within 5-order quota failed: %v", err)
	}
	if resumed.OrderID != firstFailedID {
		t.Fatalf("resumed orderId = %q, want %q", resumed.OrderID, firstFailedID)
	}
	reloaded, ok, loadErr := paymentrepository.NewStore(fixture.store).GetPaymentOrderByID(firstFailedID)
	if loadErr != nil || !ok || reloaded.Status != paymentdto.PaymentOrderStatusPending {
		t.Fatalf("reloaded resumed order = %+v ok=%v err=%v, want status=pending", reloaded, ok, loadErr)
	}
}
