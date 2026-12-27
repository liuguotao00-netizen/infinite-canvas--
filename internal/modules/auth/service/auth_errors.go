package service

import (
	"errors"
	"time"

	kernel "mfncanvas/internal/platform/kernel"
)

// CredentialError 表示凭证本身无效、过期或已撤销等认证失败（HTTP 401）。
// 与基础设施错误（数据库/Redis/网络）严格区分：只有 CredentialError 允许刷新端点清除 Cookie，
// 基础设施错误必须保留 Cookie 并返回 5xx，避免瞬时故障把用户踢下线。
type CredentialError struct {
	Message string
}

func (e CredentialError) Error() string {
	return e.Message
}

// NewCredentialError 构造认证凭证失败错误；空消息使用统一提示。
func NewCredentialError(message string) error {
	if message == "" {
		message = "登录状态已失效，请重新登录"
	}
	return CredentialError{Message: message}
}

// IsCredentialError 判断错误是否属于认证凭证失败（非基础设施失败）。
func IsCredentialError(err error) bool {
	var target CredentialError
	return errors.As(err, &target)
}

// RefreshRotationGrace 是 refresh token 轮换宽限窗：窗内旧 token 重放视为多 Tab 并发刷新而非盗用。
const RefreshRotationGrace = 8 * time.Second

// NewRefreshInProgressError 返回可重试的 409：并发刷新已由其他请求完成轮换，
// 调用方携带最新 Cookie 重试即可；该错误不是凭证无效，刷新端点不得清除 Cookie。
func NewRefreshInProgressError() *kernel.AppError {
	err := kernel.NewBusinessError(kernel.ReasonRefreshInProgress, "登录状态正在刷新，请稍后重试")
	err.Retryable = true
	return err
}

// WithinRefreshGrace 判断会话最近一次轮换是否仍处于宽限窗内。
func WithinRefreshGrace(rotatedAt string, now time.Time) bool {
	at, err := time.Parse(time.RFC3339, rotatedAt)
	return err == nil && now.Sub(at) <= RefreshRotationGrace
}
