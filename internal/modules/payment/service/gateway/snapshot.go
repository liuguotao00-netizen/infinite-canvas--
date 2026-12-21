package payment

import (
	"errors"
	"strings"

	billingservice "mfncanvas/internal/modules/billing/service"
	paymentdto "mfncanvas/internal/modules/payment/dto"
	"mfncanvas/internal/shared/paymentrules"
)

// ValidateOrderSnapshot 创建、重试与履约共用商品和实收规格校验。
func ValidateOrderSnapshot(o paymentdto.PaymentOrder) error {
	if strings.TrimSpace(o.ProductSnapshotAt) == "" {
		return errors.New("订单缺少商品版本快照")
	}
	if o.AmountFen <= 0 || o.AmountFen > 100_000_000 || o.ChargeAmountFen <= 0 || (o.Currency != "CNY" && o.Currency != "USD") || (o.ChargeCurrency != "CNY" && o.ChargeCurrency != "USD") || (o.Currency == o.ChargeCurrency && o.AmountFen != o.ChargeAmountFen) {
		return errors.New("订单金额或币种无效")
	}
	charge, rate, err := paymentrules.ConvertPaymentAmount(o.AmountFen, o.Currency, o.ChargeCurrency, o.ExchangeRateMicros)
	if err != nil || charge != o.ChargeAmountFen || rate != o.ExchangeRateMicros {
		return errors.New("订单实收金额与汇率快照不一致")
	}
	if o.CreditsMicrocredits < 0 || o.CreditsMicrocredits > billingservice.MaxTopupCreditsMicrocredits {
		return errors.New("订单微积分无效")
	}
	if o.ProductKind != paymentdto.ProductKindMembership && (o.MembershipDays != 0 || o.MembershipGroup != "") {
		return errors.New("订单会员权益冲突")
	}
	if o.ProductKind != paymentdto.ProductKindStorage && (o.StorageBytes != 0 || o.StorageDurationDays != 0) {
		return errors.New("订单存储权益冲突")
	}
	switch o.ProductKind {
	case paymentdto.ProductKindStorage:
		if o.StorageBytes < 1<<30 || o.StorageDurationDays < 0 || o.StorageDurationDays > 3650 || o.CreditsMicrocredits != 0 {
			return errors.New("存储权益无效")
		}
	case paymentdto.ProductKindMembership:
		if o.MembershipDays <= 0 || strings.TrimSpace(o.MembershipGroup) == "" || strings.TrimSpace(o.ProductSnapshotAt) == "" {
			return errors.New("会员权益或版本无效")
		}
	case paymentdto.ProductKindCredits:
		if o.CreditsMicrocredits <= 0 {
			return errors.New("充值微积分无效")
		}
	default:
		return errors.New("订单商品类型无效")
	}
	return nil
}
