package application

import (
	"errors"
	"net/http"
	"strings"

	paymentdto "mfncanvas/internal/modules/payment/dto"
	payment "mfncanvas/internal/modules/payment/service/gateway"
	kernel "mfncanvas/internal/platform/kernel"
)

// paymentSafe 构造可安全展示给用户的明确业务错误。
func paymentSafe(message string) error {
	return kernel.BadRequest(message)
}

// paymentUserError 只透传明确安全业务错误；任意内部错误统一映射为不泄露细节的 500 AppError。
func paymentUserError(err error) error {
	if err == nil {
		return nil
	}
	var appErr *kernel.AppError
	if errors.As(err, &appErr) && appErr != nil {
		return err
	}
	if _, ok := err.(interface{ SafeMessage() string }); ok {
		return err
	}
	return kernel.WrapAppError(http.StatusInternalServerError, "支付处理失败，请稍后重试", err)
}

// validatePaidQueryResult 统一查单/刷新/关单/对账的金额、币种、商户单号与渠道流水校验。
func validatePaidQueryResult(order paymentdto.PaymentOrder, result payment.Result) error {
	if strings.TrimSpace(result.MerchantOrderNo) != "" && result.MerchantOrderNo != order.MerchantOrderNo {
		return paymentSafe("支付凭证与订单不一致")
	}
	if !result.Paid {
		return nil
	}
	tradeNo := strings.TrimSpace(result.ProviderTradeNo)
	if tradeNo == "" {
		return paymentSafe("支付结果缺少渠道流水号")
	}
	if existing := strings.TrimSpace(order.ProviderTradeNo); existing != "" && existing != tradeNo {
		return paymentSafe("支付流水与订单不一致")
	}
	if order.ChargeAmountFen <= 0 || strings.TrimSpace(order.ChargeCurrency) == "" {
		return paymentSafe("订单缺少实收金额快照")
	}
	if result.AmountFen != order.ChargeAmountFen || (result.Currency != "" && !strings.EqualFold(result.Currency, order.ChargeCurrency)) {
		return paymentSafe("支付金额或币种与订单不一致")
	}
	return nil
}
