package storage

import (
	"errors"
	storagedto "mfncanvas/internal/modules/storage/dto"
	"mfncanvas/internal/modules/storage/repository"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// CapacityPurchase 是支付确认后的扩容凭据，Reference 在同一支付渠道内由商户订单号确定。
type CapacityPurchase struct {
	UserID, OrderID, ProductID, ProductName, Reference string
	Bytes                                              int64
	Days                                               int
}

// GrantPurchasedCapacity 与订单状态更新共用调用方事务，失败时由履约方统一回滚。
func GrantPurchasedCapacity(tx *gorm.DB, purchase CapacityPurchase) error {
	if tx == nil || purchase.Reference == "" || purchase.UserID == "" || purchase.Bytes <= 0 {
		return errors.New("扩容凭据无效")
	}
	now := time.Now().UTC()
	grant := storagedto.UserStorageGrant{ID: "sgrant-" + uuid.NewString(), UserID: purchase.UserID, Source: storagedto.UserStorageGrantSourcePayment, Bytes: purchase.Bytes, DurationDays: purchase.Days, StartsAt: now.Format(time.RFC3339), CreatedAt: now.Format(time.RFC3339), PaymentOrderID: purchase.OrderID, ProductID: purchase.ProductID, ProductName: purchase.ProductName, ReferenceKey: purchase.Reference}
	if purchase.Days > 0 {
		grant.ExpiresAt = now.Add(time.Duration(purchase.Days) * 24 * time.Hour).Format(time.RFC3339)
	}
	return repository.InsertPurchasedGrant(tx, &grant)
}
