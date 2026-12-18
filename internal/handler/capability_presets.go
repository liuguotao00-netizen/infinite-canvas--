package handler

import (
	"net/http"

	"mfncanvas/internal/service"
)

// AdminVideoModelPresets 返回官方视频能力预设，供管理端能力配置表单直接应用。
func AdminVideoModelPresets(w http.ResponseWriter, r *http.Request) {
	OK(w, service.OfficialVideoModelPresets())
}
