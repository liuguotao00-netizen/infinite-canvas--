package paymentrules

import (
	"errors"
	"strings"
)

// 商品类型快照直接使用领域常量，避免纯规则层依赖 model/repository。
const (
	ProductKindCredits    = "credits"
	ProductKindStorage    = "storage"
	ProductKindMembership = "membership"
)

// FulfillOrder 是履约校验所需的订单不可变快照。
// 所有字段在创建订单时固化，履约时只校验快照，不再回查可变商品配置。
type FulfillOrder struct {
	ProductKind         string
	AmountFen           int64
	ChargeAmountFen     int64
	ChargeCurrency      string
	StorageBytes        int64
	CreditsMicrocredits int64
	ProductSnapshotAt   string
}

// ValidateMembershipVersion 在付款前（拉起/刷新收银台）校验会员卡下单快照与当前商品版本一致，
// 防止下单后管理员改价导致旧价新付；已付款履约按订单冻结快照直接执行，不再回查可变商品 updated_at。
func ValidateMembershipVersion(snapshotAt, currentUpdatedAt string) error {
	snapshotAt = strings.TrimSpace(snapshotAt)
	if snapshotAt == "" {
		return errors.New("订单缺少会员商品版本快照")
	}
	if strings.TrimSpace(currentUpdatedAt) != snapshotAt {
		return errors.New("会员卡版本已变更，请重新下单")
	}
	return nil
}

// NormalizeFulfillSnapshot 校验支付实收金额/币种快照必须完整。
func NormalizeFulfillSnapshot(order FulfillOrder) error {
	if order.ChargeAmountFen <= 0 || strings.TrimSpace(order.ChargeCurrency) == "" {
		return errors.New("订单缺少实收金额快照")
	}
	return nil
}

// ValidateFulfillOrder 履约前校验订单商品快照（对齐影策 CompletePaymentOrder）。
// 校验不通过必须返回错误并回滚事务，禁止按默认值猜测缺失规格。
func ValidateFulfillOrder(order FulfillOrder) error {
	if err := NormalizeFulfillSnapshot(order); err != nil {
		return err
	}
	kind := strings.TrimSpace(order.ProductKind)
	switch kind {
	case ProductKindStorage:
		if order.AmountFen <= 0 {
			return errors.New("订单商品金额无效")
		}
		if order.StorageBytes <= 0 {
			return errors.New("订单缺少存储规格")
		}
		return nil
	case ProductKindMembership:
		if order.AmountFen <= 0 {
			return errors.New("订单商品金额无效")
		}
		if strings.TrimSpace(order.ProductSnapshotAt) == "" {
			return errors.New("订单缺少会员商品版本快照")
		}
		return nil
	case ProductKindCredits:
		if order.AmountFen <= 0 {
			return errors.New("订单商品金额无效")
		}
		if order.CreditsMicrocredits <= 0 {
			return errors.New("订单缺少积分充值金额快照")
		}
		return nil
	default:
		return errors.New("订单缺少商品类型快照")
	}
}

// MembershipCreditsMicrocredits 返回会员订单附赠积分对应的微积分数量（仅接受微积分快照，不做旧字段回退）。
func MembershipCreditsMicrocredits(order FulfillOrder) int64 {
	if order.CreditsMicrocredits > 0 {
		return order.CreditsMicrocredits
	}
	return 0
}
