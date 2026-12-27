package service

import (
	billingrepository "mfncanvas/internal/modules/billing/repository"
	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/paymentrules"

	"errors"
	billingdto "mfncanvas/internal/modules/billing/dto"
	billingmodel "mfncanvas/internal/modules/billing/model"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func GrantMembershipBonus(tx *gorm.DB, userID string, micro int64, ref, note, id string) error {
	_, _, err := billingrepository.GrantCreditsOnceTx(tx, userID, billingdto.CreditLedgerMembershipBonus, micro, ref, note, id)
	return err
}
func GrantPaymentTopup(tx *gorm.DB, userID string, micro int64, ref, note, id string) error {
	_, _, err := billingrepository.GrantCreditsOnceTx(tx, userID, billingdto.CreditLedgerPaymentTopup, micro, ref, note, id)
	return err
}

// ReserveProduct 在支付事务中锁定商品并扣减库存；周期限购由支付域按返回的窗口检查。
type Purchase struct {
	Snapshot          string
	Reserved          bool
	PeriodDays, Limit int
}

func ReserveProduct(tx *gorm.DB, id string, membership, storage bool, validate func(PaymentTopupProductView) error) (Purchase, error) {
	var result Purchase
	var product billingmodel.TopupProduct
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id).First(&product).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return result, kernel.NotFound("商品不存在")
		}
		return result, err
	}
	productSnapshot := strings.TrimSpace(product.UpdatedAt)
	productCurrency := strings.ToUpper(strings.TrimSpace(product.Currency))
	if productCurrency == "" {
		return result, errors.New("商品缺少币种配置")
	}
	// 扣库前核对锁内商品，避免将预读价格与后续修改的权益组合。
	if err := validate(PaymentTopupProductView{ID: product.ID, Name: product.Name, Kind: string(product.Kind), Currency: productCurrency, AmountFen: product.AmountFen, CreditsMicrocredits: product.CreditsMicrocredits, StorageBytes: product.StorageBytes, StorageDurationDays: product.StorageDurationDays, MembershipGroup: product.MembershipGroup, MembershipDays: product.MembershipDays, Snapshot: productSnapshot}); err != nil {
		return result, err
	}
	if productSnapshot == "" {
		return result, errors.New("商品缺少版本快照")
	}
	now := time.Now()
	strategy := product.SaleStrategy
	if strategy == "" {
		strategy = billingdto.TopupSaleStrategyUnlimited
	}
	if !product.Enabled {
		return result, kernel.BadRequest("商品不可购买")
	}
	if product.Kind == billingdto.TopupProductKindMembership && !membership {
		return result, kernel.BadRequest("会员销售已关闭")
	}
	if product.Kind == billingdto.TopupProductKindStorage && !storage {
		return result, kernel.BadRequest("存储销售已关闭")
	}
	if strategy == billingdto.TopupSaleStrategyTimed && ((product.SaleStartAt != nil && now.Before(*product.SaleStartAt)) || (product.SaleEndAt != nil && !now.Before(*product.SaleEndAt))) {
		return result, kernel.BadRequest("不在发售时间内")
	}
	result.Snapshot = productSnapshot
	if strategy == billingdto.TopupSaleStrategyPeriodic {
		result.PeriodDays = int(product.PeriodDays)
		result.Limit = int(product.PeriodPurchaseLimit)
	}
	if strategy == billingdto.TopupSaleStrategyInventory {
		updated := tx.Model(&billingmodel.TopupProduct{}).Where("id = ? AND stock_remaining > 0", product.ID).Updates(map[string]any{"stock_remaining": gorm.Expr("stock_remaining - 1")})
		if updated.Error != nil {
			return result, updated.Error
		}
		if updated.RowsAffected != 1 {
			return result, kernel.Conflict("库存不足")
		}
		result.Reserved = true
	}
	return result, nil
}
func ReturnStock(tx *gorm.DB, id string) error {
	return tx.Model(&billingmodel.TopupProduct{}).Where("id = ?", id).UpdateColumn("stock_remaining", gorm.Expr("stock_remaining + 1")).Error
}

// CheckMembershipSnapshot 在付款前（重放/刷新收银台）校验会员商品版本未变更，防止旧价新付。
func CheckMembershipSnapshot(tx *gorm.DB, id, snapshot string) error {
	var product billingmodel.TopupProduct
	if err := tx.Select("updated_at").Where("id = ?", id).First(&product).Error; err != nil {
		return err
	}
	return paymentrules.ValidateMembershipVersion(snapshot, product.UpdatedAt)
}
