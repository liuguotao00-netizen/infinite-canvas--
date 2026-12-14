package handler

import (
	"encoding/json"
	"io"
	"net/http"

	"mfncanvas/internal/service"
)

func PublicLogicalModels(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	models, err := service.PublicLogicalModelsForUser(user, nil)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, map[string]any{"models": models})
}

func PublicLogicalModelsAvailable(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	var intent service.ModelRequestIntent
	if err := json.NewDecoder(r.Body).Decode(&intent); err != nil {
		Fail(w, "模型能力请求格式错误")
		return
	}
	models, err := service.PublicLogicalModelsForUser(user, &intent)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, map[string]any{"models": models})
}

func LogicalModelQuote(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPost {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	var intent service.ModelRequestIntent
	if err := json.NewDecoder(r.Body).Decode(&intent); err != nil {
		Fail(w, "模型报价请求格式错误")
		return
	}
	quote, err := service.QuoteLogicalModel(user.ID, id, intent)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, map[string]any{"quote": quote})
}

func AdminFeatureAvailability(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	features, err := service.AdminFeatureAvailability(actor)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, map[string]any{"features": features})
}

func AdminSaveFeatureAvailability(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	payload, err := io.ReadAll(io.LimitReader(r.Body, 16<<10))
	if err != nil {
		Fail(w, "请求参数无效")
		return
	}
	patch, ok := decodeFeatureAvailabilityPatch(payload)
	if !ok || (patch.FrontendModelsEnabled == nil && patch.CustomChannelsEnabled == nil && patch.CreditsEnabled == nil) {
		Fail(w, "请求参数无效")
		return
	}
	current, err := service.AdminFeatureAvailability(actor)
	if err != nil {
		FailError(w, err)
		return
	}
	saved, err := service.UpdateFeatureAvailability(actor, service.ApplyFeatureAvailabilityPatch(current, patch))
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, map[string]any{"features": saved})
}

func decodeFeatureAvailabilityPatch(payload []byte) (service.FeatureAvailabilityPatch, bool) {
	var wrapped struct {
		Features *service.FeatureAvailabilityPatch `json:"features"`
	}
	if err := json.Unmarshal(payload, &wrapped); err != nil {
		return service.FeatureAvailabilityPatch{}, false
	}
	if wrapped.Features != nil {
		return *wrapped.Features, true
	}
	var patch service.FeatureAvailabilityPatch
	if err := json.Unmarshal(payload, &patch); err != nil {
		return service.FeatureAvailabilityPatch{}, false
	}
	return patch, true
}
