// 本文件定义该 handler 子包专用的显式响应 DTO，避免跨包暴露未导出类型并防止响应字段漂移。
package canvas

import (
	"encoding/json"
	canvassvc "mfncanvas/internal/modules/canvas/service"
)

// 画布接口本地响应 DTO，避免跨包暴露未导出类型。
type canvasProjectResponse struct {
	Project json.RawMessage `json:"project"`
}

type canvasShareResponse struct {
	Share canvassvc.CanvasShareStatus `json:"share"`
}

type deletedResponse struct {
	Deleted bool `json:"deleted"`
}

type idResponse struct {
	ID string `json:"id"`
}

type stoppedResponse struct {
	Stopped bool `json:"stopped"`
}
