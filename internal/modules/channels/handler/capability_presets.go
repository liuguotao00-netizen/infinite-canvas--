package channels

import (
	channelsservice "mfncanvas/internal/modules/channels/service"
	"mfncanvas/internal/platform/httpx"
	"net/http"
)

// AdminVideoModelPresets 返回官方视频能力预设，供管理端能力配置表单直接应用。
// Catalog 由 bootstrap 构造一次并通过 Endpoints 注入，查询返回深拷贝。
func (endpoints Endpoints) AdminVideoModelPresets(w http.ResponseWriter, r *http.Request) {
	presets := []channelsservice.OfficialVideoPresetEntry{}
	if endpoints.VideoModelPresets != nil {
		if values := endpoints.VideoModelPresets(); values != nil {
			presets = values
		}
	}
	httpx.OK(w, presets)
}
