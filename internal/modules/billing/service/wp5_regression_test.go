package service

import (
	"errors"
	"mfncanvas/internal/testutil/testdb"
	"testing"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingmodel "mfncanvas/internal/modules/billing/model"
	billingrepository "mfncanvas/internal/modules/billing/repository"
	usersdto "mfncanvas/internal/modules/users/dto"
	kernel "mfncanvas/internal/platform/kernel"
)

func TestReserveBillingIdempotencyConflictThroughPricing(t *testing.T) {
	store := testdb.OpenTestDB(t)
	svc := NewPricing(store, PricingDeps{Catalog: fakePricingCatalog{items: map[string]*billingdto.ChannelPricing{
		"ch1\x00m1": billingPricingFixture("ch1", "m1"),
	}}, Users: defaultPricingUsers()})
	for _, user := range []string{"u1", "u2"} {
		if _, err := billingrepository.NewStore(store).AddPoolAvailable(user, billingdto.CreditPoolGeneral, 10_000_000); err != nil {
			t.Fatal(err)
		}
	}
	base := ReserveBillingRequest{UserID: "u1", IdempotencyKey: "idem-shared", ModelKey: "m1", Capability: "text", ChannelID: "ch1", Quantity: 1, PriceTierID: "tier-1"}
	first, err := svc.ReserveBillingForModel(base)
	if err != nil {
		t.Fatal(err)
	}
	replay, err := svc.ReserveBillingForModel(base)
	if err != nil || replay.ID != first.ID {
		t.Fatalf("replay=%+v err=%v", replay, err)
	}
	changed := base
	changed.Quantity = 2
	_, err = svc.ReserveBillingForModel(changed)
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonIdempotencyKeyConflict || appErr.Status != kernel.CodeConflict {
		t.Fatalf("same key different params err=%v", err)
	}
	otherUser := base
	otherUser.UserID = "u2"
	other, err := svc.ReserveBillingForModel(otherUser)
	if err != nil || other.ID == first.ID || other.RequestHash == "" {
		t.Fatalf("other user order=%+v err=%v", other, err)
	}
}

func TestInventoryProductNewAndStockEditWithoutOrderRecalculation(t *testing.T) {
	store := testdb.OpenTestDB(t)
	svc := NewTopupService(store, TopupDeps{Settings: fakeSalesSettings{}})
	admin := usersdto.Actor{ID: "admin", Role: "admin"}
	saved, err := svc.AdminSaveTopupProduct(admin, TopupProductRequest{
		Name: "限量充值", Kind: billingdto.TopupProductKindCredits, AmountFen: 1000, Currency: "CNY",
		CreditsMicrocredits: 100_000_000, Enabled: true, SaleStrategy: billingdto.TopupSaleStrategyInventory, StockTotal: 5,
	})
	if err != nil {
		t.Fatalf("create inventory product: %v", err)
	}
	if saved.StockRemaining != 5 || saved.StockTotal != 5 {
		t.Fatalf("new inventory stock = %+v", saved)
	}
	// 下单预留 2 件（支付事务内锁商品原子扣减余量）。
	for i := 0; i < 2; i++ {
		if err := store.Transaction(func(tx *gorm.DB) error {
			_, reserveErr := ReserveProduct(tx, saved.ID, false, false, func(PaymentTopupProductView) error { return nil })
			return reserveErr
		}); err != nil {
			t.Fatalf("reserve stock: %v", err)
		}
	}
	item, _ := billingrepository.NewStore(store).GetTopupProduct(saved.ID)
	if item.StockRemaining != 3 {
		t.Fatalf("after reserve stock=%d", item.StockRemaining)
	}
	// 编辑总库存：按已占用 2 件重算可售余量，不依赖订单重算端口；调低到低于已占用必须拒绝。
	updated, err := svc.AdminSaveTopupProduct(admin, TopupProductRequest{
		ID: saved.ID, Name: "限量充值", Kind: billingdto.TopupProductKindCredits, AmountFen: 1000, Currency: "CNY",
		CreditsMicrocredits: 100_000_000, Enabled: true, SaleStrategy: billingdto.TopupSaleStrategyInventory, StockTotal: 10,
	})
	if err != nil {
		t.Fatalf("update stock: %v", err)
	}
	if updated.StockRemaining != 8 {
		t.Fatalf("updated remaining=%d want 8", updated.StockRemaining)
	}
	if _, err := svc.AdminSaveTopupProduct(admin, TopupProductRequest{
		ID: saved.ID, Name: "限量充值", Kind: billingdto.TopupProductKindCredits, AmountFen: 1000, Currency: "CNY",
		CreditsMicrocredits: 100_000_000, Enabled: true, SaleStrategy: billingdto.TopupSaleStrategyInventory, StockTotal: 1,
	}); err == nil {
		t.Fatal("stock below occupied must be rejected")
	}
	// 会员卡拒绝库存销售策略。
	if err := store.Create(&billingmodel.TopupProduct{ID: "membership-month", Name: "月卡", Kind: billingdto.TopupProductKindMembership, AmountFen: 100, Enabled: true, SaleStrategy: billingdto.TopupSaleStrategyInventory}).Error; err != nil {
		t.Fatal(err)
	}
	membership := NewMembershipService(store, MembershipDeps{Users: fakeAccountDirectory{exists: true}})
	if _, err := membership.AdminSaveMembershipCard(admin, "month", billingdto.MembershipCard{
		MembershipGroup: "vip", AmountFen: 990, Currency: "CNY", Enabled: true,
	}); err == nil {
		t.Fatal("membership card must reject inventory sale strategy")
	}
}

func TestCreditPolicyMultiplierFallsBackToDefault(t *testing.T) {
	store := testdb.OpenTestDB(t)
	got, err := CreditPolicyMultiplier(store, "m-default")
	if err != nil || got != 10000 {
		t.Fatalf("default multiplier=%d err=%v", got, err)
	}
}

func TestRedeemCodeUsesIntegerMicrocredits(t *testing.T) {
	store := testdb.OpenTestDB(t)
	if err := store.Exec("INSERT INTO users (id, username, role, status) VALUES ('u1', 'u1', 'user', 'active')").Error; err != nil {
		t.Fatal(err)
	}
	admin := usersdto.Actor{ID: "admin", Role: "admin"}
	if _, err := AdminCreateRedeemBatch(store, admin, CreateRedeemBatchRequest{AmountMicrocredits: 0, Count: 1}); err == nil {
		t.Fatal("zero amount must be rejected (no float credits path)")
	}
	created, err := AdminCreateRedeemBatch(store, admin, CreateRedeemBatchRequest{AmountMicrocredits: 1_500_000, Count: 1, Note: "整数额度"})
	if err != nil || len(created.Codes) != 1 {
		t.Fatalf("create batch=%+v err=%v", created, err)
	}
	result, err := ApplyRedeemCode(store, usersdto.Actor{ID: "u1", Role: "user"}, created.Codes[0], "127.0.0.1")
	if err != nil || result.AmountMicrocredits != 1_500_000 {
		t.Fatalf("redeem result=%+v err=%v", result, err)
	}
}
