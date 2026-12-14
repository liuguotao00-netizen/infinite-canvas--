package handler

import (
	"encoding/json"
	"net/http"
	"strconv"

	"mfncanvas/internal/model"
	"mfncanvas/internal/service"
)

func AdminLogicalModels(w http.ResponseWriter, r *http.Request) {
	includeDisabled := r.URL.Query().Get("includeDisabled") != "0"
	// 硬切后列表不再隐式 sync；显式 ?refreshCache=1 仅失效选路缓存。
	if r.URL.Query().Get("refreshCache") == "1" || r.URL.Query().Get("sync") == "1" {
		if _, err := service.SyncLogicalModelsFromChannels(); err != nil {
			FailError(w, err)
			return
		}
	}
	items, err := service.ListLogicalModels(includeDisabled)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, items)
}

func AdminSyncLogicalModels(w http.ResponseWriter, r *http.Request) {
	created, err := service.SyncLogicalModelsFromChannels()
	if err != nil {
		FailError(w, err)
		return
	}
	items, listErr := service.ListLogicalModels(true)
	if listErr != nil {
		FailError(w, listErr)
		return
	}
	OK(w, map[string]any{"created": created, "items": items})
}

func AdminGetLogicalModel(w http.ResponseWriter, r *http.Request, id string) {
	item, err := service.GetLogicalModel(id)
	if err != nil {
		FailError(w, err)
		return
	}
	if item == nil {
		Fail(w, "模型不存在")
		return
	}
	OK(w, item)
}

func AdminSaveLogicalModel(w http.ResponseWriter, r *http.Request) {
	var item model.LogicalModel
	if err := json.NewDecoder(r.Body).Decode(&item); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	saved, err := service.SaveLogicalModel(item)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, saved)
}

func AdminDeleteLogicalModel(w http.ResponseWriter, r *http.Request, id string) {
	if err := service.DeleteLogicalModel(id); err != nil {
		FailError(w, err)
		return
	}
	OK(w, true)
}

func AdminSimulateLogicalModel(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPost {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	var intent service.ModelRequestIntent
	if err := json.NewDecoder(r.Body).Decode(&intent); err != nil {
		Fail(w, "路由模拟请求格式错误")
		return
	}
	result, err := service.SimulateLogicalModelRoute(actor, id, intent)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func AdminCreditPolicy(w http.ResponseWriter, r *http.Request) {
	policy, err := service.GetCreditPolicy()
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, policy)
}

func AdminSaveCreditPolicy(w http.ResponseWriter, r *http.Request) {
	var policy model.CreditPolicy
	if err := json.NewDecoder(r.Body).Decode(&policy); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	saved, err := service.SaveCreditPolicy(policy)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, saved)
}

func AdminBillingAutoRefundSetting(w http.ResponseWriter, r *http.Request) {
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	setting, err := service.AdminBillingAutoRefundSetting(actor)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, map[string]any{"setting": setting})
}

func AdminSaveBillingAutoRefundSetting(w http.ResponseWriter, r *http.Request) {
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	setting, err := service.UpdateAdminBillingAutoRefundSetting(actor, req.Enabled)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, map[string]any{"setting": setting})
}

func AdminFinanceKPI(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	kpi, err := service.AdminFinanceKPI(limit)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, kpi)
}
