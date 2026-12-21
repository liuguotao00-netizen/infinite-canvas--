package bootstrap

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	channelsapp "mfncanvas/internal/modules/channels/application"
	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsrepository "mfncanvas/internal/modules/channels/repository"
	channelssvc "mfncanvas/internal/modules/channels/service"
	settingsapp "mfncanvas/internal/modules/settings/application"
	settingsdto "mfncanvas/internal/modules/settings/dto"
	storagedto "mfncanvas/internal/modules/storage/dto"
	storagesvc "mfncanvas/internal/modules/storage/service"
	"mfncanvas/internal/platform/database"
)

func TestStorageSettingsSaveIntegration(t *testing.T) {
	db := database.OpenTestDB(t)
	storageApp := storagesvc.NewService(db, storagesvc.ServiceDeps{})
	provider := storagedto.StorageProvider{
		ID: "prov-1", Type: storagedto.StorageProviderTypeS3, Vendor: storagedto.StorageVendorS3, S3Preset: "aws",
		Endpoint: "https://s3.us-east-1.amazonaws.com", Region: "us-east-1", Bucket: "media",
		AccessKeyID: "AKID", SecretAccessKey: "SECRET", Enabled: true,
	}
	now := time.Now().UTC()
	provider.TestTicket = storagesvc.IssueStorageTestTicket(provider, "platform", now)

	view, err := storageApp.SaveAdminStorageSettings("admin-1", storagedto.PrivateStorageSetting{
		ServerPublicBaseURL: "https://canvas.example.com/", Providers: []storagedto.StorageProvider{provider},
	})
	if err != nil {
		t.Fatalf("save storage settings: %v", err)
	}
	if view.Mode != "server_sqlite_s3" || view.ServerPublicBaseURL != "https://canvas.example.com" {
		t.Fatalf("view storage = %#v", view)
	}
	if len(view.Providers) != 1 {
		t.Fatalf("providers = %#v", view.Providers)
	}
	masked := view.Providers[0]
	if masked.SecretAccessKey != "" || masked.SessionToken != "" || masked.TestTicket != "" || !masked.HasSecretAccessKey {
		t.Fatalf("provider response must hide secrets and ticket: %#v", masked)
	}
	// storage 自有表持久化密文，测试票据与明文绝不落库；storage_locations 同事务同步。
	var row struct {
		ValueJSON string `gorm:"column:value_json"`
	}
	if err := db.Table("storage_settings").Where("id = ?", "platform").Scan(&row).Error; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(row.ValueJSON, storagesvc.EncryptedSecretPrefix) || strings.Contains(row.ValueJSON, `"secretAccessKey":"SECRET"`) {
		t.Fatalf("storage secret not encrypted: %s", row.ValueJSON)
	}
	if strings.Contains(row.ValueJSON, provider.TestTicket) {
		t.Fatalf("test ticket must not persist in storage settings: %s", row.ValueJSON)
	}
	var count int64
	if err := db.Table("storage_locations").Where("scope = ? AND owner_id = ? AND provider = ?", "platform", "", storagedto.StorageVendorS3).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("storage_locations count = %d, want 1", count)
	}
	var locationValue string
	if err := db.Table("storage_locations").Select("value_json").Where("scope = ? AND owner_id = ?", "platform", "").Scan(&locationValue).Error; err != nil {
		t.Fatal(err)
	}
	if strings.Contains(locationValue, "SECRET") || !strings.Contains(locationValue, storagesvc.EncryptedSecretPrefix) {
		t.Fatalf("storage location value must be encrypted: %s", locationValue)
	}
	var auditCount int64
	if err := db.Table("admin_audit_events").Where("actor_user_id = ? AND action = ?", "admin-1", "settings.storage.update").Count(&auditCount).Error; err != nil || auditCount != 1 {
		t.Fatalf("storage settings audit count=%d err=%v", auditCount, err)
	}

	// 留空密钥沿用旧值；测试票据基于保留后的完整配置通过校验。
	reuse := provider
	reuse.SecretAccessKey = ""
	reuse.TestTicket = storagesvc.IssueStorageTestTicket(provider, "platform", now)
	if _, err := storageApp.SaveAdminStorageSettings("admin-1", storagedto.PrivateStorageSetting{
		ServerPublicBaseURL: "https://canvas.example.com", Providers: []storagedto.StorageProvider{reuse},
	}); err != nil {
		t.Fatalf("save with preserved secret: %v", err)
	}

	// 票据不匹配（换了密钥摘要）必须拒绝。
	mismatch := provider
	mismatch.SecretAccessKey = "OTHER"
	mismatch.TestTicket = storagesvc.IssueStorageTestTicket(provider, "platform", now)
	if _, err := storageApp.SaveAdminStorageSettings("admin-1", storagedto.PrivateStorageSetting{
		ServerPublicBaseURL: "https://canvas.example.com", Providers: []storagedto.StorageProvider{mismatch},
	}); err == nil {
		t.Fatal("mismatched test ticket must be rejected")
	}

	// storage_locations 写入失败时，storage_settings 与位置快照必须整体回滚。
	if err := db.Exec("CREATE TRIGGER test_fail_location_insert BEFORE INSERT ON storage_locations BEGIN SELECT RAISE(ABORT, 'forced location failure'); END").Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Exec("DROP TRIGGER IF EXISTS test_fail_location_insert").Error })
	rollbackProvider := provider
	rollbackProvider.Bucket = "rollback-bucket"
	rollbackProvider.SecretAccessKey = "ROLLBACK-SECRET"
	rollbackProvider.TestTicket = storagesvc.IssueStorageTestTicket(rollbackProvider, "platform", now)
	if _, err := storageApp.SaveAdminStorageSettings("admin-1", storagedto.PrivateStorageSetting{
		ServerPublicBaseURL: "https://rollback.example", Providers: []storagedto.StorageProvider{rollbackProvider},
	}); err == nil {
		t.Fatal("expected forced storage location failure")
	}
	after, err := storageApp.AdminStorageSettingsView()
	if err != nil {
		t.Fatal(err)
	}
	if after.ServerPublicBaseURL != "https://canvas.example.com" {
		t.Fatalf("settings not rolled back: %q", after.ServerPublicBaseURL)
	}
	if len(after.Providers) != 1 || after.Providers[0].Bucket != "media" || !after.Providers[0].HasSecretAccessKey {
		t.Fatalf("providers not rolled back: %#v", after.Providers)
	}
}

func TestSettingsChannelSaveIntegrationAndHTTPBinding(t *testing.T) {
	db := database.OpenTestDB(t)
	channelsApp := channelsapp.New(db, channelsapp.Deps{})
	settingsApp := settingsapp.New(db, settingsapp.Deps{
		Channels: channelsapp.SettingsChannelAdapter{},
	})
	_ = channelsApp
	endpoints := bindConfigurationHTTP(settingsApp, nil)
	body := `{"private":{"channels":[{"id":"c1","name":"渠道","baseUrl":"https://api.example","apiKey":"secret","models":["m1"],"enabled":true,"timeout":600}]}}`
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/admin/settings/channels", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	endpoints.AdminSaveChannelSettings(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("admin save channel status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	var envelope struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Data struct {
			Private struct {
				Channels []struct {
					ID     string   `json:"id"`
					APIKey string   `json:"apiKey"`
					Models []string `json:"models"`
				} `json:"channels"`
			} `json:"private"`
		} `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.Code != 0 || len(envelope.Data.Private.Channels) != 1 {
		t.Fatalf("response = %s", recorder.Body.String())
	}
	saved := envelope.Data.Private.Channels[0]
	if saved.APIKey != "" {
		t.Fatalf("apiKey must be hidden in response: %#v", saved)
	}
	row, found, err := channelsrepository.NewStore(db).GetModelChannel("c1")
	if err != nil || !found {
		t.Fatalf("model channel missing: %#v err=%v", row, err)
	}
	if row.APIKey != "secret" || row.Name != "渠道" || row.APIFormat != channelssvc.ChannelAPIFormatOpenAI {
		t.Fatalf("stored channel = %#v", row)
	}
	// 留空 API Key 再保存必须沿用旧值。
	body2 := `{"private":{"channels":[{"id":"c1","name":"改名","baseUrl":"https://api.example","apiKey":"","models":["form-model"],"enabled":true,"timeout":600}]}}`
	recorder2 := httptest.NewRecorder()
	endpoints.AdminSaveChannelSettings(recorder2, httptest.NewRequest(http.MethodPost, "/api/admin/settings/channels", strings.NewReader(body2)))
	if recorder2.Code != http.StatusOK {
		t.Fatalf("second save status=%d body=%s", recorder2.Code, recorder2.Body.String())
	}
	row, _, _ = channelsrepository.NewStore(db).GetModelChannel("c1")
	if row.APIKey != "secret" || row.Name != "改名" {
		t.Fatalf("channel after second save = %#v", row)
	}
	if len(row.Models) != 0 {
		t.Fatalf("form models must not overwrite channel_models inventory: %#v", row.Models)
	}
	var settingsRow settingsdto.Setting
	if err := db.Where("key = ?", settingsdto.SettingKeyPrivate).First(&settingsRow).Error; err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(settingsRow.Value), `"channels"`) {
		t.Fatalf("settings private row must strip channels: %s", settingsRow.Value)
	}
	// 启用渠道模型后，公开设置从新渠道投影。
	if err := channelsrepository.NewStore(db).SaveChannelModelWithPriceTiers(&channelsdto.ChannelModel{
		ChannelID: "c1", ModelKey: "m1", ProviderModelKey: "m1", DisplayName: "M1",
		Capability: "audio", Protocol: "openai-audio", Enabled: true, PriceConfigured: true,
		PriceCurrency: "credits", BillingMode: "fixed_request",
		PriceTiers: []channelsdto.ChannelModelPriceTier{{ID: "t1", SelectorKey: "{}", BillingMode: "fixed_request", UnitPriceMicrocredits: 1000, Enabled: true, PriceConfigured: true}},
	}); err != nil {
		t.Fatal(err)
	}
	public, err := settingsApp.PublicSettings()
	if err != nil {
		t.Fatal(err)
	}
	if len(public.ModelChannel.Channels) != 1 || public.ModelChannel.Channels[0].ID != "c1" {
		t.Fatalf("public channels = %#v", public.ModelChannel.Channels)
	}
	// 渠道模型启用前校验仍通过 channels 应用公开路径生效。
	if _, err := channelsApp.AdminSetChannelModelEnabled(channelsapp.Actor{ID: "admin", Role: "admin"}, "missing", true); err == nil {
		t.Fatal("missing channel model must fail")
	}
}
