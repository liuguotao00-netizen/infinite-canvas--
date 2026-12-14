package service

import "mfncanvas/internal/kernel"

// ModelErrorCode 模型选择、路由与供应商调用的稳定错误码（影策硬切）。
type ModelErrorCode string

const (
	ErrCodeModelCapabilityNotSupported ModelErrorCode = "model_capability_not_supported"
	ErrCodeModelPriceNotConfigured     ModelErrorCode = "model_price_not_configured"
	ErrCodeModelRouteUnavailable       ModelErrorCode = "model_route_unavailable"
	ErrCodeProviderRequestFailed       ModelErrorCode = "provider_request_failed"
	ErrCodeModelCatalogMismatch        ModelErrorCode = "model_catalog_mismatch"
	ErrCodeInvalidModelSelection       ModelErrorCode = "invalid_model_selection"
)

// ModelError 嵌入 AppError，并附带机器可读码与详情。
type ModelError struct {
	*AppError
	ErrorCode ModelErrorCode
	Details   map[string]any
}

func (e *ModelError) Error() string {
	if e == nil {
		return ""
	}
	if e.AppError != nil {
		return e.AppError.Error()
	}
	return string(e.ErrorCode)
}

func (e *ModelError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.AppError
}

func NewModelError(code ModelErrorCode, message string) *ModelError {
	err := NewAppError(400, message)
	err.Reason = kernel.ErrorReason(string(code))
	return &ModelError{AppError: err, ErrorCode: code, Details: map[string]any{}}
}

func (e *ModelError) WithDetails(details map[string]any) *ModelError {
	if e == nil {
		return nil
	}
	e.Details = details
	return e
}

func InvalidModelSelection(message string) *ModelError {
	return NewModelError(ErrCodeInvalidModelSelection, message)
}

func ModelPriceNotConfigured(message string) *ModelError {
	return NewModelError(ErrCodeModelPriceNotConfigured, message)
}

func ModelCapabilityNotSupported(message string) *ModelError {
	return NewModelError(ErrCodeModelCapabilityNotSupported, message)
}

func ModelCatalogMismatch(message string) *ModelError {
	return NewModelError(ErrCodeModelCatalogMismatch, message)
}

func ModelRouteUnavailable(message string) *ModelError {
	return NewModelError(ErrCodeModelRouteUnavailable, message)
}
