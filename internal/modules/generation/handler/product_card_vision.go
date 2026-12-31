package generation

import (
	"net/http"

	generationdto "mfncanvas/internal/modules/generation/dto"
	"mfncanvas/internal/platform/httpx"
)

// AnalyzeProductCard 基于 1-5 张托管商品实拍图执行 VLM 同步识图，返回待核对的商品事实卡草稿。
func (endpoints Endpoints) AnalyzeProductCard(w http.ResponseWriter, r *http.Request) {
	if endpoints.UserFromContext == nil {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req generationdto.AnalyzeProductCardRequest
	if err := httpx.DecodeJSONWithLimit(w, r, &req, 128<<10); err != nil {
		return
	}
	res, err := endpoints.ProductCardVisionUseCases.AnalyzeProductCard(r.Context(), actor.Actor(), req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, res)
}
