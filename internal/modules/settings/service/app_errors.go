package service

import "mfncanvas/internal/platform/kernel"

type AppError = kernel.AppError

const (
	CodeConflict        = kernel.CodeConflict
	CodeInvalidArgument = kernel.CodeInvalidArgument
)

func NewAppError(status int, message string) *AppError {
	return kernel.NewAppError(status, message)
}

func BadRequest(message string) *AppError {
	return kernel.BadRequest(message)
}

func ForbiddenError(message string) *AppError {
	return kernel.Forbidden(message)
}
