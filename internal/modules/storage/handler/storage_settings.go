package storage

import (
	"encoding/json"
	"net/http"

	storagedto "mfncanvas/internal/modules/storage/dto"
	"mfncanvas/internal/platform/httpx"
)

type storageSettingsStoragePayload struct {
	Mode                    string                                 `json:"mode"`
	ServerPublicBaseURL     string                                 `json:"serverPublicBaseUrl"`
	AllowPrivateProxy       *bool                                  `json:"allowPrivateProxy"`
	LocalOffloadBudgetBytes int64                                  `json:"localOffloadBudgetBytes"`
	OffloadEnabled          *bool                                  `json:"offloadEnabled"`
	Providers               []storagedto.StorageProvider           `json:"providers"`
	CapacityCheck           storagedto.StorageCapacityCheckSetting `json:"capacityCheck"`
	CapacityLimitBytes      int64                                  `json:"capacityLimitBytes"`
}

// adminStorageSettingsSaveRequest 兼容管理端完整 AdminSettings 回传：只采用 private.storage，
// 其余已知字段接受但忽略；未知字段仍由统一严格解码拒绝。
type adminStorageSettingsSaveRequest struct {
	Public  json.RawMessage `json:"public,omitempty"`
	Private struct {
		Channels json.RawMessage               `json:"channels,omitempty"`
		APILog   json.RawMessage               `json:"apiLog,omitempty"`
		Auth     json.RawMessage               `json:"auth,omitempty"`
		Storage  storageSettingsStoragePayload `json:"storage"`
		Runtime  json.RawMessage               `json:"runtime,omitempty"`
		Payment  json.RawMessage               `json:"payment,omitempty"`
	} `json:"private"`
}

func fromStorageSettingsPayload(payload storageSettingsStoragePayload) storagedto.PrivateStorageSetting {
	return storagedto.PrivateStorageSetting{
		Mode: payload.Mode, ServerPublicBaseURL: payload.ServerPublicBaseURL,
		AllowPrivateProxy: payload.AllowPrivateProxy, LocalOffloadBudgetBytes: payload.LocalOffloadBudgetBytes,
		OffloadEnabled: payload.OffloadEnabled, Providers: payload.Providers,
		CapacityCheck: payload.CapacityCheck, CapacityLimitBytes: payload.CapacityLimitBytes,
	}
}

// AdminStorageSettings GET /api/admin/settings/storage：返回 storage 模块自有的脱敏配置视图。
func (endpoints Endpoints) AdminStorageSettings(w http.ResponseWriter, r *http.Request) {
	result, err := endpoints.StorageUseCases.AdminStorageSettings()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// AdminSaveStorageSettings POST /api/admin/settings/storage：保存存储配置并返回完整管理端设置视图。
func (endpoints Endpoints) AdminSaveStorageSettings(w http.ResponseWriter, r *http.Request) {
	var request adminStorageSettingsSaveRequest
	if err := httpx.DecodeJSON(w, r, &request); err != nil {
		return
	}
	actorID := ""
	if user, ok := endpoints.UserFromContext(r.Context()); ok {
		actorID = user.ID
	}
	raw, err := endpoints.StorageUseCases.SaveAdminStorageSettings(actorID, fromStorageSettingsPayload(request.Private.Storage))
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, json.RawMessage(raw))
}
