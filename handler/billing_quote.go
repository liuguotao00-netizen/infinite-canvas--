package handler

import (
	"encoding/json"
	"net/http"

	"mfncanvas/service"
)

func BillingQuote(w http.ResponseWriter, r *http.Request) {
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req struct {
		ModelKey     string            `json:"modelKey"`
		Quantity     int64             `json:"quantity"`
		Resolution   string            `json:"resolution"`
		Context      map[string]string `json:"context"`
		ImageInputs  int64             `json:"imageInputs"`
		ImageOutputs int64             `json:"imageOutputs"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	quote, err := service.QuoteModelPrice(service.QuoteRequest{
		UserID:       user.ID,
		ModelKey:     req.ModelKey,
		Quantity:     req.Quantity,
		Resolution:   req.Resolution,
		Context:      req.Context,
		ImageInputs:  req.ImageInputs,
		ImageOutputs: req.ImageOutputs,
	})
	if err != nil {
		if service.IsBillingPriceError(err) {
			Fail(w, "模型价格未配置或当前分组不可用")
			return
		}
		FailError(w, err)
		return
	}
	OK(w, quote)
}
