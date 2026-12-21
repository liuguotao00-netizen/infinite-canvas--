package application

import (
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	paymentdto "mfncanvas/internal/modules/payment/dto"
	payment "mfncanvas/internal/modules/payment/service/gateway"
	usersdto "mfncanvas/internal/modules/users/dto"
	usersrepository "mfncanvas/internal/modules/users/repository"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/database"
	kernel "mfncanvas/internal/platform/kernel"

	"gorm.io/gorm"
)

func TestProviderTradeNoPartialUniqueIndexSQLite(t *testing.T) {
	store := openPaymentTestStore(t)
	assertProviderTradeNoUniqueIndex(t, store)
	assertConcurrentTradeNoOnlyOneCredits(t, store, "sqlite-trade")
}

func TestProviderTradeNoPartialUniqueIndexPostgres(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("TEST_DATABASE_DSN"))
	if dsn == "" {
		t.Skip("TEST_DATABASE_DSN 未设置，跳过 PostgreSQL 渠道流水唯一测试")
	}
	previousKey := config.Cfg.DataEncryptKey
	if previousKey == "" {
		config.Cfg.DataEncryptKey = "mfncanvas-pg-test-key"
		t.Cleanup(func() { config.Cfg.DataEncryptKey = previousKey })
	}
	db, err := database.Open("postgres", dsn)
	if err != nil {
		t.Fatalf("open postgres: %v", err)
	}
	t.Cleanup(func() { _ = database.Close(db) })
	if err := database.Up(kernel.RootContext(), db); err != nil {
		t.Fatalf("migrate postgres: %v", err)
	}
	if err := usersrepository.EnsureDefaultUserGroup(db); err != nil {
		t.Fatal(err)
	}
	assertProviderTradeNoUniqueIndex(t, db)
	assertConcurrentTradeNoOnlyOneCredits(t, db, "pg-trade-"+kernel.PrefixedID("t"))
}

func assertProviderTradeNoUniqueIndex(t *testing.T, store *gorm.DB) {
	t.Helper()
	now := time.Now().UTC().Format(time.RFC3339)
	userID := "u-unique-" + kernel.PrefixedID("u")
	user := usersdto.User{ID: userID, Username: userID, Role: usersdto.UserRoleUser, Status: usersdto.UserStatusActive, CreatedAt: now}
	if err := store.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	trade := "uniq-" + kernel.PrefixedID("tr")
	first := paymentdto.PaymentOrder{
		ID: kernel.PrefixedID("po"), UserID: userID, MerchantOrderNo: kernel.PrefixedID("mch"), IdempotencyKey: kernel.PrefixedID("idem"),
		ProviderID: "alipay-page-pay", Status: paymentdto.PaymentOrderStatusPending, ProductKind: paymentdto.ProductKindCredits,
		ProductID: "prod-1", ProductName: "包", ProductSnapshotAt: now, Currency: "CNY", AmountFen: 100, ChargeAmountFen: 100, ChargeCurrency: "CNY",
		CreditsMicrocredits: 100, ProviderTradeNo: trade, CreatedAt: now, UpdatedAt: now,
	}
	second := first
	second.ID = kernel.PrefixedID("po")
	second.MerchantOrderNo = kernel.PrefixedID("mch")
	second.IdempotencyKey = kernel.PrefixedID("idem")
	if err := store.Create(&first).Error; err != nil {
		t.Fatal(err)
	}
	if err := store.Create(&second).Error; err == nil {
		t.Fatal("duplicate non-empty provider_trade_no must violate unique index")
	}
	emptyA := first
	emptyA.ID = kernel.PrefixedID("po")
	emptyA.MerchantOrderNo = kernel.PrefixedID("mch")
	emptyA.IdempotencyKey = kernel.PrefixedID("idem")
	emptyA.ProviderTradeNo = ""
	emptyB := emptyA
	emptyB.ID = kernel.PrefixedID("po")
	emptyB.MerchantOrderNo = kernel.PrefixedID("mch")
	emptyB.IdempotencyKey = kernel.PrefixedID("idem")
	if err := store.Create(&emptyA).Error; err != nil {
		t.Fatal(err)
	}
	if err := store.Create(&emptyB).Error; err != nil {
		t.Fatalf("empty provider_trade_no must remain non-unique: %v", err)
	}
}

func assertConcurrentTradeNoOnlyOneCredits(t *testing.T, store *gorm.DB, tradeNo string) {
	t.Helper()
	now := time.Now().UTC().Format(time.RFC3339)
	userID := "u-race-" + kernel.PrefixedID("u")
	user := usersdto.User{ID: userID, Username: userID, Role: usersdto.UserRoleUser, Status: usersdto.UserStatusActive, CreatedAt: now}
	if err := store.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	orders := []paymentdto.PaymentOrder{
		{ID: kernel.PrefixedID("po"), UserID: userID, MerchantOrderNo: kernel.PrefixedID("mch"), ProviderID: "alipay-page-pay", Status: paymentdto.PaymentOrderStatusPending, ProductKind: paymentdto.ProductKindCredits, ProductID: "prod-1", ProductName: "包", ProductSnapshotAt: now, Currency: "CNY", AmountFen: 100, ChargeAmountFen: 100, ChargeCurrency: "CNY", CreditsMicrocredits: 500_000, CreatedAt: now, UpdatedAt: now, IdempotencyKey: kernel.PrefixedID("idem")},
		{ID: kernel.PrefixedID("po"), UserID: userID, MerchantOrderNo: kernel.PrefixedID("mch"), ProviderID: "alipay-page-pay", Status: paymentdto.PaymentOrderStatusPending, ProductKind: paymentdto.ProductKindCredits, ProductID: "prod-1", ProductName: "包", ProductSnapshotAt: now, Currency: "CNY", AmountFen: 100, ChargeAmountFen: 100, ChargeCurrency: "CNY", CreditsMicrocredits: 500_000, CreatedAt: now, UpdatedAt: now, IdempotencyKey: kernel.PrefixedID("idem")},
	}
	for i := range orders {
		if err := store.Create(&orders[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range orders {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			errs[index] = payment.FulfillPaymentOrder(store, orders[index].MerchantOrderNo, tradeNo, "n", now)
		}(i)
	}
	wg.Wait()
	var credited int64
	if err := store.Model(&paymentdto.PaymentOrder{}).Where("provider_trade_no = ?", tradeNo).Count(&credited).Error; err != nil {
		t.Fatal(err)
	}
	if credited != 1 {
		t.Fatalf("shared trade credited %d orders, errs=%v", credited, errs)
	}
}
