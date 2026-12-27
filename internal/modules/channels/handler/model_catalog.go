package channels

import (
	channelssvc "mfncanvas/internal/modules/channels/service"
	"mfncanvas/internal/platform/httpx"
	"net/http"
)

// ModelCatalog 返回当前用户可见的模型目录（GET 无过滤，POST 可按 capability 过滤）。
func (endpoints Endpoints) ModelCatalog(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.Fail(w, "未登录或权限不足")
		return
	}
	var intent *channelssvc.ModelCatalogIntent
	if r.Method == http.MethodPost {
		var body channelssvc.ModelCatalogIntent
		if err := httpx.DecodeJSON(w, r, &body); err != nil {
			return
		}
		intent = &body
	}
	result, err := endpoints.ModelCatalogUseCases.ModelCatalogForUser(r.Context(), user.Actor(), intent)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// ModelCatalogQuote 对系统渠道直连模型发起报价。
func (endpoints Endpoints) ModelCatalogQuote(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.Fail(w, "未登录或权限不足")
		return
	}
	var req channelssvc.ChannelModelQuoteRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	quoted, err := endpoints.ModelCatalogUseCases.QuoteChannelModel(r.Context(), user.ID, req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, modelQuoteResponse{Quote: quoted})
}
