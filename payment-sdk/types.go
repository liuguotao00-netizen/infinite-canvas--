package paymentsdk

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"syscall"
	"time"
)

var (
	ErrOrderNotFound     = errors.New("payment provider order not found")
	ErrOrderNotPaid      = errors.New("payment provider order is not paid")
	ErrTradeBillNotFound = errors.New("payment provider trade bill not found")
)

const (
	RPCCodeOrderNotFound     = "order_not_found"
	RPCCodeOrderNotPaid      = "order_not_paid"
	RPCCodeTradeBillNotFound = "trade_bill_not_found"
)

type Config map[string]string

// ConfigField 描述支付插件清单声明的配置字段，供宿主动态生成渠道配置表单。
type ConfigField struct {
	Name        string   `json:"name"`
	Type        string   `json:"type"`
	Label       string   `json:"label"`
	Required    bool     `json:"required"`
	Secret      bool     `json:"secret,omitempty"`
	Default     string   `json:"default,omitempty"`
	Description string   `json:"description,omitempty"`
	Values      []string `json:"values,omitempty"`
}

// ExpiryPolicy 描述支付渠道未支付自动关单的时限边界（单位：分钟）。
type ExpiryPolicy struct {
	DefaultMinutes int `json:"defaultMinutes"`
	MinMinutes     int `json:"minMinutes"`
	MaxMinutes     int `json:"maxMinutes"`
}

// PaymentMethod 描述支付渠道内可选的支付方式元数据。
type PaymentMethod struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Icon string `json:"icon,omitempty"`
}

type Descriptor struct {
	ID                  string               `json:"id"`
	PluginID            string               `json:"pluginId"`
	PluginVersion       string               `json:"pluginVersion,omitempty"`
	Name                string               `json:"name"`
	Icon                string               `json:"icon"`
	CheckoutMode        string               `json:"checkoutMode"`
	ExpiryPolicy        ExpiryPolicy         `json:"expiryPolicy,omitempty"`
	IdentityFields      []string             `json:"identityFields,omitempty"`
	ConfigFields        []ConfigField        `json:"configFields,omitempty"`
	MethodsField        string               `json:"methodsField,omitempty"`
	Methods             []PaymentMethod      `json:"methods,omitempty"`
	NotificationSuccess NotificationResponse `json:"notificationSuccess,omitempty"`
	NotificationFailure NotificationResponse `json:"notificationFailure,omitempty"`
}

type NotificationResponse struct {
	Status      int    `json:"status"`
	ContentType string `json:"contentType,omitempty"`
	Body        string `json:"body,omitempty"`
}

// CreateRequest 的 AmountFen / Currency 是渠道实收金额与结算货币。
// Method 是用户在渠道内选中的支付方式；渠道没有声明时为空。
type CreateRequest struct {
	MerchantOrderNo string
	Description     string
	AmountFen       int64
	Currency        string
	Method          string `json:",omitempty"`
	ExpiresAt       time.Time
	NotifyURL       string
	ReturnURL       string
}

type Checkout struct {
	Mode      string
	Value     string
	ExpiresAt time.Time
}

type QueryRequest struct{ MerchantOrderNo string }
type CloseRequest struct{ MerchantOrderNo string }

type Result struct {
	MerchantOrderNo string    `json:"merchantOrderNo"`
	ProviderTradeNo string    `json:"providerTradeNo,omitempty"`
	ProviderStatus  string    `json:"providerStatus"`
	AmountFen       int64     `json:"amountFen"`
	Currency        string    `json:"currency"`
	Paid            bool      `json:"paid"`
	Closed          bool      `json:"closed"`
	PaidAt          time.Time `json:"paidAt,omitempty"`
}

type Notification struct {
	EventID string `json:"eventId"`
	Result
}

type BillRecord struct {
	MerchantOrderNo string
	ProviderTradeNo string
	ProviderStatus  string
	AmountFen       int64
	Currency        string
	PaidAt          time.Time
}

type Provider interface {
	Descriptor() Descriptor
	ValidateConfig(Config) error
	CreateOrder(context.Context, Config, CreateRequest) (Checkout, error)
	QueryOrder(context.Context, Config, QueryRequest) (Result, error)
	CloseOrder(context.Context, Config, CloseRequest) (Result, error)
	VerifyNotification(context.Context, Config, http.Header, []byte) (Notification, error)
	DownloadTradeBill(context.Context, Config, time.Time) ([]BillRecord, error)
}

type ProviderError struct {
	Code      string
	Message   string
	Temporary bool
	Cause     error
}

func (e *ProviderError) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" {
		return e.Message
	}
	return e.Code
}

func (e *ProviderError) Unwrap() error { return e.Cause }

// IsTemporaryHTTPStatus 判断支付渠道 HTTP 状态码是否属于瞬态错误（5xx、408 超时、429 限流）。
func IsTemporaryHTTPStatus(statusCode int) bool {
	return statusCode >= http.StatusInternalServerError ||
		statusCode == http.StatusRequestTimeout ||
		statusCode == http.StatusTooManyRequests
}

// IsTemporaryError 判断插件执行错误是否属于网络超时、5xx、连接中断等瞬态失败：
// 瞬态失败通过 RPC ABI 透传 temporary=true，避免宿主在下单超时时误当确定拒绝立即关单退库存。
func IsTemporaryError(err error) bool {
	if err == nil {
		return false
	}
	var providerErr *ProviderError
	if errors.As(err, &providerErr) && providerErr != nil {
		if providerErr.Temporary {
			return true
		}
		if providerErr.Cause != nil && IsTemporaryError(providerErr.Cause) {
			return true
		}
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) ||
		errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.ECONNREFUSED) ||
		errors.Is(err, syscall.EPIPE) || errors.Is(err, syscall.ETIMEDOUT) {
		return true
	}
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}
