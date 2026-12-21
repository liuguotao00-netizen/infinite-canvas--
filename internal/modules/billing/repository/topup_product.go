package repository

import (
	billingdto "mfncanvas/internal/modules/billing/dto"

	"errors"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (store *Store) ListTopupProducts(kind string, includeDisabled bool) ([]billingdto.TopupProduct, error) {
	db := store.DB()
	var err error
	tx := db.Model(&billingdto.TopupProduct{})
	if k := strings.TrimSpace(kind); k != "" {
		tx = tx.Where("kind = ?", k)
	}
	if !includeDisabled {
		tx = tx.Where("enabled = ?", true)
	}
	var items []billingdto.TopupProduct
	// 充值商品目录完整返回，不设固定条数截断。
	err = tx.Order("sort_order asc, created_at desc").Find(&items).Error
	return items, err
}

func (store *Store) GetTopupProduct(id string) (*billingdto.TopupProduct, error) {
	db := store.DB()
	var err error
	var item billingdto.TopupProduct
	err = db.Where("id = ?", strings.TrimSpace(id)).First(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}

// SaveTopupProduct 保存商品；库存型商品以 stock_remaining 作为可售余量原子预留：
// 下单在支付事务内锁商品扣减余量（ReserveProduct），关单/超时释放（ReturnStock），履约成功余量保持扣减即已售；
// 编辑总库存时仅按既有 used = oldTotal - oldRemaining 校验并重算余量，不再按已支付/预留订单重算库存。
// sales 参数保留兼容既有调用签名，不再用于库存计算。
func (store *Store) SaveTopupProduct(sales func(*gorm.DB, string) (int64, error), item *billingdto.TopupProduct) error {
	_ = sales
	if item == nil {
		return errors.New("商品不能为空")
	}
	db := store.DB()
	return db.Transaction(func(tx *gorm.DB) error {
		if item.SaleStrategy == billingdto.TopupSaleStrategyInventory {
			if item.StockTotal <= 0 {
				return errors.New("库存性商品库存必须大于 0")
			}
			var existing billingdto.TopupProduct
			err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", strings.TrimSpace(item.ID)).First(&existing).Error
			switch {
			case errors.Is(err, gorm.ErrRecordNotFound):
				// 新建库存商品：全部库存可售，不走锁定查询也不报不存在。
				item.StockRemaining = item.StockTotal
			case err != nil:
				return err
			default:
				used := existing.StockTotal - existing.StockRemaining
				if used < 0 {
					used = 0
				}
				if item.StockTotal < used {
					return errors.New("库存不能低于已占用数量")
				}
				item.StockRemaining = item.StockTotal - used
			}
		}
		return tx.Save(item).Error
	})
}

func (store *Store) DeleteTopupProduct(id string) error {
	db := store.DB()
	return db.Where("id = ?", id).Delete(&billingdto.TopupProduct{}).Error
}
