package storage

import (
	storagesvc "mfncanvas/internal/modules/storage/service"
	"mfncanvas/internal/platform/httpx"
	"net/http"
)

// ResourceAccessBatch 批量解析当前用户资源的访问地址。
func (endpoints Endpoints) ResourceAccessBatch(w http.ResponseWriter, r *http.Request) {
	var requests []storagesvc.ResourceAccessRequest
	if err := httpx.DecodeJSONWithLimit(w, r, &requests, 64<<10); err != nil {
		return
	}
	items, err := endpoints.ResourceAccessUseCases.ResourceAccessBatch(r.Context(), requests)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, resourceAccessResponse{Items: items})
}
