package bootstrap

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	channelsapp "mfncanvas/internal/modules/channels/application"
	settingsapp "mfncanvas/internal/modules/settings/application"
	storagedto "mfncanvas/internal/modules/storage/dto"
	storagesvc "mfncanvas/internal/modules/storage/service"
	usersdto "mfncanvas/internal/modules/users/dto"
	userssvc "mfncanvas/internal/modules/users/service"
	"mfncanvas/internal/platform/database"
)

func TestStorageSettingsHTTPRoutesAndNoSettingsDualTrack(t *testing.T) {
	db := database.OpenTestDB(t)
	storageService := storagesvc.NewService(db, storagesvc.ServiceDeps{})
	settingsApp := settingsapp.New(db, settingsapp.Deps{Channels: channelsapp.SettingsChannelAdapter{}})
	storageHTTP := bindStorageHTTP(db, storageService, settingsApp)
	configHTTP := bindConfigurationHTTP(settingsApp, storageService)

	now := time.Now().UTC()
	provider := storagedto.StorageProvider{
		ID: "prov-http-1", Name: "s3", Vendor: storagedto.StorageVendorS3, Type: storagedto.StorageProviderTypeS3,
		S3Preset: "aws", Endpoint: "https://s3.us-east-1.amazonaws.com", Region: "us-east-1", Bucket: "media",
		AccessKeyID: "AKID", SecretAccessKey: "SECRET", PathPrefix: "mfncanvas", Enabled: true,
	}
	provider.TestTicket = storagesvc.IssueStorageTestTicket(provider, storagesvc.StorageTestTicketHost, now)
	payload := map[string]any{"private": map[string]any{"storage": map[string]any{
		"mode": "server_sqlite_s3", "serverPublicBaseUrl": "https://canvas.example.com",
		"providers": []any{map[string]any{
			"id": provider.ID, "name": provider.Name, "vendor": provider.Vendor, "type": provider.Type,
			"s3Preset": provider.S3Preset, "endpoint": provider.Endpoint, "region": provider.Region,
			"bucket": provider.Bucket, "accessKeyId": provider.AccessKeyID, "secretAccessKey": provider.SecretAccessKey,
			"pathPrefix": provider.PathPrefix, "enabled": true, "testTicket": provider.TestTicket,
		}},
	}}}
	rawBody, _ := json.Marshal(payload)
	request := httptest.NewRequest(http.MethodPost, "/api/admin/settings/storage", strings.NewReader(string(rawBody)))
	request = request.WithContext(userssvc.WithUser(request.Context(), usersdto.AuthUser{ID: "admin-http", Username: "admin", Role: usersdto.UserRoleAdmin}))
	recorder := httptest.NewRecorder()
	storageHTTP.AdminSaveStorageSettings(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("save storage status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	bodyText := recorder.Body.String()
	for _, secret := range []string{"SECRET", provider.TestTicket} {
		if strings.Contains(bodyText, secret) {
			t.Fatalf("response leaked secret/ticket %q: %s", secret, bodyText)
		}
	}
	var saveEnvelope struct {
		Code int `json:"code"`
		Data struct {
			Private struct {
				Storage struct {
					Mode      string `json:"mode"`
					Providers []struct {
						ID                 string `json:"id"`
						SecretAccessKey    string `json:"secretAccessKey"`
						HasSecretAccessKey bool   `json:"hasSecretAccessKey"`
					} `json:"providers"`
				} `json:"storage"`
			} `json:"private"`
		} `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &saveEnvelope); err != nil {
		t.Fatal(err)
	}
	if saveEnvelope.Code != 0 || saveEnvelope.Data.Private.Storage.Mode != "server_sqlite_s3" ||
		len(saveEnvelope.Data.Private.Storage.Providers) != 1 || saveEnvelope.Data.Private.Storage.Providers[0].ID != provider.ID ||
		saveEnvelope.Data.Private.Storage.Providers[0].SecretAccessKey != "" || !saveEnvelope.Data.Private.Storage.Providers[0].HasSecretAccessKey {
		t.Fatalf("save storage response = %s", recorder.Body.String())
	}

	// GET /api/admin/settings 聚合视图必须从 storage 模块读取并保持脱敏；公开设置不再投影 storage。
	getRecorder := httptest.NewRecorder()
	configHTTP.AdminSettings(getRecorder, httptest.NewRequest(http.MethodGet, "/api/admin/settings", nil))
	if getRecorder.Code != http.StatusOK {
		t.Fatalf("admin settings status=%d body=%s", getRecorder.Code, getRecorder.Body.String())
	}
	if strings.Contains(getRecorder.Body.String(), "SECRET") || !strings.Contains(getRecorder.Body.String(), `"hasSecretAccessKey":true`) {
		t.Fatalf("admin settings storage view invalid: %s", getRecorder.Body.String())
	}
	var adminSettingsEnvelope struct {
		Data struct {
			Public map[string]any `json:"public"`
		} `json:"data"`
	}
	if err := json.Unmarshal(getRecorder.Body.Bytes(), &adminSettingsEnvelope); err != nil {
		t.Fatal(err)
	}
	if _, exists := adminSettingsEnvelope.Data.Public["storage"]; exists {
		t.Fatalf("public settings must not contain storage projection: %s", getRecorder.Body.String())
	}
	// /api/settings 公开设置同样不得再返回 storage 字段。
	publicRecorder := httptest.NewRecorder()
	configHTTP.Settings(publicRecorder, httptest.NewRequest(http.MethodGet, "/api/settings", nil))
	if publicRecorder.Code != http.StatusOK || strings.Contains(publicRecorder.Body.String(), `"storage"`) {
		t.Fatalf("public settings storage field leaked: status=%d body=%s", publicRecorder.Code, publicRecorder.Body.String())
	}

	// GET /api/admin/settings/storage 返回 storage 模块脱敏视图。
	direct := httptest.NewRecorder()
	storageHTTP.AdminStorageSettings(direct, httptest.NewRequest(http.MethodGet, "/api/admin/settings/storage", nil))
	if direct.Code != http.StatusOK || strings.Contains(direct.Body.String(), "SECRET") || !strings.Contains(direct.Body.String(), `"id":"prov-http-1"`) {
		t.Fatalf("direct storage settings response status=%d body=%s", direct.Code, direct.Body.String())
	}
}

func TestSettingsSectionHTTPAcceptsFullAdminSettingsEnvelope(t *testing.T) {
	db := database.OpenTestDB(t)
	storageService := storagesvc.NewService(db, storagesvc.ServiceDeps{})
	settingsApp := settingsapp.New(db, settingsapp.Deps{Channels: channelsapp.SettingsChannelAdapter{}})
	storageHTTP := bindStorageHTTP(db, storageService, settingsApp)
	configHTTP := bindConfigurationHTTP(settingsApp, storageService)

	now := time.Now().UTC()
	provider := storagedto.StorageProvider{
		ID: "prov-env", Name: "s3", Vendor: storagedto.StorageVendorS3, Type: storagedto.StorageProviderTypeS3,
		S3Preset: "aws", Endpoint: "https://s3.us-east-1.amazonaws.com", Region: "us-east-1", Bucket: "media",
		AccessKeyID: "AKID", SecretAccessKey: "SECRET", PathPrefix: "mfncanvas", Enabled: true,
	}
	provider.TestTicket = storagesvc.IssueStorageTestTicket(provider, storagesvc.StorageTestTicketHost, now)
	saveStorageBody := map[string]any{"private": map[string]any{"storage": map[string]any{
		"mode": "server_sqlite_s3", "serverPublicBaseUrl": "https://canvas.example.com",
		"providers": []any{map[string]any{
			"id": provider.ID, "name": provider.Name, "vendor": provider.Vendor, "type": provider.Type,
			"s3Preset": provider.S3Preset, "endpoint": provider.Endpoint, "region": provider.Region,
			"bucket": provider.Bucket, "accessKeyId": provider.AccessKeyID, "secretAccessKey": provider.SecretAccessKey,
			"pathPrefix": provider.PathPrefix, "enabled": true, "testTicket": provider.TestTicket,
		}},
	}}}
	rawStorage, _ := json.Marshal(saveStorageBody)
	req := httptest.NewRequest(http.MethodPost, "/api/admin/settings/storage", strings.NewReader(string(rawStorage)))
	req = req.WithContext(userssvc.WithUser(req.Context(), usersdto.AuthUser{ID: "admin-env", Username: "admin", Role: usersdto.UserRoleAdmin}))
	rec := httptest.NewRecorder()
	storageHTTP.AdminSaveStorageSettings(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("save storage status=%d body=%s", rec.Code, rec.Body.String())
	}

	fullEnvelope := `{
		"public": {
			"modelChannel": {"channels":[],"systemPrompt":"","systemPrompts":{"image":"","video":"","text":"","workflow":"","workflowAgent":""}},
			"auth": {"allowRegister": true, "sms": {"enabled": false}, "legal": {"termsUrl":"","privacyUrl":""}},
			"site": {"homeBanners": []},
			"features": {"creditsEnabled": true, "frontendModelsEnabled": false, "pluginCenterEnabled": false, "systemPluginsVisibleToUsers": true}
		},
		"private": {
			"channels": [],
			"apiLog": {"cleanup": {"enabled": false, "retentionDays": 30, "cron": "0 4 * * *"}},
			"auth": {"sms": {"provider": "", "codeTtlSeconds": 300, "sendIntervalSeconds": 60, "phoneHourlyLimit": 5, "phoneDailyLimit": 10, "ipHourlyLimit": 10, "ipDailyLimit": 30, "globalDailyLimit": 3000, "phoneBlacklist": [], "ipBlacklist": [], "aliyun": {"accessKeyId":"","accessKeySecret":"","region":"","sdkAppId":"","signName":"","templates":{"login":"","register":"","resetPassword":"","bind":""}}, "tencent": {"accessKeyId":"","accessKeySecret":"","region":"","sdkAppId":"","signName":"","templates":{"login":"","register":"","resetPassword":"","bind":""}}}},
			"storage": {"mode": "server_local"},
			"runtime": {"resource": {}, "storage": {}},
			"payment": {"defaultCurrency": "CNY", "usdCnyRate": "", "membership": {"salesEnabled": false}, "storage": {"salesEnabled": false}}
		}
	}`
	for _, testCase := range []struct {
		name string
		call func(http.ResponseWriter, *http.Request)
	}{
		{"basic", configHTTP.AdminSaveBasicSettings},
		{"channel", configHTTP.AdminSaveChannelSettings},
		{"payment", configHTTP.AdminSavePaymentSettings},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/admin/settings/"+testCase.name, strings.NewReader(fullEnvelope))
			req = req.WithContext(userssvc.WithUser(req.Context(), usersdto.AuthUser{ID: "admin-env", Username: "admin", Role: usersdto.UserRoleAdmin}))
			rec := httptest.NewRecorder()
			testCase.call(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("%s save full envelope status=%d body=%s", testCase.name, rec.Code, rec.Body.String())
			}
		})
	}
	// 其他分项保存携带的 private.storage 必须被忽略，不能覆盖 storage 模块配置。
	view, err := storageService.AdminStorageSettingsView()
	if err != nil {
		t.Fatal(err)
	}
	if view.Mode != "server_sqlite_s3" || len(view.Providers) != 1 || view.Providers[0].ID != provider.ID {
		t.Fatalf("storage settings mutated by other sections: %#v", view)
	}
}
