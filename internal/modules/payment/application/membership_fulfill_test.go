package application

import (
	"sync"
	"testing"
	"time"

	billingdto "mfncanvas/internal/modules/billing/dto"
	paymentdto "mfncanvas/internal/modules/payment/dto"
	paymentmodel "mfncanvas/internal/modules/payment/model"
	paymentrepository "mfncanvas/internal/modules/payment/repository"
	payment "mfncanvas/internal/modules/payment/service/gateway"
	usersdto "mfncanvas/internal/modules/users/dto"
)

func TestConcurrentMembershipFulfillSerializesRenewalChain(t *testing.T) {
	store := openPaymentTestStore(t)
	base := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	baseStr := base.Format(time.RFC3339)
	user := usersdto.User{
		ID: "u-membership-race", Username: "membership-race", Role: usersdto.UserRoleUser,
		Status: usersdto.UserStatusActive, UserGroup: usersdto.DefaultUserGroupCode, CreatedAt: baseStr,
	}
	if err := store.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	if err := store.Table("user_groups").Create(&usersdto.UserGroup{
		ID: "ug-vip", Code: "vip", Name: "VIP 组", RatioBasisPoints: 10000, AllChannels: true, CreatedAt: baseStr, UpdatedAt: baseStr,
	}).Error; err != nil {
		t.Fatal(err)
	}
	snapshot := "2026-12-01T00:00:00Z"
	product := billingdto.TopupProduct{
		ID: "membership-month", Name: "月卡", Kind: billingdto.TopupProductKindMembership,
		Enabled: true, Currency: "CNY", AmountFen: 100, MembershipDays: 30, MembershipGroup: "vip",
		CreditsMicrocredits: 1_000_000, SaleStrategy: billingdto.TopupSaleStrategyUnlimited, UpdatedAt: snapshot,
	}
	seedTopupProduct(t, store, product)
	makeOrder := func(id, merchant string) paymentmodel.PaymentOrder {
		return paymentmodel.PaymentOrder{
			ID: id, UserID: user.ID, IdempotencyKey: "idem-" + id, MerchantOrderNo: merchant,
			ProductID: product.ID, ProductName: product.Name, ProductKind: paymentdto.ProductKindMembership,
			ProductSnapshotAt: snapshot, MembershipDays: 30, MembershipGroup: "vip", CreditsMicrocredits: 1_000_000,
			AmountFen: 100, Currency: "CNY", ChargeAmountFen: 100, ChargeCurrency: "CNY",
			Status: paymentdto.PaymentOrderStatusPending, ProviderID: "alipay-page-pay",
			CreatedAt: baseStr, UpdatedAt: baseStr,
		}
	}
	orders := []paymentmodel.PaymentOrder{
		makeOrder("ord-membership-1", "mch-membership-1"),
		makeOrder("ord-membership-2", "mch-membership-2"),
	}
	for i := range orders {
		if err := store.Create(&orders[i]).Error; err != nil {
			t.Fatal(err)
		}
	}

	var wg sync.WaitGroup
	errs := make([]error, len(orders))
	start := make(chan struct{})
	for i := range orders {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			<-start
			errs[index] = payment.FulfillPaymentOrder(store, orders[index].MerchantOrderNo, "trade-membership-"+orders[index].ID, "notify:membership", baseStr)
		}(i)
	}
	close(start)
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("fulfill #%d: %v", i+1, err)
		}
	}

	var stored []paymentmodel.PaymentOrder
	if err := store.Where("user_id = ?", user.ID).Order("membership_starts_at asc").Find(&stored).Error; err != nil {
		t.Fatal(err)
	}
	if len(stored) != 2 {
		t.Fatalf("orders = %d, want 2", len(stored))
	}
	firstStart, _ := time.Parse(time.RFC3339, stored[0].MembershipStartsAt)
	firstEnd, _ := time.Parse(time.RFC3339, stored[0].MembershipEndsAt)
	secondStart, _ := time.Parse(time.RFC3339, stored[1].MembershipStartsAt)
	secondEnd, _ := time.Parse(time.RFC3339, stored[1].MembershipEndsAt)
	wantFirstEnd := base.Add(30 * 24 * time.Hour)
	wantSecondEnd := base.Add(60 * 24 * time.Hour)
	if !firstStart.Equal(base) || !firstEnd.Equal(wantFirstEnd) || !secondStart.Equal(firstEnd) || !secondEnd.Equal(wantSecondEnd) {
		t.Fatalf("renewal windows overlap or lost: first=%s..%s second=%s..%s", firstStart, firstEnd, secondStart, secondEnd)
	}
	var updatedUser usersdto.User
	if err := store.Where("id = ?", user.ID).First(&updatedUser).Error; err != nil {
		t.Fatal(err)
	}
	if updatedUser.MembershipUntil != wantSecondEnd.Format(time.RFC3339) {
		t.Fatalf("user membership_until = %q, want %q", updatedUser.MembershipUntil, wantSecondEnd.Format(time.RFC3339))
	}
	if updatedUser.UserGroup != usersdto.DefaultUserGroupCode {
		t.Fatalf("membership fulfillment must not overwrite base user group, got %q", updatedUser.UserGroup)
	}

	repo := paymentrepository.NewStore(store)
	group, endsAt, ok, err := repo.ActiveMembershipFromPaymentOrders(user.ID, base.Add(24*time.Hour))
	if err != nil || !ok || group != "vip" || endsAt != wantFirstEnd.Format(time.RFC3339) {
		t.Fatalf("active membership during first window = (%q,%q,%v,%v)", group, endsAt, ok, err)
	}
	group, endsAt, ok, err = repo.ActiveMembershipFromPaymentOrders(user.ID, base.Add(31*24*time.Hour))
	if err != nil || !ok || group != "vip" || endsAt != wantSecondEnd.Format(time.RFC3339) {
		t.Fatalf("active membership during second window = (%q,%q,%v,%v)", group, endsAt, ok, err)
	}
	if group, endsAt, ok, err := repo.ActiveMembershipFromPaymentOrders(user.ID, wantSecondEnd.Add(time.Second)); err != nil || ok || group != "" || endsAt != "" {
		t.Fatalf("expired membership must fall back inactive, got (%q,%q,%v,%v)", group, endsAt, ok, err)
	}
	var bonusLedgers int64
	if err := store.Model(&billingdto.CreditLedgerEntry{}).
		Where("user_id = ? AND type = ?", user.ID, billingdto.CreditLedgerMembershipBonus).Count(&bonusLedgers).Error; err != nil || bonusLedgers != 2 {
		t.Fatalf("membership bonus ledger rows = %d err=%v, want 2", bonusLedgers, err)
	}
}
