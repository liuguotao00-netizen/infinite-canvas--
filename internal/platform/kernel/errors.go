package kernel

import (
	"errors"
	"fmt"
	"strings"
)

// AppError 是业务层对外公开的结构化错误。
// Message 面向业务/管理排障；当 PublicMessage 非空时表示该错误属于管理或系统配置类问题，
// 面向普通用户应展示 PublicMessage 并附带错误编号，完整 Message 与 Cause 仅写入服务端日志。
type AppError struct {
	Status        int
	Reason        ErrorReason
	Message       string
	PublicMessage string
	Retryable     bool
	Cause         error
	Details       map[string]any
}

func (e *AppError) Error() string {
	if e == nil {
		return ""
	}
	return e.Message
}

func (e *AppError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// WithPublicMessage 标记该错误需面向普通用户脱敏展示，保留原始 Message 供服务端日志与管理员排障。
func (e *AppError) WithPublicMessage(publicMessage string) *AppError {
	if e == nil {
		return nil
	}
	e.PublicMessage = strings.TrimSpace(publicMessage)
	return e
}

// FormatErrorWithID 在脱敏提示后统一附加错误编号（若编号为空或消息已含编号则原样返回）。
func FormatErrorWithID(message, errorID string) string {
	msg := strings.TrimSpace(message)
	id := strings.TrimSpace(errorID)
	if msg == "" || id == "" || strings.Contains(msg, "错误编号") {
		return msg
	}
	return fmt.Sprintf("%s（错误编号：%s）", msg, id)
}

// UserFacingErrorMessage 是面向普通用户展示错误文案的唯一权威脱敏入口（HTTP、Agent、异步任务共用）：
//   - 带 PublicMessage 的管理/系统配置错误：返回脱敏提示并附带 errorID，masked=true；
//   - 5xx / internal 或未分类错误：返回通用提示并附带 errorID，masked=true；
//   - 普通用户可自行处理的业务错误：原样返回可读提示，masked=false。
func UserFacingErrorMessage(err error, errorID, fallback string) (string, bool) {
	if err == nil {
		return "", false
	}
	if strings.TrimSpace(fallback) == "" {
		fallback = "服务暂不可用，请稍后重试"
	}
	var appErr *AppError
	if errors.As(err, &appErr) && appErr != nil {
		if pub := strings.TrimSpace(appErr.PublicMessage); pub != "" {
			return FormatErrorWithID(pub, errorID), true
		}
		if appErr.Status >= CodeInternal || appErr.Reason == ReasonInternal {
			msg := strings.TrimSpace(appErr.Message)
			if msg == "" {
				msg = "内部错误"
			}
			return FormatErrorWithID(msg, errorID), true
		}
		if msg := strings.TrimSpace(appErr.Message); msg != "" {
			return msg, false
		}
		return fallback, false
	}
	if safe, ok := err.(interface{ SafeMessage() string }); ok {
		if msg := strings.TrimSpace(safe.SafeMessage()); msg != "" {
			return msg, false
		}
	}
	return FormatErrorWithID(fallback, errorID), true
}

func NewAppError(status int, message string) *AppError {
	return &AppError{Status: status, Reason: ReasonForStatus(status), Message: message}
}

func WrapAppError(status int, message string, cause error) *AppError {
	err := NewAppError(status, message)
	err.Cause = cause
	return err
}

func StorageReadOnly(message string, details map[string]any) *AppError {
	return &AppError{Status: CodeForbidden, Reason: ReasonStorageReadOnly, Message: message, Details: details}
}

func BadRequest(message string) *AppError {
	return NewAppError(400, message)
}

// Conflict 返回 409 conflict。
func Conflict(message string) *AppError {
	return NewAppError(409, message)
}

func NotFound(message string) *AppError {
	return NewAppError(404, message)
}

func Unauthorized(message string) *AppError {
	return NewAppError(401, message)
}

func Forbidden(message string) *AppError {
	return NewAppError(403, message)
}

// InternalError 返回 500 internal 错误。
func InternalError(message string) *AppError {
	return NewAppError(500, message)
}
