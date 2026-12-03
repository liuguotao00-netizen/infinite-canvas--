package payment

import (
	"context"
	"fmt"
	"strings"

	"github.com/smartwalle/alipay/v3"
	"mfncanvas/model"
)

func NewAlipayClient(cfg model.AlipayPaymentSetting) (*alipay.Client, error) {
	if !cfg.Enabled {
		return nil, fmt.Errorf("支付宝未启用")
	}
	appID := strings.TrimSpace(cfg.AppID)
	privateKey := strings.TrimSpace(cfg.PrivateKey)
	publicKey := strings.TrimSpace(cfg.AlipayPublicKey)
	if appID == "" || privateKey == "" || publicKey == "" {
		return nil, fmt.Errorf("支付宝配置不完整")
	}
	client, err := alipay.New(appID, privateKey, !cfg.Sandbox)
	if err != nil {
		return nil, err
	}
	if err := client.LoadAliPayPublicKey(publicKey); err != nil {
		return nil, err
	}
	return client, nil
}

func PrecreateQR(ctx context.Context, cfg model.AlipayPaymentSetting, outTradeNo, subject string, payPriceCents int) (string, error) {
	client, err := NewAlipayClient(cfg)
	if err != nil {
		return "", err
	}
	amount := fmt.Sprintf("%.2f", float64(payPriceCents)/100)
	param := alipay.TradePreCreate{}
	param.OutTradeNo = outTradeNo
	param.Subject = subject
	param.TotalAmount = amount
	rsp, err := client.TradePreCreate(ctx, param)
	if err != nil {
		return "", err
	}
	if rsp.IsFailure() {
		return "", fmt.Errorf("支付宝预下单失败：%s", rsp.SubMsg)
	}
	return rsp.QRCode, nil
}

func DecodeNotify(cfg model.AlipayPaymentSetting, form map[string][]string) (*alipay.Notification, error) {
	client, err := NewAlipayClient(cfg)
	if err != nil {
		return nil, err
	}
	values := make(map[string][]string, len(form))
	for k, v := range form {
		values[k] = v
	}
	return client.DecodeNotification(values)
}

func NotifyURL(siteOrigin string) string {
	origin := strings.TrimRight(strings.TrimSpace(siteOrigin), "/")
	if origin == "" {
		return ""
	}
	return origin + "/api/payment/alipay/notify"
}