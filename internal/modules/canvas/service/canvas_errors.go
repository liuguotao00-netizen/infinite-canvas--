package service

import (
	"mfncanvas/internal/modules/canvas/document"
	"mfncanvas/internal/platform/kernel"
)

// ConflictReason 构造画布域 409 冲突错误：错误原因只通过顶层 reason 输出，
// 不再向 data 内复制 errorCode/reason。
func ConflictReason(reason kernel.ErrorReason, message string) *kernel.AppError {
	return document.NewConflictError(reason, message)
}

// CanvasConcurrentWrite 返回可重试的画布 revision 冲突，并附带服务端当前 revision。
func CanvasConcurrentWrite(message string, currentRevision int64) error {
	err := ConflictReason(kernel.ReasonCanvasRevisionConflict, message)
	err.Retryable = true
	if currentRevision > 0 {
		err.Details = map[string]any{"currentRevision": currentRevision}
	}
	return err
}
