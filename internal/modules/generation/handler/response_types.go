// 本文件定义该 handler 子包专用的显式响应 DTO，避免跨包暴露未导出类型并防止响应字段漂移。
package generation

import (
	generationsvc "mfncanvas/internal/modules/generation/service"
)

type okResponse struct {
	OK bool `json:"ok"`
}

type deletedResponse struct {
	Deleted bool `json:"deleted"`
}

type taskResponse struct {
	Task generationsvc.TaskSummary `json:"task"`
}

type taskTextErrorPayload struct {
	Message string `json:"message"`
}

type taskTextDeltaPayload struct {
	Sequence int64  `json:"sequence"`
	Kind     string `json:"kind,omitempty"`
	Content  string `json:"content"`
}
