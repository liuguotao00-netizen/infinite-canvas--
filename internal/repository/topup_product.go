package repository

import (
	"errors"
	"strings"
	"time"

	"mfncanvas/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func ListTopupProducts(kind string, includeDisabled bool) ([]model.TopupProduct, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	tx := db.Model(&model.TopupProduct{})
	if k := strings.TrimSpace(kind); k != "" {
		tx = tx.Where("kind = ?", k)
	}
	if !includeDisabled {
		tx = tx.Where("enabled = ?", true)
	}
	var items []model.TopupProduct
	err = tx.Order("sort_order asc, created_at desc").Find(&items).Error
	return items, err
}

func GetTopupProduct(id string) (*model.TopupProduct, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var item model.TopupProduct
	err = db.Where("id = ?", strings.TrimSpace(id)).First(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}

func SaveTopupProduct(item *model.TopupProduct) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if item.SaleStrategy == model.TopupSaleStrategyInventory && strings.TrimSpace(item.ID) != "" {
			var locked model.TopupProduct
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", item.ID).First(&locked).Error; err != nil {
				return err
			}
			var sold int64
			if err := tx.Model(&model.PaymentOrder{}).Where("product_id = ? AND status IN ? AND stock_reserved = ?",
				item.ID, []model.PaymentOrderStatus{
					model.PaymentOrderStatusCreated,
					model.PaymentOrderStatusPending,
					model.PaymentOrderStatusClosing,
					model.PaymentOrderStatusCredited,
				}, true).Count(&sold).Error; err != nil {
				return err
			}
			item.StockRemaining = item.StockTotal - sold
			if item.StockRemaining < 0 {
				item.StockRemaining = 0
			}
		}
		return tx.Save(item).Error
	})
}

func DeleteTopupProduct(id string) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Where("id = ?", id).Delete(&model.TopupProduct{}).Error
}

func RestoreTopupStock(productID string) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Model(&model.TopupProduct{}).Where("id = ? AND sale_strategy = ?", productID, model.TopupSaleStrategyInventory).
		Updates(map[string]any{"stock_remaining": gorm.Expr("stock_remaining + 1")}).Error
}

func CreatePaymentOrderWithProduct(order *model.PaymentOrder, payment model.PrivatePaymentSetting) (*model.PaymentOrder, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var saved *model.PaymentOrder
	err = db.Transaction(func(tx *gorm.DB) error {
		if key := strings.TrimSpace(order.IdempotencyKey); key != "" {
			var existing model.PaymentOrder
			err := tx.Where("user_id = ? AND idempotency_key = ?", order.UserID, key).First(&existing).Error
			if err == nil {
				saved = &existing
				return nil
			}
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
		}
		var product model.TopupProduct
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", order.ProductID).First(&product).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return errors.New("商品不存在")
			}
			return err
		}
		now := time.Now()
		strategy := product.SaleStrategy
		if strategy == "" {
			strategy = model.TopupSaleStrategyUnlimited
		}
		if !product.Enabled {
			return errors.New("商品不可购买")
		}
		if product.Kind == model.TopupProductKindMembership && !payment.Membership.SalesEnabled {
			return errors.New("会员销售已关闭")
		}
		if product.Kind == model.TopupProductKindStorage && !payment.Storage.SalesEnabled {
			return errors.New("存储销售已关闭")
		}
		if strategy == model.TopupSaleStrategyTimed && ((product.SaleStartAt != nil && now.Before(*product.SaleStartAt)) || (product.SaleEndAt != nil && !now.Before(*product.SaleEndAt))) {
			return errors.New("不在发售时间内")
		}
		order.ProductSnapshotAt = strings.TrimSpace(product.UpdatedAt)
		if strategy == model.TopupSaleStrategyPeriodic && product.PeriodDays > 0 && product.PeriodPurchaseLimit > 0 {
			cutoff := now.Add(-time.Duration(product.PeriodDays) * 24 * time.Hour).Format(time.RFC3339)
			var count int64
			if err := tx.Model(&model.PaymentOrder{}).Where("user_id = ? AND product_id = ? AND status IN ? AND created_at >= ?", order.UserID, order.ProductID, []model.PaymentOrderStatus{
				model.PaymentOrderStatusCreated,
				model.PaymentOrderStatusPending,
				model.PaymentOrderStatusClosing,
				model.PaymentOrderStatusCreateFailed,
				model.PaymentOrderStatusCredited,
			}, cutoff).Count(&count).Error; err != nil {
				return err
			}
			if count >= int64(product.PeriodPurchaseLimit) {
				return errors.New("已达周期购买上限")
			}
		}
		if strategy == model.TopupSaleStrategyInventory {
			updated := tx.Model(&model.TopupProduct{}).Where("id = ? AND stock_remaining > 0", product.ID).Updates(map[string]any{"stock_remaining": gorm.Expr("stock_remaining - 1")})
			if updated.Error != nil {
				return updated.Error
			}
			if updated.RowsAffected != 1 {
				return errors.New("库存不足")
			}
			order.StockReserved = true
		}
		if err := tx.Create(order).Error; err != nil {
			return err
		}
		saved = order
		return nil
	})
	return saved, err
}
