package storage

import (
	"net/http"
	"strings"

	storagedto "mfncanvas/internal/modules/storage/dto"
	"mfncanvas/internal/platform/httpx"
	"mfncanvas/internal/platform/kernel"
)

// AdminStorageSettings GET /api/admin/settings/storage：返回 storage 模块自有的脱敏配置视图。
func (endpoints Endpoints) AdminStorageSettings(w http.ResponseWriter, r *http.Request) {
	result, err := endpoints.StorageUseCases.AdminStorageSettings()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// AdminSaveStorageSettings POST /api/admin/settings/storage：保存存储配置并返回 storage 模块脱敏视图；
// 空操作者身份强制 403 拒绝，绝不允许无操作者写配置或跳过审计。
func (endpoints Endpoints) AdminSaveStorageSettings(w http.ResponseWriter, r *http.Request) {
	var payload storagedto.PrivateStorageSetting
	if err := httpx.DecodeJSON(w, r, &payload); err != nil {
		return
	}
	actorID := ""
	if endpoints.UserFromContext != nil {
		if user, ok := endpoints.UserFromContext(r.Context()); ok {
			actorID = strings.TrimSpace(user.ID)
		}
	}
	if actorID == "" {
		httpx.FailError(w, kernel.NewBusinessError(kernel.ReasonForbidden, "缺少操作者身份"))
		return
	}
	result, err := endpoints.StorageUseCases.SaveAdminStorageSettings(actorID, payload)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}
