package settings

import (
	"encoding/json"
	"io"
	settingssvc "mfncanvas/internal/modules/settings/service"
	"mfncanvas/internal/platform/httpx"
	"net/http"
)

func (endpoints Endpoints) AdminFeatureAvailability(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.Fail(w, "未登录或权限不足")
		return
	}
	features, err := endpoints.FeatureAvailabilityUseCases.AdminFeatureAvailability(actor.Actor())
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, featureAvailabilityResponse{Features: features})
}

func (endpoints Endpoints) AdminSaveFeatureAvailability(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.Fail(w, "未登录或权限不足")
		return
	}
	payload, err := io.ReadAll(io.LimitReader(r.Body, 16<<10))
	if err != nil {
		httpx.Fail(w, "请求参数无效")
		return
	}
	patch, ok := decodeFeatureAvailabilityPatch(payload)
	if !ok || (patch.CreditsEnabled == nil && patch.FrontendModelsEnabled == nil && patch.PluginCenterEnabled == nil && patch.SystemPluginsVisibleToUsers == nil && patch.LocalBridgeEnabled == nil) {
		httpx.Fail(w, "请求参数无效")
		return
	}
	current, err := endpoints.FeatureAvailabilityUseCases.AdminFeatureAvailability(actor.Actor())
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	saved, err := endpoints.FeatureAvailabilityUseCases.UpdateFeatureAvailability(actor.Actor(), settingssvc.ApplyFeatureAvailabilityPatch(current, patch))
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, featureAvailabilityResponse{Features: saved})
}

func decodeFeatureAvailabilityPatch(payload []byte) (settingssvc.FeatureAvailabilityPatch, bool) {
	var wrapped struct {
		Features *settingssvc.FeatureAvailabilityPatch `json:"features"`
	}
	if err := json.Unmarshal(payload, &wrapped); err != nil {
		return settingssvc.FeatureAvailabilityPatch{}, false
	}
	if wrapped.Features != nil {
		return *wrapped.Features, true
	}
	var patch settingssvc.FeatureAvailabilityPatch
	if err := json.Unmarshal(payload, &patch); err != nil {
		return settingssvc.FeatureAvailabilityPatch{}, false
	}
	return patch, true
}
