package handler

import (
	"encoding/json"
	"net/http"
	"strings"

	"mfncanvas/internal/service"
)

func BillingQuote(w http.ResponseWriter, r *http.Request) {
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req struct {
		ModelKey              string            `json:"modelKey"`
		ChannelID             string            `json:"channelId"`
		Quantity              int64             `json:"quantity"`
		Resolution            string            `json:"resolution"`
		Context               map[string]string `json:"context"`
		ImageInputs           int64             `json:"imageInputs"`
		ImageOutputs          int64             `json:"imageOutputs"`
		ReferenceVideoCount   int64             `json:"referenceVideoCount"`
		ReferenceVideoSeconds int64             `json:"referenceVideoSeconds"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	intent := billingQuoteIntent(req.Resolution, req.Quantity, req.Context, req.ReferenceVideoCount, req.ReferenceVideoSeconds)
	quoted, err := service.QuoteChannelModel(user.ID, service.ChannelModelQuoteRequest{
		ChannelID: req.ChannelID,
		ModelKey:  req.ModelKey,
		Intent:    intent,
	})
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, quoted)
}

func billingQuoteIntent(resolution string, quantity int64, context map[string]string, refCount, refSeconds int64) service.ModelRequestIntent {
	capability := "image"
	if context != nil {
		if context["videoSeconds"] != "" || context["vquality"] != "" || context["seconds"] != "" {
			capability = "video"
		} else if context["audioSeconds"] != "" || context["audioVoice"] != "" {
			capability = "audio"
		}
	}
	options := map[string]any{}
	for key, value := range context {
		if strings.TrimSpace(value) != "" {
			options[key] = value
		}
	}
	if strings.TrimSpace(resolution) != "" {
		if capability == "video" {
			options["vquality"] = resolution
			options["resolution"] = resolution
		} else {
			options["imageResolution"] = resolution
		}
	}
	if quantity > 0 {
		if capability == "video" || capability == "audio" {
			options["videoSeconds"] = quantity
			options["seconds"] = quantity
		} else {
			options["count"] = quantity
			options["n"] = quantity
		}
	}
	intent := service.ModelRequestIntent{Capability: capability, Options: options, Inputs: map[string]int{}}
	if refCount > 0 {
		intent.Inputs["video"] = int(refCount)
		if refSeconds > 0 {
			intent.Options["referenceVideoSeconds"] = refSeconds
		}
	}
	return intent
}
