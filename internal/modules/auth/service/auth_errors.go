package service

import (
	"errors"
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
