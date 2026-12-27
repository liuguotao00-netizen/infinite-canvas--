package application

import (
	"errors"
	"net/http"
	"strings"
	"time"

	paymentdto "mfncanvas/internal/modules/payment/dto"
	payment "mfncanvas/internal/modules/payment/service/gateway"
	kernel "mfncanvas/internal/platform/kernel"
)

// paymentSafe 构造可安全展示给用户的明确业务错误。
func paymentSafe(message string) error {
	return kernel.BadRequest(message)
}

// paymentNowUTC 统一支付模块内部时间字符串格式：过期、查单节流、对账窗口均按字符串比较，
// 混用本地时区与 UTC 会导致停用/节流窗口偏移，因此统一写入 UTC RFC3339。
func paymentNowUTC() string {
	return time.Now().UTC().Format(time.RFC3339)
}

// 收银台期限统一不晚于订单期限，并在创建收银台前后由 paymentOrderTransition 复核到期边界，不延长订单 ExpiresAt。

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
	if result.AmountFen != order.ChargeAmountFen || strings.TrimSpace(result.Currency) == "" || !strings.EqualFold(strings.TrimSpace(result.Currency), strings.TrimSpace(order.ChargeCurrency)) {
		return paymentSafe("支付金额或币种与订单不一致")
	}
	return nil
}
