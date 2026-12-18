package handler

import (
	"encoding/json"
	"net/http"

	"mfncanvas/internal/model"
	"mfncanvas/internal/service"
)

type adminChannelActionRequest struct {
	Index   *int               `json:"index"`
	Channel model.ModelChannel `json:"channel"`
	Model   string             `json:"model"`
}

func Settings(w http.ResponseWriter, r *http.Request) {
	settings, err := service.PublicSettings()
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, settings)
}

func AdminSettings(w http.ResponseWriter, r *http.Request) {
	settings, err := service.AdminSettings()
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, settings)
}

func AdminSiteSettings(w http.ResponseWriter, r *http.Request) {
	settings, err := service.AdminSiteSettings()
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, settings)
}

func AdminSaveSiteSettings(w http.ResponseWriter, r *http.Request) {
	var settings model.PublicSiteSetting
	if err := json.NewDecoder(r.Body).Decode(&settings); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	result, err := service.SaveAdminSiteSettings(settings)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func AdminSaveSettings(w http.ResponseWriter, r *http.Request) {
	var input service.AdminSettingsInput
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	result, err := service.SaveSettings(input)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func AdminSavePublicSettings(w http.ResponseWriter, r *http.Request) {
	var settings model.PublicSetting
	if err := json.NewDecoder(r.Body).Decode(&settings); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	result, err := service.SaveAdminPublicSettings(settings)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func AdminSavePaymentSettings(w http.ResponseWriter, r *http.Request) {
	var input service.AdminPaymentSettingsInput
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	result, err := service.SaveAdminPaymentSettings(input)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

type adminSmsSettingsRequest struct {
	Enabled bool                 `json:"enabled"`
	Sms     model.SmsAuthSetting `json:"sms"`
}

func AdminSaveSmsSettings(w http.ResponseWriter, r *http.Request) {
	var request adminSmsSettingsRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		Fail(w, "请求体格式不正确")
		return
	}
	result, err := service.SaveAdminSmsSettings(request.Enabled, request.Sms)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func AdminSaveBasicSettings(w http.ResponseWriter, r *http.Request) {
	var input service.AdminBasicSettingsInput
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	result, err := service.SaveAdminBasicSettings(input)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func AdminRuntimePolicy(w http.ResponseWriter, r *http.Request) {
	policy, err := service.RuntimePolicy()
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, policy)
}

func AdminSaveRuntimePolicy(w http.ResponseWriter, r *http.Request) {
	var policy model.RuntimePolicySetting
	if err := json.NewDecoder(r.Body).Decode(&policy); err != nil {
		Fail(w, "请求体格式不正确")
		return
	}
	result, err := service.SaveAdminRuntimePolicy(policy)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func AdminResetRuntimePolicy(w http.ResponseWriter, r *http.Request) {
	result, err := service.ResetAdminRuntimePolicy()
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func AdminSaveStorageSettings(w http.ResponseWriter, r *http.Request) {
	var input service.AdminStorageSettingsInput
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	result, err := service.SaveAdminStorageSettings(input)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func AdminSaveChannelSettings(w http.ResponseWriter, r *http.Request) {
	var input service.AdminChannelSettingsInput
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	result, err := service.SaveAdminChannelSettings(input)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}
