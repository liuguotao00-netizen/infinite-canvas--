package configuration

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	settingsdto "mfncanvas/internal/modules/settings/dto"
)

func decodeEnvelopeData(t *testing.T, recorder *httptest.ResponseRecorder) map[string]json.RawMessage {
	t.Helper()
	if recorder.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	var env struct {
		Code int                        `json:"code"`
		Data map[string]json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &env); err != nil {
		t.Fatalf("unmarshal response: %v body=%s", err, recorder.Body.String())
	}
	if env.Code != 0 {
		t.Fatalf("envelope code=%d body=%s", env.Code, recorder.Body.String())
	}
	return env.Data
}

func assertExactKeys(t *testing.T, data map[string]json.RawMessage, want ...string) {
	t.Helper()
	if len(data) != len(want) {
		t.Fatalf("keys=%v want=%v", data, want)
	}
	for _, key := range want {
		if _, ok := data[key]; !ok {
			t.Fatalf("missing key %q in %v", key, data)
		}
	}
}

func TestAdminSaveBasicSettingsMinimalContractAndRejectsLegacyEnvelope(t *testing.T) {
	var gotActor string
	var gotInput settingsdto.AdminBasicSettingsPayload
	endpoints := Endpoints{
		ActorID: func(context.Context) (string, bool) { return "admin-1", true },
		SettingsUseCases: SettingsUseCases{
			SaveAdminBasicSettings: func(actorID string, input settingsdto.AdminBasicSettingsPayload) (settingsdto.AdminBasicSettingsPayload, error) {
				gotActor = actorID
				gotInput = input
				return input, nil
			},
		},
	}

	req := httptest.NewRequest(http.MethodPost, "/api/admin/settings/basic", strings.NewReader(`{"auth":{"allowRegister":false,"legal":{"termsUrl":"https://t.example","privacyUrl":"https://p.example"}},"apiLog":{"cleanup":{"enabled":true,"retentionDays":14,"cron":"0 3 * * *"}}}`))
	rec := httptest.NewRecorder()
	endpoints.AdminSaveBasicSettings(rec, req)

	data := decodeEnvelopeData(t, rec)
	assertExactKeys(t, data, "auth", "apiLog")
	if gotActor != "admin-1" || gotInput.Auth.AllowRegister == nil || *gotInput.Auth.AllowRegister || gotInput.APILog.Cleanup.RetentionDays != 14 {
		t.Fatalf("unexpected actor=%q input=%+v", gotActor, gotInput)
	}

	// 旧整包 public/private 必须被严格解码拒绝。
	legacyReq := httptest.NewRequest(http.MethodPost, "/api/admin/settings/basic", strings.NewReader(`{"public":{"auth":{}},"private":{"apiLog":{}}}`))
	legacyRec := httptest.NewRecorder()
	endpoints.AdminSaveBasicSettings(legacyRec, legacyReq)
	if legacyRec.Code != http.StatusBadRequest {
		t.Fatalf("legacy envelope must return 400, got %d body=%s", legacyRec.Code, legacyRec.Body.String())
	}
}

func TestAdminSavePaymentSettingsMinimalContractAndRejectsLegacyEnvelope(t *testing.T) {
	var gotInput settingsdto.PrivatePaymentSetting
	endpoints := Endpoints{
		ActorID: func(context.Context) (string, bool) { return "admin-3", true },
		SettingsUseCases: SettingsUseCases{
			SaveAdminPaymentSettings: func(_ string, input settingsdto.PrivatePaymentSetting) (settingsdto.PrivatePaymentSetting, error) {
				gotInput = input
				input.DefaultCurrency = "USD"
				return input, nil
			},
		},
	}

	req := httptest.NewRequest(http.MethodPost, "/api/admin/settings/payment", strings.NewReader(`{"defaultCurrency":"usd","usdCnyRate":"7.25","membership":{"salesEnabled":true},"storage":{"salesEnabled":false}}`))
	rec := httptest.NewRecorder()
	endpoints.AdminSavePaymentSettings(rec, req)

	data := decodeEnvelopeData(t, rec)
	assertExactKeys(t, data, "defaultCurrency", "usdCnyRate", "membership", "storage")
	if gotInput.UsdCnyRate != "7.25" || !gotInput.Membership.SalesEnabled {
		t.Fatalf("unexpected payment input: %+v", gotInput)
	}

	legacyReq := httptest.NewRequest(http.MethodPost, "/api/admin/settings/payment", strings.NewReader(`{"private":{"payment":{"defaultCurrency":"CNY"}}}`))
	legacyRec := httptest.NewRecorder()
	endpoints.AdminSavePaymentSettings(legacyRec, legacyReq)
	if legacyRec.Code != http.StatusBadRequest {
		t.Fatalf("legacy envelope must return 400, got %d", legacyRec.Code)
	}
}

func TestAdminSaveSmsSettingsMinimalContractAndRejectsLegacyEnvelope(t *testing.T) {
	var gotInput settingsdto.AdminSmsSettingsPayload
	endpoints := Endpoints{
		ActorID: func(context.Context) (string, bool) { return "admin-4", true },
		SettingsUseCases: SettingsUseCases{
			SaveAdminSmsSettings: func(_ string, input settingsdto.AdminSmsSettingsPayload) (settingsdto.AdminSmsSettingsPayload, error) {
				gotInput = input
				input.Sms.Aliyun.AccessKeySecret = ""
				return input, nil
			},
		},
	}

	req := httptest.NewRequest(http.MethodPost, "/api/admin/settings/sms", strings.NewReader(`{"enabled":true,"sms":{"provider":"aliyun","aliyun":{"accessKeyId":"ak","accessKeySecret":"top-secret"}}}`))
	rec := httptest.NewRecorder()
	endpoints.AdminSaveSmsSettings(rec, req)

	data := decodeEnvelopeData(t, rec)
	assertExactKeys(t, data, "enabled", "sms")
	if !gotInput.Enabled || gotInput.Sms.Provider != "aliyun" {
		t.Fatalf("unexpected sms input: %+v", gotInput)
	}
	if strings.Contains(string(data["sms"]), "top-secret") {
		t.Fatalf("sms secret must be redacted: %s", data["sms"])
	}

	legacyReq := httptest.NewRequest(http.MethodPost, "/api/admin/settings/sms", strings.NewReader(`{"public":{"auth":{}},"private":{"auth":{}}}`))
	legacyRec := httptest.NewRecorder()
	endpoints.AdminSaveSmsSettings(legacyRec, legacyReq)
	if legacyRec.Code != http.StatusBadRequest {
		t.Fatalf("legacy envelope must return 400, got %d", legacyRec.Code)
	}
}

func TestAdminSettingsSubdomainGetHandlersReturnMinimalContracts(t *testing.T) {
	endpoints := Endpoints{
		SettingsUseCases: SettingsUseCases{
			AdminPublicSettings: func() (settingsdto.AdminPublicSettingsPayload, error) {
				return settingsdto.AdminPublicSettingsPayload{}, nil
			},
			AdminBasicSettings: func() (settingsdto.AdminBasicSettingsPayload, error) {
				return settingsdto.AdminBasicSettingsPayload{}, nil
			},
			AdminPaymentSettings: func() (settingsdto.PrivatePaymentSetting, error) {
				return settingsdto.PrivatePaymentSetting{DefaultCurrency: "CNY", UsdCnyRate: "7.2"}, nil
			},
			AdminSmsSettings: func() (settingsdto.AdminSmsSettingsPayload, error) {
				return settingsdto.AdminSmsSettingsPayload{Enabled: true, Sms: settingsdto.SmsAuthSetting{Provider: "aliyun"}}, nil
			},
		},
	}

	for _, tc := range []struct {
		path string
		call func(http.ResponseWriter, *http.Request)
		keys []string
	}{
		{path: "/api/admin/settings/public", call: endpoints.AdminPublicSettings, keys: []string{"modelChannel", "auth", "site", "features"}},
		{path: "/api/admin/settings/basic", call: endpoints.AdminBasicSettings, keys: []string{"auth", "apiLog"}},
		{path: "/api/admin/settings/payment", call: endpoints.AdminPaymentSettings, keys: []string{"defaultCurrency", "usdCnyRate", "membership", "storage"}},
		{path: "/api/admin/settings/sms", call: endpoints.AdminSmsSettings, keys: []string{"enabled", "sms"}},
	} {
		t.Run(tc.path, func(t *testing.T) {
			rec := httptest.NewRecorder()
			tc.call(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))
			data := decodeEnvelopeData(t, rec)
			assertExactKeys(t, data, tc.keys...)
		})
	}
}
