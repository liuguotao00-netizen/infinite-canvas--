package storage

import (
	"errors"
	storagemodel "mfncanvas/internal/modules/storage/model"
	"mfncanvas/internal/testutil/testdb"
	"testing"

	"gorm.io/gorm"
)

func TestCapacityPurchaseRollbackAndReplay(t *testing.T) {
	db := testdb.OpenTestDB(t)
	purchase := CapacityPurchase{UserID: "test-user", OrderID: "test-order", Reference: "payment:provider:order", Bytes: 1024, Days: 30}
	abort := errors.New("模拟订单状态更新失败")
	apply := func(tx *gorm.DB) error { return GrantPurchasedCapacity(tx, purchase) }
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := apply(tx); err != nil {
			return err
		}
		return abort
	})
	if !errors.Is(err, abort) {
		t.Fatal(err)
	}
	check := func(count int) {
		t.Helper()
		var grants []storagemodel.UserStorageGrant
		if err := db.Where("reference_key = ?", purchase.Reference).Find(&grants).Error; err != nil {
			t.Fatal(err)
		}
		if len(grants) != count {
			t.Fatalf("授权数 %d，期望 %d", len(grants), count)
		}
		if count == 1 && (grants[0].Bytes != purchase.Bytes || grants[0].PaymentOrderID != purchase.OrderID || grants[0].ExpiresAt == "") {
			t.Fatalf("授权内容异常: %+v", grants[0])
		}
	}
	check(0)
	for i := 0; i < 2; i++ {
		if err := db.Transaction(apply); err != nil {
			t.Fatal(err)
		}
		check(1)
	}
}
