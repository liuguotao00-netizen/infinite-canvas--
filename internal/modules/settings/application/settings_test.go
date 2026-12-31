package application

import (
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/secret"
	"mfncanvas/internal/testutil/testdb"
	"strings"
	"testing"

	"gorm.io/gorm"

	settingsdto "mfncanvas/internal/modules/settings/dto"
	settingsrepository "mfncanvas/internal/modules/settings/repository"
	settingsservice "mfncanvas/internal/modules/settings/service"
)

func newTestSettingsService(t *testing.T, deps Deps) (Service, *gorm.DB) {
	t.Helper()
	if strings.TrimSpace(config.Cfg.DataEncryptKey) == "" {
		oldKey := config.Cfg.DataEncryptKey
		config.Cfg.DataEncryptKey = "test-settings-encrypt-key-32bytes!"
		t.Cleanup(func() { config.Cfg.DataEncryptKey = oldKey })
	}
	db := testdb.OpenTestDB(t)
	return New(db, deps), db
}

func TestPublicAndAdminSettingsLifecycle(t *testing.T) {
	svc, db := newTestSettingsService(t, Deps{})
	const adminActor = "admin-1"

	public, err := svc.PublicSettings()
	if err != nil {
		t.Fatal(err)
	}
	// B-B1: 匿名/公开 GET /api/settings 永远返回空 channels 切片，不泄露系统渠道信息。
	if public.ModelChannel.Channels == nil || len(public.ModelChannel.Channels) != 0 {
		t.Fatalf("public channels must be empty slice, got %#v", public.ModelChannel.Channels)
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

	// 站点设置只更新传入字段。
	savedSite, err := svc.SaveAdminSiteSettings(adminActor, settingsdto.PublicSiteSetting{HomeBanners: []settingsdto.SiteHomeBanner{{ImageURL: " https://img.example/a.png ", Alt: " A ", Enabled: true}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(savedSite.HomeBanners) != 1 || savedSite.HomeBanners[0].ImageURL != "https://img.example/a.png" {
		t.Fatalf("saved site = %#v", savedSite)
	}

	// 公开配置只更新系统提示词等字段，保持认证与站点不变，且 GET /admin/settings/public 对称回读。
	publicInput := settingsdto.AdminPublicSettingsPayload{
		ModelChannel: settingsdto.PublicModelChannelSetting{SystemPrompts: settingsdto.SystemPromptSetting{Image: "统一生图前缀"}},
	}
	savedPublic, err := svc.SaveAdminPublicSettings(adminActor, publicInput)
	if err != nil {
		t.Fatal(err)
	}
	if savedPublic.ModelChannel.SystemPrompts.Image != "统一生图前缀" || len(savedPublic.Site.HomeBanners) != 1 || !savedPublic.Features.CreditsEnabled {
		t.Fatalf("saved public = %#v", savedPublic)
	}
	readPublic, err := svc.AdminPublicSettings()
	if err != nil {
		t.Fatal(err)
	}
	if readPublic.ModelChannel.SystemPrompts.Image != "统一生图前缀" || len(readPublic.Site.HomeBanners) != 1 || !readPublic.Features.CreditsEnabled {
		t.Fatalf("admin public readback = %#v", readPublic)
	}

	// 短信配置：留空密钥保留旧值，保存与只读 GET 均返回脱敏最小 DTO（含 hasAccessKeySecret 标记与腾讯云 Region 透传）。
	if _, err := svc.SaveAdminSmsSettings(adminActor, settingsdto.AdminSmsSettingsPayload{
		Enabled: true,
		Sms: settingsdto.SmsAuthSetting{
			Provider: "aliyun",
			Aliyun:   settingsdto.SmsVendorSetting{AccessKeyID: "ak", AccessKeySecret: "top-secret"},
			Tencent:  settingsdto.SmsVendorSetting{AccessKeyID: "tc-ak", AccessKeySecret: "", HasAccessKeySecret: true, Region: "ap-beijing", SDKAppID: "1400000001"},
		},
	}); err != nil {
		t.Fatal(err)
	}
	smsSaved, err := svc.SaveAdminSmsSettings(adminActor, settingsdto.AdminSmsSettingsPayload{
		Enabled: true,
		Sms: settingsdto.SmsAuthSetting{
			Provider: "aliyun",
			Aliyun:   settingsdto.SmsVendorSetting{AccessKeyID: "ak", AccessKeySecret: ""},
			Tencent:  settingsdto.SmsVendorSetting{AccessKeyID: "tc-ak", AccessKeySecret: "", Region: "ap-beijing", SDKAppID: "1400000001"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !smsSaved.Enabled || smsSaved.Sms.Aliyun.AccessKeySecret != "" || !smsSaved.Sms.Aliyun.HasAccessKeySecret {
		t.Fatalf("sms response must redact aliyun secret and set hasAccessKeySecret=true: %#v", smsSaved)
	}
	if smsSaved.Sms.Tencent.HasAccessKeySecret || smsSaved.Sms.Tencent.Region != "ap-beijing" {
		t.Fatalf("tencent must have hasAccessKeySecret=false and preserve region=ap-beijing: %#v", smsSaved.Sms.Tencent)
	}
	smsRead, err := svc.AdminSmsSettings()
	if err != nil {
		t.Fatal(err)
	}
	if !smsRead.Enabled || smsRead.Sms.Provider != "aliyun" || smsRead.Sms.Aliyun.AccessKeyID != "ak" || smsRead.Sms.Aliyun.AccessKeySecret != "" || !smsRead.Sms.Aliyun.HasAccessKeySecret {
		t.Fatalf("sms readback must be minimal and redacted with hasAccessKeySecret=true: %#v", smsRead)
	}
	if smsRead.Sms.Tencent.HasAccessKeySecret || smsRead.Sms.Tencent.Region != "ap-beijing" {
		t.Fatalf("sms readback must keep tencent region and false secret flag: %#v", smsRead.Sms.Tencent)
	}
	// 验证数据库落库的是密文而非明文。
	rawStored, err := settingsrepository.GetSettings(db)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(rawStored.Private.Auth.Sms.Aliyun.AccessKeySecret, secret.CipherPrefix) {
		t.Fatalf("aliyun sms secret must be stored encrypted, got %q", rawStored.Private.Auth.Sms.Aliyun.AccessKeySecret)
	}
	authSettings, err := settingsservice.ReadAuthSettings(db)
	if err != nil {
		t.Fatal(err)
	}
	if authSettings.Sms.Aliyun.AccessKeySecret != "top-secret" || !authSettings.SmsEnabled || authSettings.Sms.Tencent.Region != "ap-beijing" {
		t.Fatalf("sms secret/region was not preserved: %#v", authSettings)
	}

	// 支付设置：非法汇率拒绝，合法汇率归一化且 GET /admin/settings/payment 对称回读。
	if _, err := svc.SaveAdminPaymentSettings(adminActor, settingsdto.PrivatePaymentSetting{UsdCnyRate: "bad"}); err == nil {
		t.Fatal("invalid usd/cny rate must fail")
	}
	paymentSaved, err := svc.SaveAdminPaymentSettings(adminActor, settingsdto.PrivatePaymentSetting{
		DefaultCurrency: "usd", UsdCnyRate: "7.250000", Membership: settingsdto.MembershipSalesSetting{SalesEnabled: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if paymentSaved.DefaultCurrency != "USD" || paymentSaved.UsdCnyRate != "7.25" || !paymentSaved.Membership.SalesEnabled {
		t.Fatalf("payment response = %#v", paymentSaved)
	}
	paymentRead, err := svc.AdminPaymentSettings()
	if err != nil {
		t.Fatal(err)
	}
	if paymentRead.DefaultCurrency != "USD" || paymentRead.UsdCnyRate != "7.25" || !paymentRead.Membership.SalesEnabled {
		t.Fatalf("payment readback = %#v", paymentRead)
	}
	settingsRow, err := settingsrepository.GetSettings(db)
	if err != nil {
		t.Fatal(err)
	}
	if settingsRow.Private.Payment.DefaultCurrency != "USD" || settingsRow.Private.Payment.UsdCnyRate != "7.25" || !settingsRow.Private.Payment.Membership.SalesEnabled {
		t.Fatalf("payment settings = %#v", settingsRow.Private.Payment)
	}

	// 基础设置：非法 cron 拒绝，合法保存后触发清理调度刷新，且 GET /admin/settings/basic 对称回读。
	cleanupRefreshed := false
	svc.deps.RefreshLogCleanup = func() { cleanupRefreshed = true }
	badCron := settingsservice.NormalizeAPILogSetting(settingsdto.APILogSetting{Cleanup: settingsdto.APICallLogCleanupSetting{Cron: "bad", RetentionDays: 7}})
	badInput := settingsdto.AdminBasicSettingsPayload{APILog: badCron}
	if _, err := svc.SaveAdminBasicSettings(adminActor, badInput); err == nil {
		t.Fatal("invalid cleanup cron must fail")
	}
	disabled := false
	allowRegister := false
	basicInput := settingsdto.AdminBasicSettingsPayload{
		Auth:   settingsdto.AdminBasicAuthSetting{AllowRegister: &allowRegister, Legal: settingsdto.PublicLegalSetting{TermsURL: "https://terms.example"}},
		APILog: settingsdto.APILogSetting{Cleanup: settingsdto.APICallLogCleanupSetting{Enabled: &disabled, Cron: "0 4 * * *", RetentionDays: 30}},
	}
	basicSaved, err := svc.SaveAdminBasicSettings(adminActor, basicInput)
	if err != nil {
		t.Fatal(err)
	}
	if basicSaved.Auth.AllowRegister == nil || *basicSaved.Auth.AllowRegister || basicSaved.Auth.Legal.TermsURL != "https://terms.example" || basicSaved.APILog.Cleanup.RetentionDays != 30 {
		t.Fatalf("basic response = %#v", basicSaved)
	}
	basicRead, err := svc.AdminBasicSettings()
	if err != nil {
		t.Fatal(err)
	}
	if basicRead.Auth.AllowRegister == nil || *basicRead.Auth.AllowRegister || basicRead.Auth.Legal.TermsURL != "https://terms.example" || basicRead.APILog.Cleanup.RetentionDays != 30 {
		t.Fatalf("basic readback = %#v", basicRead)
	}
	authAfterBasic, err := settingsservice.ReadAuthSettings(db)
	if err != nil || !authAfterBasic.SmsEnabled || authAfterBasic.Sms.Aliyun.AccessKeySecret != "top-secret" {
		t.Fatalf("basic save must not clobber sms enabled/secrets: %#v err=%v", authAfterBasic, err)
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
	const adminActor = "admin-1"
	policy, err := svc.RuntimePolicy()
	if err != nil {
		t.Fatal(err)
	}
	if policy.Resource.ResourceUploadMB != 50 || policy.Storage.TransferTimeoutSeconds != 120 {
		t.Fatalf("default runtime policy = %#v", policy)
	}
	clamped, err := svc.SaveAdminRuntimePolicy(adminActor, settingsdto.RuntimePolicySetting{
		Resource: settingsdto.RuntimeResourcePolicy{ResourceUploadMB: 5000, RecycleBinRetentionDays: 999, AssetCount: -1},
		Storage:  settingsdto.RuntimeStoragePolicy{TransferTimeoutSeconds: 1, ErrorBodyKB: 99999},
	})
	if err != nil {
		t.Fatal(err)
	}
	if clamped.Resource.ResourceUploadMB != 999 || clamped.Resource.RecycleBinRetentionDays != 30 || clamped.Storage.TransferTimeoutSeconds != 10 || clamped.Storage.ErrorBodyKB != 1024 {
		t.Fatalf("clamped policy = %#v", clamped)
	}
	reset, err := svc.ResetAdminRuntimePolicy(adminActor)
	if err != nil || reset.Resource.ResourceUploadMB != 50 {
		t.Fatalf("reset policy = %#v err=%v", reset, err)
	}

	if _, err := svc.AdminFeatureAvailability(Actor{ID: "u1", Role: "user"}); err == nil {
		t.Fatal("non-admin must be rejected")
	}
	admin := Actor{ID: adminActor, Role: "admin"}
	features, err := svc.AdminFeatureAvailability(admin)
	if err != nil || !features.CreditsEnabled || features.LocalBridgeEnabled {
		t.Fatalf("features = %#v err=%v", features, err)
	}
	updated, err := svc.UpdateFeatureAvailability(admin, settingsservice.FeatureAvailability{CreditsEnabled: false, LocalBridgeEnabled: true})
	if err != nil || updated.CreditsEnabled || !updated.LocalBridgeEnabled {
		t.Fatalf("updated features = %#v err=%v", updated, err)
	}
	enabled, err := svc.FeatureEnabled("credits")
	if err != nil || enabled {
		t.Fatalf("feature enabled = %v err=%v", enabled, err)
	}
	bridgeEnabled, err := svc.FeatureEnabled("localBridge")
	if err != nil || !bridgeEnabled {
		t.Fatalf("localBridge feature enabled = %v err=%v", bridgeEnabled, err)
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
