package bootstrap

import (
	"encoding/json"
	"mfncanvas/internal/testutil/testdb"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	settingsapp "mfncanvas/internal/modules/settings/application"
	storagedto "mfncanvas/internal/modules/storage/dto"
	storagesvc "mfncanvas/internal/modules/storage/service"
	usersdto "mfncanvas/internal/modules/users/dto"
	userssvc "mfncanvas/internal/modules/users/service"
)

func TestStorageSettingsHTTPRoutesAndNoSettingsDualTrack(t *testing.T) {
	db := testdb.OpenTestDB(t)
	storageService := storagesvc.NewService(db, storagesvc.ServiceDeps{})
	settingsApp := settingsapp.New(db, settingsapp.Deps{})
	storageHTTP := bindStorageHTTP(storageService)
	configHTTP := bindConfigurationHTTP(settingsApp)

	now := time.Now().UTC()
	provider := storagedto.StorageProvider{
		ID: "prov-http-1", Name: "s3", Vendor: storagedto.StorageVendorS3, Type: storagedto.StorageProviderTypeS3,
		S3Preset: "aws", Endpoint: "https://s3.us-east-1.amazonaws.com", Region: "us-east-1", Bucket: "media",
		AccessKeyID: "AKID", SecretAccessKey: "SECRET", PathPrefix: "mfncanvas", Enabled: true,
	}
	provider.TestTicket = storagesvc.IssueStorageTestTicket(provider, storagesvc.StorageTestTicketHost, now)
	payload := map[string]any{
		"mode": "server_s3", "serverPublicBaseUrl": "https://canvas.example.com",
		"providers": []any{map[string]any{
			"id": provider.ID, "name": provider.Name, "vendor": provider.Vendor, "type": provider.Type,
			"s3Preset": provider.S3Preset, "endpoint": provider.Endpoint, "region": provider.Region,
			"bucket": provider.Bucket, "accessKeyId": provider.AccessKeyID, "secretAccessKey": provider.SecretAccessKey,
			"pathPrefix": provider.PathPrefix, "enabled": true, "testTicket": provider.TestTicket,
		}},
	}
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
	// 保存存储设置直接返回本域最小 DTO（AdminPrivateStorageSettingView），严禁跨模块拼整包 AdminSettings。
	if strings.Contains(bodyText, `"public"`) || strings.Contains(bodyText, `"channels"`) {
		t.Fatalf("save storage response must not include AdminSettings envelope: %s", bodyText)
	}
	var saveEnvelope struct {
		Code int `json:"code"`
		Data struct {
			Mode      string `json:"mode"`
			Providers []struct {
				ID                 string `json:"id"`
				SecretAccessKey    string `json:"secretAccessKey"`
				HasSecretAccessKey bool   `json:"hasSecretAccessKey"`
			} `json:"providers"`
		} `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &saveEnvelope); err != nil {
		t.Fatal(err)
	}
	if saveEnvelope.Code != 0 || saveEnvelope.Data.Mode != "server_s3" ||
		len(saveEnvelope.Data.Providers) != 1 || saveEnvelope.Data.Providers[0].ID != provider.ID ||
		saveEnvelope.Data.Providers[0].SecretAccessKey != "" || !saveEnvelope.Data.Providers[0].HasSecretAccessKey {
		t.Fatalf("save storage response = %s", recorder.Body.String())
	}

	// GET /api/admin/settings/public 不得投影 storage；/api/settings 公开设置同样不得再返回 storage 字段。
	adminPublicRec := httptest.NewRecorder()
	configHTTP.AdminPublicSettings(adminPublicRec, httptest.NewRequest(http.MethodGet, "/api/admin/settings/public", nil))
	if adminPublicRec.Code != http.StatusOK || strings.Contains(adminPublicRec.Body.String(), `"storage"`) {
		t.Fatalf("admin public settings must not contain storage projection: status=%d body=%s", adminPublicRec.Code, adminPublicRec.Body.String())
	}
	publicRecorder := httptest.NewRecorder()
	configHTTP.Settings(publicRecorder, httptest.NewRequest(http.MethodGet, "/api/settings", nil))
	if publicRecorder.Code != http.StatusOK || strings.Contains(publicRecorder.Body.String(), `"storage"`) {
		t.Fatalf("public settings storage field leaked: status=%d body=%s", publicRecorder.Code, publicRecorder.Body.String())
	}

	// GET /api/admin/settings/storage 返回 storage 模块脱敏视图。
	direct := httptest.NewRecorder()
	storageHTTP.AdminStorageSettings(direct, httptest.NewRequest(http.MethodGet, "/api/admin/settings/storage", nil))
	if direct.Code != http.StatusOK || strings.Contains(direct.Body.String(), "SECRET") || !strings.Contains(direct.Body.String(), `"hasSecretAccessKey":true`) || !strings.Contains(direct.Body.String(), `"id":"prov-http-1"`) {
		t.Fatalf("direct storage settings response status=%d body=%s", direct.Code, direct.Body.String())
	}
}

// TestSettingsSectionHTTPUsesMinimalDomainPayloadsAndIsolatesStorage 验证 W4-B 双硬切：
// basic/channels/payment/sms/storage 子接口均只接收并仅返回本域最小 DTO，且彼此隔离不覆写存储配置。
func TestSettingsSectionHTTPUsesMinimalDomainPayloadsAndIsolatesStorage(t *testing.T) {
	db := testdb.OpenTestDB(t)
	storageService := storagesvc.NewService(db, storagesvc.ServiceDeps{})
	settingsApp := settingsapp.New(db, settingsapp.Deps{})
	storageHTTP := bindStorageHTTP(storageService)
	configHTTP := bindConfigurationHTTP(settingsApp)

	now := time.Now().UTC()
	provider := storagedto.StorageProvider{
		ID: "prov-env", Name: "s3", Vendor: storagedto.StorageVendorS3, Type: storagedto.StorageProviderTypeS3,
		S3Preset: "aws", Endpoint: "https://s3.us-east-1.amazonaws.com", Region: "us-east-1", Bucket: "media",
		AccessKeyID: "AKID", SecretAccessKey: "SECRET", PathPrefix: "mfncanvas", Enabled: true,
	}
	provider.TestTicket = storagesvc.IssueStorageTestTicket(provider, storagesvc.StorageTestTicketHost, now)
	saveStorageBody := map[string]any{
		"mode": "server_s3", "serverPublicBaseUrl": "https://canvas.example.com",
		"providers": []any{map[string]any{
			"id": provider.ID, "name": provider.Name, "vendor": provider.Vendor, "type": provider.Type,
			"s3Preset": provider.S3Preset, "endpoint": provider.Endpoint, "region": provider.Region,
			"bucket": provider.Bucket, "accessKeyId": provider.AccessKeyID, "secretAccessKey": provider.SecretAccessKey,
			"pathPrefix": provider.PathPrefix, "enabled": true, "testTicket": provider.TestTicket,
		}},
	}
	rawStorage, _ := json.Marshal(saveStorageBody)
	req := httptest.NewRequest(http.MethodPost, "/api/admin/settings/storage", strings.NewReader(string(rawStorage)))
	req = req.WithContext(userssvc.WithUser(req.Context(), usersdto.AuthUser{ID: "admin-env", Username: "admin", Role: usersdto.UserRoleAdmin}))
	rec := httptest.NewRecorder()
	storageHTTP.AdminSaveStorageSettings(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("save storage status=%d body=%s", rec.Code, rec.Body.String())
	}

	for _, testCase := range []struct {
		name    string
		body    string
		wantKey string
		forbid  []string
		call    func(http.ResponseWriter, *http.Request)
	}{
		{
			name:    "basic",
			body:    `{"auth":{"allowRegister":true,"legal":{"termsUrl":"https://example.com/t","privacyUrl":""}},"apiLog":{"cleanup":{"enabled":false,"retentionDays":30,"cron":"0 4 * * *"}}}`,
			wantKey: `"apiLog"`,
			forbid:  []string{`"private"`, `"storage"`, `"channels"`},
			call:    configHTTP.AdminSaveBasicSettings,
		},
		{
			name:    "payment",
			body:    `{"defaultCurrency":"CNY","usdCnyRate":"7.2","membership":{"salesEnabled":false},"storage":{"salesEnabled":false}}`,
			wantKey: `"defaultCurrency"`,
			forbid:  []string{`"private"`, `"storage":{"mode"`, `"channels"`},
			call:    configHTTP.AdminSavePaymentSettings,
		},
		{
			name:    "sms",
			body:    `{"enabled":false,"sms":{"provider":"","codeTtlSeconds":300,"sendIntervalSeconds":60,"phoneHourlyLimit":5,"phoneDailyLimit":10,"ipHourlyLimit":10,"ipDailyLimit":30,"globalDailyLimit":3000,"phoneBlacklist":[],"ipBlacklist":[]}}`,
			wantKey: `"sms"`,
			forbid:  []string{`"private"`, `"storage"`, `"channels"`},
			call:    configHTTP.AdminSaveSmsSettings,
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/admin/settings/"+testCase.name, strings.NewReader(testCase.body))
			req = req.WithContext(userssvc.WithUser(req.Context(), usersdto.AuthUser{ID: "admin-env", Username: "admin", Role: usersdto.UserRoleAdmin}))
			rec := httptest.NewRecorder()
			testCase.call(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("%s save status=%d body=%s", testCase.name, rec.Code, rec.Body.String())
			}
			text := rec.Body.String()
			if !strings.Contains(text, testCase.wantKey) {
				t.Fatalf("%s response missing %s: %s", testCase.name, testCase.wantKey, text)
			}
			for _, bad := range testCase.forbid {
				if strings.Contains(text, bad) {
					t.Fatalf("%s response leaked cross-domain key %s: %s", testCase.name, bad, text)
				}
			}
		})
	}
	// 其他分项保存绝不影响 storage 模块配置。
	view, err := storageService.AdminStorageSettingsView()
	if err != nil {
		t.Fatal(err)
	}
	if view.Mode != "server_s3" || len(view.Providers) != 1 || view.Providers[0].ID != provider.ID {
		t.Fatalf("storage settings mutated by other sections: %#v", view)
	}
}

// TestAdminSettingsMinimalDTOEndpointsLocalStorage 使用本地存储模式离线验证全部 5 个管理端设置子接口的双硬切最小 DTO 契约。
func TestAdminSettingsMinimalDTOEndpointsLocalStorage(t *testing.T) {
	db := testdb.OpenTestDB(t)
	storageService := storagesvc.NewService(db, storagesvc.ServiceDeps{})
	settingsApp := settingsapp.New(db, settingsapp.Deps{})
	storageHTTP := bindStorageHTTP(storageService)
	configHTTP := bindConfigurationHTTP(settingsApp)
	adminCtx := userssvc.WithUser(httptest.NewRequest(http.MethodPost, "/", nil).Context(), usersdto.AuthUser{
		ID: "admin-local", Username: "admin", Role: usersdto.UserRoleAdmin,
	})

	// 1. POST /api/admin/settings/storage 直接收/返本域最小 DTO。
	storageReq := httptest.NewRequest(http.MethodPost, "/api/admin/settings/storage", strings.NewReader(`{"mode":"server_local","serverPublicBaseUrl":"https://local.example.com/","providers":[]}`)).WithContext(adminCtx)
	storageRec := httptest.NewRecorder()
	storageHTTP.AdminSaveStorageSettings(storageRec, storageReq)
	if storageRec.Code != http.StatusOK {
		t.Fatalf("save local storage status=%d body=%s", storageRec.Code, storageRec.Body.String())
	}
	if strings.Contains(storageRec.Body.String(), `"public"`) || !strings.Contains(storageRec.Body.String(), `"serverPublicBaseUrl":"https://local.example.com"`) {
		t.Fatalf("save storage response must be minimal storage DTO: %s", storageRec.Body.String())
	}

	// 2. basic/channels/payment/sms 均仅收/返各自最小 DTO 且互不影响。
	for _, tc := range []struct {
		name    string
		body    string
		wantKey string
		forbid  []string
		call    func(http.ResponseWriter, *http.Request)
	}{
		{
			name:    "basic",
			body:    `{"auth":{"allowRegister":false,"legal":{"termsUrl":"https://example.com/terms","privacyUrl":""}},"apiLog":{"cleanup":{"enabled":true,"retentionDays":14,"cron":"0 3 * * *"}}}`,
			wantKey: `"retentionDays":14`,
			forbid:  []string{`"private"`, `"storage"`, `"channels"`},
			call:    configHTTP.AdminSaveBasicSettings,
		},
		{
			name:    "payment",
			body:    `{"defaultCurrency":"USD","usdCnyRate":"7.25","membership":{"salesEnabled":true},"storage":{"salesEnabled":false}}`,
			wantKey: `"defaultCurrency":"USD"`,
			forbid:  []string{`"private"`, `"serverPublicBaseUrl"`, `"channels"`},
			call:    configHTTP.AdminSavePaymentSettings,
		},
		{
			name:    "sms",
			body:    `{"enabled":true,"sms":{"provider":"aliyun","codeTtlSeconds":300,"sendIntervalSeconds":60,"phoneHourlyLimit":5,"phoneDailyLimit":10,"ipHourlyLimit":10,"ipDailyLimit":30,"globalDailyLimit":3000,"phoneBlacklist":[],"ipBlacklist":[]}}`,
			wantKey: `"enabled":true`,
			forbid:  []string{`"private"`, `"storage"`, `"channels"`},
			call:    configHTTP.AdminSaveSmsSettings,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/admin/settings/"+tc.name, strings.NewReader(tc.body)).WithContext(adminCtx)
			rec := httptest.NewRecorder()
			tc.call(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("%s status=%d body=%s", tc.name, rec.Code, rec.Body.String())
			}
			text := rec.Body.String()
			if !strings.Contains(text, tc.wantKey) {
				t.Fatalf("%s missing %s: %s", tc.name, tc.wantKey, text)
			}
			for _, bad := range tc.forbid {
				if strings.Contains(text, bad) {
					t.Fatalf("%s leaked cross-domain key %s: %s", tc.name, bad, text)
				}
			}
		})
	}

	// 3. 6 个对称子域 GET 均返回各自最小脱敏 DTO 且互不跨模块缝合。
	for _, tc := range []struct {
		path    string
		wantKey string
		forbid  []string
		call    func(http.ResponseWriter, *http.Request)
	}{
		{path: "/api/admin/settings/basic", wantKey: `"retentionDays":14`, forbid: []string{`"private"`, `"channels"`, `"serverPublicBaseUrl"`}, call: configHTTP.AdminBasicSettings},
		{path: "/api/admin/settings/payment", wantKey: `"defaultCurrency":"USD"`, forbid: []string{`"private"`, `"channels"`, `"serverPublicBaseUrl"`}, call: configHTTP.AdminPaymentSettings},
		{path: "/api/admin/settings/sms", wantKey: `"enabled":true`, forbid: []string{`"private"`, `"channels"`, `"serverPublicBaseUrl"`}, call: configHTTP.AdminSmsSettings},
		{path: "/api/admin/settings/public", wantKey: `"modelChannel"`, forbid: []string{`"private"`, `"serverPublicBaseUrl"`}, call: configHTTP.AdminPublicSettings},
		{path: "/api/admin/settings/storage", wantKey: `"serverPublicBaseUrl":"https://local.example.com"`, forbid: []string{`"public"`, `"channels"`}, call: storageHTTP.AdminStorageSettings},
	} {
		getRec := httptest.NewRecorder()
		tc.call(getRec, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if getRec.Code != http.StatusOK || !strings.Contains(getRec.Body.String(), tc.wantKey) {
			t.Fatalf("GET %s invalid: status=%d body=%s", tc.path, getRec.Code, getRec.Body.String())
		}
		for _, bad := range tc.forbid {
			if strings.Contains(getRec.Body.String(), bad) {
				t.Fatalf("GET %s leaked %s: %s", tc.path, bad, getRec.Body.String())
			}
		}
	}
}
