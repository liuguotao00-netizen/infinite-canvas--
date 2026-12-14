// Package paymentplugins 官方支付渠道实现（支付宝预下单、微信 Native）。
// 以独立进程经 yingce.payment/v1 RPC 被宿主调用；宿主不 import 本包做进程内回退。
package paymentplugins
