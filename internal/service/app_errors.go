package service

import "mfncanvas/internal/kernel"

type AppError = kernel.AppError

const (
	CodeConflict        = kernel.CodeConflict
	CodeInvalidArgument = kernel.CodeInvalidArgument
)

func NewAppError(status int, message string) *AppError {
	return kernel.NewAppError(status, message)
}

func WrapAppError(status int, message string, cause error) *AppError {
	return kernel.WrapAppError(status, message, cause)
}

func BadAuthRequest(message string) *AppError {
	return kernel.BadAuthRequest(message)
}

func ForbiddenError(message string) *AppError {
	return kernel.Forbidden(message)
}
