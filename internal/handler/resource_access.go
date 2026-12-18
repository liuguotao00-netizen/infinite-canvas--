package handler

import (
	"encoding/json"
	"net/http"

	"mfncanvas/internal/service"
)

// ResourceAccessBatch 批量解析当前用户资源的访问地址。
func ResourceAccessBatch(w http.ResponseWriter, r *http.Request) {
	var requests []service.ResourceAccessRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&requests); err != nil {
		Fail(w, "请求体格式不正确")
		return
	}
	items, err := service.ResourceAccessBatch(r.Context(), requests)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, resourceAccessResponse{Items: items})
}
