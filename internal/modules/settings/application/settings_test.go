package application

import (
	"testing"

	"gorm.io/gorm"

	settingsdto "mfncanvas/internal/modules/settings/dto"
	settingsrepository "mfncanvas/internal/modules/settings/repository"
	settingsservice "mfncanvas/internal/modules/settings/service"
	"mfncanvas/internal/platform/database"
)

type fakeChannelPort struct {
	channels    []settingsdto.ChannelConfig
	saveErr     error
	statsCalled bool
}

func (f *fakeChannelPort) NormalizeChannels(channels []settingsdto.ChannelConfig) []settingsdto.ChannelConfig {
	out := make([]settingsdto.ChannelConfig, len(channels))
	copy(out, channels)
	for i := range out {
		if out[i].Timeout <= 0 {
			out[i].Timeout = 600
		}
		if out[i].Models == nil {
			out[i].Models = []string{}
		}
	}
	return out
}

func (f *fakeChannelPort) ListChannels(tx *gorm.DB) ([]settingsdto.ChannelConfig, error) {
	out := make([]settingsdto.ChannelConfig, len(f.channels))
	copy(out, f.channels)
	return out, nil
}

func (f *fakeChannelPort) HydrateChannels(tx *gorm.DB, channels []settingsdto.ChannelConfig) ([]settingsdto.ChannelConfig, error) {
	out := make([]settingsdto.ChannelConfig, len(channels))
	copy(out, channels)
	return out, nil
}

func (f *fakeChannelPort) AttachInventoryStats(tx *gorm.DB, channels []settingsdto.ChannelConfig) error {
	f.statsCalled = true
	for i := range channels {
		channels[i].InventoryModelCount = len(channels[i].Models)
		channels[i].EnabledModelCount = len(channels[i].Models)
	}
	return nil
}

func (f *fakeChannelPort) SaveChannels(tx *gorm.DB, channels []settingsdto.ChannelConfig) error {
	if f.saveErr != nil {
		return f.saveErr
	}
	f.channels = make([]settingsdto.ChannelConfig, len(channels))
	copy(f.channels, channels)
	return nil
}

func newTestSettingsService(t *testing.T, deps Deps) (Service, *gorm.DB) {
	t.Helper()
	db := database.OpenTestDB(t)
	return New(db, deps), db
}

func TestPublicAndAdminSettingsLifecycle(t *testing.T) {
	port := &fakeChannelPort{channels: []settingsdto.ChannelConfig{
		{
			ID: "c1", Name: "主渠道", BaseURL: "https://api.example", Enabled: true,
			Models: []string{"m-text", "m-image"}, ModelCapabilities: map[string]string{"m-text": "text", "m-image": "image"},
			APIKey: "secret-key", UploadAPIKey: "upload-secret", Timeout: 600,
		},
	}}
	svc, db := newTestSettingsService(t, Deps{Channels: port})

	public, err := svc.PublicSettings()
	if err != nil {
		t.Fatal(err)
	}
	if len(public.ModelChannel.Channels) != 1 || public.ModelChannel.Channels[0].ID != "c1" {
		t.Fatalf("public channels = %#v", public.ModelChannel.Channels)
	}
	if public.ModelChannel.SystemPrompt != "" || public.ModelChannel.SystemPrompts.Image != "" {
		t.Fatalf("public prompts = %#v", public.ModelChannel)
	}
	if !public.Features.CreditsEnabled || public.Features.FrontendModelsEnabled || public.Features.PluginCenterEnabled || !public.Features.SystemPluginsVisibleToUsers {
		t.Fatalf("default features = %#v", public.Features)
	}
	if len(public.Site.HomeBanners) != 2 {
		t.Fatalf("default home banners = %#v", public.Site.HomeBanners)
	}

	admin, err := svc.AdminSettings()
	if err != nil {
		t.Fatal(err)
	}
	if len(admin.Private.Channels) != 1 || admin.Private.Channels[0].APIKey != "" || admin.Private.Channels[0].UploadAPIKey != "" {
		t.Fatalf("admin channels must hide secrets: %#v", admin.Private.Channels)
	}
	if admin.Private.Channels[0].InventoryModelCount != 2 || !port.statsCalled {
		t.Fatalf("inventory stats missing: %#v", admin.Private.Channels[0])
	}

	// 站点设置只更新传入字段。
	savedSite, err := svc.SaveAdminSiteSettings(settingsdto.PublicSiteSetting{HomeBanners: []settingsdto.SiteHomeBanner{{ImageURL: " https://img.example/a.png ", Alt: " A ", Enabled: true}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(savedSite.HomeBanners) != 1 || savedSite.HomeBanners[0].ImageURL != "https://img.example/a.png" {
		t.Fatalf("saved site = %#v", savedSite)
	}

	// 公开配置只更新系统提示词等字段，保持认证与站点不变。
	publicInput := settingsdto.PublicSetting{
		ModelChannel: settingsdto.PublicModelChannelSetting{SystemPrompts: settingsdto.SystemPromptSetting{Image: "统一生图前缀"}},
	}
	savedPublic, err := svc.SaveAdminPublicSettings(publicInput)
	if err != nil {
		t.Fatal(err)
	}
	if savedPublic.ModelChannel.SystemPrompts.Image != "统一生图前缀" || len(savedPublic.Site.HomeBanners) != 1 {
		t.Fatalf("saved public = %#v", savedPublic)
	}

	// 短信配置：留空密钥保留旧值，响应清空密钥。
	if _, err := svc.SaveAdminSmsSettings(true, settingsdto.SmsAuthSetting{
		Provider: "aliyun", Aliyun: settingsdto.SmsVendorSetting{AccessKeyID: "ak", AccessKeySecret: "top-secret"},
	}); err != nil {
		t.Fatal(err)
	}
	view, err := svc.SaveAdminSmsSettings(true, settingsdto.SmsAuthSetting{
		Provider: "aliyun", Aliyun: settingsdto.SmsVendorSetting{AccessKeyID: "ak", AccessKeySecret: ""},
	})
	if err != nil {
		t.Fatal(err)
	}
	if view.Private.Auth.Sms.Aliyun.AccessKeySecret != "" {
		t.Fatal("sms secret must not be returned")
	}
	authSettings, err := settingsservice.ReadAuthSettings(db)
	if err != nil {
		t.Fatal(err)
	}
	if authSettings.Sms.Aliyun.AccessKeySecret != "top-secret" || !authSettings.SmsEnabled {
		t.Fatalf("sms secret was not preserved: %#v", authSettings)
	}

	// 支付设置：非法汇率拒绝，合法汇率归一化。
	if _, err := svc.SaveAdminPaymentSettings(AdminPaymentSettingsInput{Private: AdminPaymentPrivateSettingsInput{Payment: settingsdto.PrivatePaymentSetting{UsdCnyRate: "bad"}}}); err == nil {
		t.Fatal("invalid usd/cny rate must fail")
	}
	if _, err := svc.SaveAdminPaymentSettings(AdminPaymentSettingsInput{Private: AdminPaymentPrivateSettingsInput{Payment: settingsdto.PrivatePaymentSetting{
		DefaultCurrency: "usd", UsdCnyRate: "7.250000", Membership: settingsdto.MembershipSalesSetting{SalesEnabled: true},
	}}}); err != nil {
		t.Fatal(err)
	}
	settingsRow, err := settingsrepository.GetSettings[settingsdto.ChannelConfig](db)
	if err != nil {
		t.Fatal(err)
	}
	if settingsRow.Private.Payment.DefaultCurrency != "USD" || settingsRow.Private.Payment.UsdCnyRate != "7.25" || !settingsRow.Private.Payment.Membership.SalesEnabled {
		t.Fatalf("payment settings = %#v", settingsRow.Private.Payment)
	}

	// 基础设置：非法 cron 拒绝，合法保存后触发清理调度刷新。
	cleanupRefreshed := false
	svc.deps.RefreshLogCleanup = func() { cleanupRefreshed = true }
	badCron := settingsservice.NormalizeAPILogSetting(settingsdto.APILogSetting{Cleanup: settingsdto.APICallLogCleanupSetting{Cron: "bad", RetentionDays: 7}})
	badInput := AdminBasicSettingsInput{Private: AdminBasicPrivateSettingsInput{APILog: badCron}}
	if _, err := svc.SaveAdminBasicSettings(badInput); err == nil {
		t.Fatal("invalid cleanup cron must fail")
	}
	disabled := false
	allowRegister := false
	basicInput := AdminBasicSettingsInput{
		Public:  AdminBasicPublicSettingsInput{Auth: settingsdto.PublicAuthSetting{AllowRegister: &allowRegister, Legal: settingsdto.PublicLegalSetting{TermsURL: "https://terms.example"}}},
		Private: AdminBasicPrivateSettingsInput{APILog: settingsdto.APILogSetting{Cleanup: settingsdto.APICallLogCleanupSetting{Enabled: &disabled, Cron: "0 4 * * *", RetentionDays: 30}}},
	}
	if _, err := svc.SaveAdminBasicSettings(basicInput); err != nil {
		t.Fatal(err)
	}
	if !cleanupRefreshed {
		t.Fatal("expected cleanup scheduler refresh")
	}
	publicAfter, err := svc.PublicSettings()
	if err != nil {
		t.Fatal(err)
	}
	if publicAfter.Auth.AllowRegister == nil || *publicAfter.Auth.AllowRegister || publicAfter.Auth.Legal.TermsURL != "https://terms.example" {
		t.Fatalf("auth settings = %#v", publicAfter.Auth)
	}
}

func TestRuntimePolicyAndFeatureAvailability(t *testing.T) {
	svc, db := newTestSettingsService(t, Deps{})
	policy, err := svc.RuntimePolicy()
	if err != nil {
		t.Fatal(err)
	}
	if policy.Resource.ResourceUploadMB != 50 || policy.Storage.TransferTimeoutSeconds != 120 {
		t.Fatalf("default runtime policy = %#v", policy)
	}
	clamped, err := svc.SaveAdminRuntimePolicy(settingsdto.RuntimePolicySetting{
		Resource: settingsdto.RuntimeResourcePolicy{ResourceUploadMB: 5000, RecycleBinRetentionDays: 999, AssetCount: -1},
		Storage:  settingsdto.RuntimeStoragePolicy{TransferTimeoutSeconds: 1, ErrorBodyKB: 99999},
	})
	if err != nil {
		t.Fatal(err)
	}
	if clamped.Resource.ResourceUploadMB != 999 || clamped.Resource.RecycleBinRetentionDays != 30 || clamped.Storage.TransferTimeoutSeconds != 10 || clamped.Storage.ErrorBodyKB != 1024 {
		t.Fatalf("clamped policy = %#v", clamped)
	}
	reset, err := svc.ResetAdminRuntimePolicy()
	if err != nil || reset.Resource.ResourceUploadMB != 50 {
		t.Fatalf("reset policy = %#v err=%v", reset, err)
	}

	if _, err := svc.AdminFeatureAvailability(Actor{ID: "u1", Role: "user"}); err == nil {
		t.Fatal("non-admin must be rejected")
	}
	admin := Actor{ID: "admin-1", Role: "admin"}
	features, err := svc.AdminFeatureAvailability(admin)
	if err != nil || !features.CreditsEnabled {
		t.Fatalf("features = %#v err=%v", features, err)
	}
	updated, err := svc.UpdateFeatureAvailability(admin, settingsservice.FeatureAvailability{CreditsEnabled: false})
	if err != nil || updated.CreditsEnabled {
		t.Fatalf("updated features = %#v err=%v", updated, err)
	}
	enabled, err := svc.FeatureEnabled("credits")
	if err != nil || enabled {
		t.Fatalf("feature enabled = %v err=%v", enabled, err)
	}
	if _, err := svc.FeatureEnabled("customChannels"); err == nil {
		t.Fatal("removed customChannels feature must be rejected")
	}
	if _, err := svc.FeatureEnabled("unknown"); err == nil {
		t.Fatal("unknown feature must fail")
	}
	var auditCount int64
	if err := db.Table("admin_audit_events").Where("action = ?", "feature_availability.update").Count(&auditCount).Error; err != nil {
		t.Fatal(err)
	}
	if auditCount != 1 {
		t.Fatalf("audit count = %d", auditCount)
	}
}

func TestSaveAdminChannelSettingsAndSettingsSave(t *testing.T) {
	port := &fakeChannelPort{channels: []settingsdto.ChannelConfig{
		{ID: "c1", Name: "旧渠道", BaseURL: "https://api.example", APIKey: "old-key", UploadAPIKey: "old-upload", Enabled: true, Models: []string{"m1"}, Timeout: 600},
	}}
	svc, _ := newTestSettingsService(t, Deps{Channels: port})
	view, err := svc.SaveAdminChannelSettings(AdminChannelSettingsInput{Private: AdminChannelPrivateSettingsInput{Channels: []settingsdto.ChannelConfig{
		{ID: "c1", Name: "新名字", BaseURL: "https://api.example", APIKey: "", UploadAPIKey: "", Enabled: true, Models: []string{"form-model"}},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(port.channels) != 1 || port.channels[0].APIKey != "old-key" || port.channels[0].UploadAPIKey != "old-upload" {
		t.Fatalf("private keys were not preserved: %#v", port.channels)
	}
	if len(port.channels[0].Models) != 0 {
		t.Fatalf("form models must not overwrite inventory: %#v", port.channels[0].Models)
	}
	if len(view.Private.Channels) != 1 || view.Private.Channels[0].APIKey != "" {
		t.Fatalf("view channels = %#v", view.Private.Channels)
	}
	// 缺少端口时保存渠道直接报错。
	noPortSvc, _ := newTestSettingsService(t, Deps{})
	if _, err := noPortSvc.SaveAdminChannelSettings(AdminChannelSettingsInput{}); err == nil {
		t.Fatal("missing channel port must fail")
	}
}
