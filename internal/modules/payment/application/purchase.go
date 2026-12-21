package application

import (
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	billingservice "mfncanvas/internal/modules/billing/service"
	paymentdto "mfncanvas/internal/modules/payment/dto"
	paymentrepository "mfncanvas/internal/modules/payment/repository"
	payment "mfncanvas/internal/modules/payment/service/gateway"
)

// CreatePaymentOrderWithProduct 在单事务内完成幂等查回、锁商品、限购校验、扣库存与写订单。
func CreatePaymentOrderWithProduct(store *gorm.DB, order *paymentdto.PaymentOrder, membership, storage bool) (*paymentdto.PaymentOrder, error) {
	var saved *paymentdto.PaymentOrder
	err := store.Transaction(func(tx *gorm.DB) error {
		if key := strings.TrimSpace(order.IdempotencyKey); key != "" {
			existing, err := paymentrepository.FindPaymentOrderByUserIdempotency(tx, order.UserID, key)
			if err != nil {
				return err
			}
			if existing != nil {
				saved = existing
				return nil
			}
		}
		product, err := billingservice.ReserveProduct(tx, order.ProductID, membership, storage, func(p billingservice.PaymentTopupProductView) error {
			if order.ProductKind != p.Kind || order.ProductName != p.Name || order.ProductSnapshotAt != p.Snapshot || order.AmountFen != p.AmountFen || strings.ToUpper(strings.TrimSpace(order.Currency)) != p.Currency || order.CreditsMicrocredits != p.CreditsMicrocredits || order.StorageBytes != p.StorageBytes || order.StorageDurationDays != p.StorageDurationDays || order.MembershipDays != p.MembershipDays || order.MembershipGroup != p.MembershipGroup {
				return errors.New("商品已变更，请重新下单")
			}
			return payment.ValidateOrderSnapshot(*order)
		})
		if err != nil {
			return err
		}
		order.ProductSnapshotAt = product.Snapshot
		order.StockReserved = product.Reserved
		if product.PeriodDays > 0 && product.Limit > 0 {
			cutoff := time.Now().Add(-time.Duration(product.PeriodDays) * 24 * time.Hour).Format(time.RFC3339)
			count, err := paymentrepository.CountPeriodPurchases(tx, order.UserID, order.ProductID, cutoff)
			if err != nil {
				return err
			}
			if count >= int64(product.Limit) {
				return errors.New("已达周期购买上限")
			}
		}
		if err := paymentrepository.CreatePaymentOrder(tx, order); err != nil {
			return err
		}
		saved = order
		return nil
	})
	return saved, err
}
