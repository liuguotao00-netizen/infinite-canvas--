package service

import (
	"mfncanvas/internal/modules/canvas/document"
	"mfncanvas/internal/platform/kernel"
)

// ReasonCanvasSnapshotConflict 表示 Agent 语义撤销时画布已被后续变更修改，双哈希 CAS 失配（HTTP 409）。
const ReasonCanvasSnapshotConflict kernel.ErrorReason = "canvas_snapshot_conflict"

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

// CanvasAgentBusyError 在高影响操作与活跃 Agent Run 命中时返回稳定原因与活动摘要。
func CanvasAgentBusyError(canvasID string, activity CanvasAgentActivityView) *kernel.AppError {
	err := ConflictReason(kernel.ReasonCanvasAgentBusy, "画布存在进行中的 Agent 活动，请等待结束后再操作")
	err.Details = map[string]any{"canvasId": canvasID, "agent": activity}
	return err
}
