package handler

import (
	"encoding/json"
	"net/http"
	"strings"

	"mfncanvas/service"
)

type qwenExchangeRequest struct {
	AuthorizationCode string `json:"authorizationCode"`
	AuthCode          string `json:"authCode"`
	Code              string `json:"code"`
	DeviceID          string `json:"deviceId"`
}

func AuthQwenExchange(w http.ResponseWriter, r *http.Request) {
	var request qwenExchangeRequest
	_ = json.NewDecoder(r.Body).Decode(&request)
	code := strings.TrimSpace(firstNonEmpty(request.AuthorizationCode, request.AuthCode, request.Code))
	meta := requestMeta(r)
	meta.DeviceID = strings.TrimSpace(firstNonEmpty(request.DeviceID, meta.DeviceID))
	session, err := service.ExchangeQwenAuthorizationCode(code, meta)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, session)
}
