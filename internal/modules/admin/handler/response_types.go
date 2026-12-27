// 本文件定义该 handler 子包专用的显式响应 DTO，避免跨包暴露未导出类型并防止响应字段漂移。
package admin

import (
	generationsvc "mfncanvas/internal/modules/generation/service"
	logsdto "mfncanvas/internal/modules/logs/dto"
)

// 管理端日志/安全记录接口的本地响应 DTO，避免跨包暴露未导出类型。
type adminAPICallLogResponse struct {
	Log *logsdto.APICallLogView `json:"log"`
}

type itemsTotalResponse[T any] struct {
	Items []T   `json:"items"`
	Total int64 `json:"total"`
}

type taskResponse struct {
	Task generationsvc.TaskSummary `json:"task"`
}

type apiLogCleanupResponse struct {
	Removed int `json:"removed"`
}
