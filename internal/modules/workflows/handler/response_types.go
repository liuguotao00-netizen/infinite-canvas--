// 本文件定义该 handler 子包专用的显式响应 DTO，避免跨包暴露未导出类型并防止响应字段漂移。
package workflows

import (
	workflowssvc "mfncanvas/internal/modules/workflows/service"
	"time"
)

type okResponse struct {
	OK bool `json:"ok"`
}

type deletedResponse struct {
	Deleted bool `json:"deleted"`
}

type acceptedResponse struct {
	Accepted bool `json:"accepted"`
}

type acknowledgedResponse struct {
	Acknowledged bool `json:"acknowledged"`
}

type comfyBridgePollResponse struct {
	Request             *workflowssvc.ComfyBridgeJob `json:"request"`
	CleanupAcknowledged bool                         `json:"cleanupAcknowledged"`
}

type comfyBridgeLeaseResponse struct {
	Accepted       bool      `json:"accepted"`
	LeaseExpiresAt time.Time `json:"leaseExpiresAt"`
}
