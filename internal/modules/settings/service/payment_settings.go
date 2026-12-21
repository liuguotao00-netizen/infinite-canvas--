package service

import (
	"encoding/json"

	"gorm.io/gorm"

	"mfncanvas/internal/modules/settings/repository"
)

// PaymentSettings 仅暴露支付业务需要的支付设置原始字段，归一化由支付模块按支付规则执行。
type PaymentSettings struct {
	DefaultCurrency        string
	UsdCnyRate             string
	MembershipSalesEnabled bool
	StorageSalesEnabled    bool
}

// ReadPaymentSettings 读取私有支付设置；不向其它模块暴露设置模型与仓储。
func ReadPaymentSettings(db *gorm.DB) (PaymentSettings, error) {
	s, err := repository.GetSettings[json.RawMessage](db)
	if err != nil {
		return PaymentSettings{}, err
	}
	payment := s.Private.Payment
	return PaymentSettings{
		DefaultCurrency:        payment.DefaultCurrency,
		UsdCnyRate:             payment.UsdCnyRate,
		MembershipSalesEnabled: payment.Membership.SalesEnabled,
		StorageSalesEnabled:    payment.Storage.SalesEnabled,
	}, nil
}
