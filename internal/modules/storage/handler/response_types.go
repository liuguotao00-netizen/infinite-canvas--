// 本文件定义该 handler 子包专用的显式响应 DTO，避免跨包暴露未导出类型并防止响应字段漂移。
package storage

import (
	storagesvc "mfncanvas/internal/modules/storage/service"
)

type okResponse struct {
	OK bool `json:"ok"`
}

type resourceAccessResponse struct {
	Items []storagesvc.ResourceAccessResult `json:"items"`
}
