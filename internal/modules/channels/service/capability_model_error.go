package service

import (
	"mfncanvas/internal/platform/kernel"
)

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
	*kernel.AppError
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
	err := kernel.NewAppError(400, message)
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
	err := NewModelError(ErrCodeModelPriceNotConfigured, message)
	err.AppError.WithPublicMessage("当前模型暂不可用，请联系管理员处理")
	return err
}

func ModelCapabilityNotSupported(message string) *ModelError {
	return NewModelError(ErrCodeModelCapabilityNotSupported, message)
}

func CapabilityMismatchError(match CapabilityMatch) error {
	details := map[string]any{"capabilityIssues": match.Issues}
	for _, issue := range match.Issues {
		if issue.Kind != "option" && issue.Kind != "image_parameter" {
			continue
		}
		field := issue.Name
		switch field {
		case "vquality":
			field = "quality"
		case "videoSeconds":
			field = "durationSeconds"
		}
		details["field"] = field
		details["issue"] = "unsupported_value"
		details["message"] = issue.Reason
		if issue.Allowed != nil {
			details["allowedValues"] = issue.Allowed
		}
		break
	}
	return NewModelError(ErrCodeModelCapabilityNotSupported, "所选模型不支持当前请求").WithDetails(details)
}

func ModelCatalogMismatch(message string) *ModelError {
	return NewModelError(ErrCodeModelCatalogMismatch, message)
}
