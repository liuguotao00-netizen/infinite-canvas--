package channels

import (
	"net/http"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	"mfncanvas/internal/platform/httpx"
)

// AdminGetRoutePolicy 返回当前生效的渠道路由亲和性与容错熔断策略。
func (endpoints Endpoints) AdminGetRoutePolicy(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	policy, err := endpoints.GatewayUseCases.AdminGetRoutePolicy(r.Context(), user.Actor())
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, adminRoutePolicyResponse{Policy: policy})
}

// AdminSaveRoutePolicy 保存并热刷新渠道路由亲和性与容错熔断策略。
func (endpoints Endpoints) AdminSaveRoutePolicy(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req channelsdto.RoutePolicy
	if err := httpx.DecodeJSONWithLimit(w, r, &req, 256<<10); err != nil {
		return
	}
	saved, err := endpoints.GatewayUseCases.AdminSaveRoutePolicy(r.Context(), user.Actor(), req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, adminRoutePolicyResponse{Policy: saved})
}

// AdminLookupReferencePricing 根据模型能力与标识查询官方基准参考成本价。
func (endpoints Endpoints) AdminLookupReferencePricing(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req channelsdto.ReferencePricingQuery
	if err := httpx.DecodeJSONWithLimit(w, r, &req, 64<<10); err != nil {
		return
	}
	result, err := endpoints.GatewayUseCases.AdminLookupReferencePricing(r.Context(), user.Actor(), req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}
