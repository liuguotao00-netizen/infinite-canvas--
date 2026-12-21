package paymentplugins

import paymentsdk "mfncanvas/payment-sdk"

type Config = paymentsdk.Config
type Descriptor = paymentsdk.Descriptor
type NotificationResponse = paymentsdk.NotificationResponse
type CreateRequest = paymentsdk.CreateRequest
type Checkout = paymentsdk.Checkout
type QueryRequest = paymentsdk.QueryRequest
type CloseRequest = paymentsdk.CloseRequest
type Result = paymentsdk.Result
type Notification = paymentsdk.Notification
type BillRecord = paymentsdk.BillRecord
type Provider = paymentsdk.Provider
type ProviderError = paymentsdk.ProviderError

var (
	ErrOrderNotFound     = paymentsdk.ErrOrderNotFound
	ErrOrderNotPaid      = paymentsdk.ErrOrderNotPaid
	ErrTradeBillNotFound = paymentsdk.ErrTradeBillNotFound
)

const (
	ProviderAlipayPagePay = "alipay-page-pay"
	ProviderAlipayPage    = ProviderAlipayPagePay
	ProviderWeChatNative  = "wechat-native"
	PluginAlipayPage      = "official-payment-alipay-page"
	PluginWeChatNative    = "official-payment-wechat-native"
)
