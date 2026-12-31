package bootstrap

import (
	"mfncanvas/internal/testutil/testdb"
	"strings"
	"testing"
	"time"

	channelsapp "mfncanvas/internal/modules/channels/application"
	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsrepository "mfncanvas/internal/modules/channels/repository"
	channelssvc "mfncanvas/internal/modules/channels/service"
	settingsapp "mfncanvas/internal/modules/settings/application"
	storagedto "mfncanvas/internal/modules/storage/dto"
	storagesvc "mfncanvas/internal/modules/storage/service"
	pricevalue "mfncanvas/internal/shared/pricing"
)

func TestStorageSettingsSaveIntegration(t *testing.T) {
	db := testdb.OpenTestDB(t)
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
	if view.Mode != "server_s3" || view.ServerPublicBaseURL != "https://canvas.example.com" {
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

	// storage_locations 写入失败时，storage_settings 与位置快照必须整体回滚（PostgreSQL 触发器）。
	if err := db.Exec(`
		CREATE OR REPLACE FUNCTION test_fail_location_insert_fn() RETURNS trigger AS $$
		BEGIN
			RAISE EXCEPTION 'forced location failure';
		END;
		$$ LANGUAGE plpgsql;
		CREATE TRIGGER test_fail_location_insert BEFORE INSERT ON storage_locations FOR EACH ROW EXECUTE FUNCTION test_fail_location_insert_fn();
	`).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = db.Exec("DROP TRIGGER IF EXISTS test_fail_location_insert ON storage_locations").Error
		_ = db.Exec("DROP FUNCTION IF EXISTS test_fail_location_insert_fn()").Error
	})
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
	db := testdb.OpenTestDB(t)
	channelsApp, err := channelsapp.New(db, channelsapp.Deps{})
	if err != nil {
		t.Fatalf("channelsapp.New: %v", err)
	}
	settingsApp := settingsapp.New(db, settingsapp.Deps{})
	adminActor := channelsapp.Actor{ID: "admin-channel-test", Role: "admin"}
	created, err := channelsApp.AdminCreateChannel(adminActor, channelssvc.AdminChannelCreateInput{
		Name: "渠道", BaseURL: "https://api.example", APIKey: "secret", Timeout: 600,
	})
	if err != nil {
		t.Fatalf("admin create channel: %v", err)
	}
	if created.APIKey != "" || !created.HasAPIKey {
		t.Fatalf("apiKey must be hidden and hasApiKey=true: %#v", created)
	}
	row, found, err := channelsrepository.NewStore(db).GetModelChannel(created.ID)
	if err != nil || !found {
		t.Fatalf("model channel missing: %#v err=%v", row, err)
	}
	if row.APIKey != "secret" || row.Name != "渠道" || row.APIFormat != channelssvc.ChannelAPIFormatOpenAI {
		t.Fatalf("stored channel = %#v", row)
	}
	// 留空 API Key 且未改 baseUrl 时必须沿用旧密钥。
	newName := "改名"
	if _, err := channelsApp.AdminUpdateChannel(adminActor, created.ID, channelssvc.AdminChannelUpdateInput{
		ExpectedUpdatedAt: created.UpdatedAt,
		Name:              &newName,
	}); err != nil {
		t.Fatalf("admin update channel: %v", err)
	}
	row, _, _ = channelsrepository.NewStore(db).GetModelChannel(created.ID)
	if row.APIKey != "secret" || row.Name != "改名" {
		t.Fatalf("channel after second save = %#v", row)
	}
	// 启用渠道模型后，公开设置从新渠道投影。
	if err := channelsrepository.NewStore(db).SaveChannelModelWithPriceTiers(&channelsdto.ChannelModel{
		ChannelID: created.ID, ModelKey: "m1", ProviderModelKey: "m1", DisplayName: "M1",
		Capability: "audio", Protocol: "openai-audio", Enabled: true, PriceConfigured: true,
		PriceCurrency: "credits", BillingMode: "fixed_request",
		PriceTiers: []channelsdto.ChannelModelPriceTier{{ID: "t1", SelectorKey: "{}", BillingMode: "fixed_request", UnitPriceMicrocredits: 1000, Enabled: true, PriceConfigured: true, CostPricing: pricevalue.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 500}}},
	}); err != nil {
		t.Fatal(err)
	}
	// B-B1: 启用渠道模型后，公开设置仍固定返回空 channels，绝不下发任何系统渠道信息。
	public, err := settingsApp.PublicSettings()
	if err != nil {
		t.Fatal(err)
	}
	if public.ModelChannel.Channels == nil || len(public.ModelChannel.Channels) != 0 {
		t.Fatalf("public channels must be empty slice, got %#v", public.ModelChannel.Channels)
	}
	// 渠道模型启用前校验仍通过 channels 应用公开路径生效。
	if _, err := channelsApp.AdminSetChannelModelEnabled(channelsapp.Actor{ID: "admin", Role: "admin"}, "missing", true); err == nil {
		t.Fatal("missing channel model must fail")
	}
}
