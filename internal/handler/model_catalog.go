package handler

import (
	"encoding/json"
	"net/http"

	"mfncanvas/internal/service"
)

func ModelCatalog(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	var intent *service.ModelCatalogIntent
	if r.Method == http.MethodPost {
		var body service.ModelCatalogIntent
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			Fail(w, "请求体格式不正确")
			return
		}
		intent = &body
	}
	result, err := service.ModelCatalogForUser(user, intent)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func ModelCatalogQuote(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	var req service.ChannelModelQuoteRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		Fail(w, "请求体格式不正确")
		return
	}
	quoted, err := service.QuoteChannelModel(user.ID, req)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, modelQuoteResponse{Quote: quoted})
}
