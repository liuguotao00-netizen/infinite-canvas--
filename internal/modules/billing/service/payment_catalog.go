package service

import (
	"strings"
	"time"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingrepository "mfncanvas/internal/modules/billing/repository"
)

// PaymentTopupProductView 是支付下单所需的充值商品快照，仅暴露支付模块需要的字段。
type PaymentTopupProductView struct {
	Snapshot            string
	ID                  string
	Name                string
	Kind                string
	Membership          bool
	Currency            string
	AmountFen           int64
	CreditsMicrocredits int64
	StorageBytes        int64
	StorageDurationDays int
	MembershipDays      int
	MembershipGroup     string
	CanPurchase         bool
}

// GetPaymentTopupProduct 读取并装饰充值商品，供支付模块校验商品与生成订单快照。
func GetPaymentTopupProduct(store *gorm.DB, id string) (PaymentTopupProductView, bool, error) {
	product, err := billingrepository.NewStore(store).GetTopupProduct(strings.TrimSpace(id))
	if err != nil || product == nil {
		return PaymentTopupProductView{}, false, err
	}
	decorated := DecorateTopupProducts([]billingdto.TopupProduct{*product}, time.Now())[0]
	return PaymentTopupProductView{
		Snapshot:            strings.TrimSpace(product.UpdatedAt),
		ID:                  decorated.ID,
		Name:                decorated.Name,
		Kind:                string(decorated.Kind),
		Membership:          decorated.Kind == billingdto.TopupProductKindMembership,
		Currency:            strings.ToUpper(strings.TrimSpace(decorated.Currency)),
		AmountFen:           decorated.AmountFen,
		CreditsMicrocredits: decorated.CreditsMicrocredits,
		StorageBytes:        decorated.StorageBytes,
		StorageDurationDays: decorated.StorageDurationDays,
		MembershipDays:      decorated.MembershipDays,
		MembershipGroup:     decorated.MembershipGroup,
		CanPurchase:         decorated.CanPurchase,
	}, true, nil
}

// AvailableCredits 返回用户个人算力账户可用积分，用于支付页展示积分摘要。
func AvailableCredits(store *gorm.DB, userID string) (float64, error) {
	account, err := billingrepository.NewStore(store).GetOrCreateCreditAccount(userID)
	if err != nil {
		return 0, err
	}
	return billingrepository.AccountAvailableCredits(account), nil
}
