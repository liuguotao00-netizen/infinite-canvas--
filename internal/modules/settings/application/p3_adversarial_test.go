package application

import (
	"encoding/json"
	"strings"
	"testing"

	settingsdto "mfncanvas/internal/modules/settings/dto"
	settingsrepository "mfncanvas/internal/modules/settings/repository"
	settingsservice "mfncanvas/internal/modules/settings/service"
	"mfncanvas/internal/platform/audit"
	"mfncanvas/internal/platform/secret"
)

func TestP3_BB1_PublicSettingsNeverLeaksChannels(t *testing.T) {
	svc, _ := newTestSettingsService(t, Deps{})
	public, err := svc.PublicSettings()
	if err != nil {
		t.Fatalf("PublicSettings failed: %v", err)
	}
	if public.ModelChannel.Channels == nil || len(public.ModelChannel.Channels) != 0 {
		t.Fatalf("GET /api/settings channels must be empty slice [], got %#v", public.ModelChannel.Channels)
	}
	// 即使保存公开设置时传入 channels 载荷，响应也必须固定为空切片。
	saved, err := svc.SaveAdminPublicSettings("admin-bb1", settingsdto.AdminPublicSettingsPayload{
		ModelChannel: settingsdto.PublicModelChannelSetting{
			Channels: []settingsdto.PublicModelChannelInfo{
				{ID: "leak-ch", Name: "secret-ch", BaseURL: "https://internal.vendor", Enabled: true, Models: []string{"m1"}},
			},
			SystemPrompt: "keep-prompt",
		},
	})
	if err != nil {
		t.Fatalf("SaveAdminPublicSettings failed: %v", err)
	}
	if saved.ModelChannel.Channels == nil || len(saved.ModelChannel.Channels) != 0 {
		t.Fatalf("SaveAdminPublicSettings must return channels=[], got %#v", saved.ModelChannel.Channels)
	}
	if saved.ModelChannel.SystemPrompt != "keep-prompt" {
		t.Fatalf("system prompt lost: %q", saved.ModelChannel.SystemPrompt)
	}
}

func TestP3_BB4_SmsSecretsEncryptedAtRestAndDecryptedOnRead(t *testing.T) {
	svc, db := newTestSettingsService(t, Deps{})
	const (
		aliyunPlain  = "ali-super-secret-2026"
		tencentPlain = "tc-super-secret-2026"
	)
	if _, err := svc.SaveAdminSmsSettings("admin-bb4", settingsdto.AdminSmsSettingsPayload{
		Enabled: true,
		Sms: settingsdto.SmsAuthSetting{
			Provider: "aliyun",
			Aliyun:   settingsdto.SmsVendorSetting{AccessKeyID: "ali-ak", AccessKeySecret: aliyunPlain},
			Tencent:  settingsdto.SmsVendorSetting{AccessKeyID: "tc-ak", AccessKeySecret: tencentPlain, SDKAppID: "1400001"},
		},
	}); err != nil {
		t.Fatalf("SaveAdminSmsSettings failed: %v", err)
	}

	// 数据库原文必须是 enc:v1: 密文，严禁明文落库。
	rawStored, err := settingsrepository.GetSettings(db)
	if err != nil {
		t.Fatalf("GetSettings failed: %v", err)
	}
	aliCipher := rawStored.Private.Auth.Sms.Aliyun.AccessKeySecret
	tcCipher := rawStored.Private.Auth.Sms.Tencent.AccessKeySecret
	if !strings.HasPrefix(aliCipher, secret.CipherPrefix) || strings.Contains(aliCipher, aliyunPlain) {
		t.Fatalf("aliyun secret not encrypted at rest: %q", aliCipher)
	}
	if !strings.HasPrefix(tcCipher, secret.CipherPrefix) || strings.Contains(tcCipher, tencentPlain) {
		t.Fatalf("tencent secret not encrypted at rest: %q", tcCipher)
	}

	// 留空保存时必须保留既有密文，不丢失也不重复加密。
	if _, err := svc.SaveAdminSmsSettings("admin-bb4", settingsdto.AdminSmsSettingsPayload{
		Enabled: true,
		Sms: settingsdto.SmsAuthSetting{
			Provider: "tencent",
			Aliyun:   settingsdto.SmsVendorSetting{AccessKeyID: "ali-ak", AccessKeySecret: ""},
			Tencent:  settingsdto.SmsVendorSetting{AccessKeyID: "tc-ak", AccessKeySecret: "", SDKAppID: "1400001"},
		},
	}); err != nil {
		t.Fatalf("second SaveAdminSmsSettings failed: %v", err)
	}
	rawAfter, err := settingsrepository.GetSettings(db)
	if err != nil {
		t.Fatalf("GetSettings after keep failed: %v", err)
	}
	if rawAfter.Private.Auth.Sms.Aliyun.AccessKeySecret != aliCipher || rawAfter.Private.Auth.Sms.Tencent.AccessKeySecret != tcCipher {
		t.Fatalf("empty secret update did not preserve ciphertext")
	}

	// 运行时读取（SMSConfig 与 ReadAuthSettings）必须解密还原明文。
	smsCfg, err := settingsservice.SMSConfig(db)
	if err != nil {
		t.Fatalf("SMSConfig failed: %v", err)
	}
	if smsCfg.Aliyun.AccessKeySecret != aliyunPlain || smsCfg.Tencent.AccessKeySecret != tencentPlain {
		t.Fatalf("SMSConfig decrypted mismatch: aliyun=%q tencent=%q", smsCfg.Aliyun.AccessKeySecret, smsCfg.Tencent.AccessKeySecret)
	}
	authCfg, err := settingsservice.ReadAuthSettings(db)
	if err != nil {
		t.Fatalf("ReadAuthSettings failed: %v", err)
	}
	if authCfg.Sms.Aliyun.AccessKeySecret != aliyunPlain || authCfg.Sms.Tencent.AccessKeySecret != tencentPlain {
		t.Fatalf("ReadAuthSettings decrypted mismatch: aliyun=%q tencent=%q", authCfg.Sms.Aliyun.AccessKeySecret, authCfg.Sms.Tencent.AccessKeySecret)
	}
}

func TestP3_MB3_BasicPayloadOmitsReadonlySmsAndAuditUsesRealSubdomainTargetID(t *testing.T) {
	svc, db := newTestSettingsService(t, Deps{})
	basic, err := svc.AdminBasicSettings()
	if err != nil {
		t.Fatalf("AdminBasicSettings failed: %v", err)
	}
	encoded, err := json.Marshal(basic)
	if err != nil {
		t.Fatalf("marshal basic: %v", err)
	}
	if strings.Contains(string(encoded), `"sms"`) {
		t.Fatalf("AdminBasicSettingsPayload must not contain readonly auth.sms.enabled: %s", string(encoded))
	}

	// 校验各子域保存后审计 target_id 为真实子域而非统一硬编码 "private"。
	enabled := true
	if _, err := svc.SaveAdminSiteSettings("admin-target", settingsdto.PublicSiteSetting{}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SaveAdminPublicSettings("admin-target", settingsdto.AdminPublicSettingsPayload{}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SaveAdminBasicSettings("admin-target", settingsdto.AdminBasicSettingsPayload{
		APILog: settingsdto.APILogSetting{Cleanup: settingsdto.APICallLogCleanupSetting{Enabled: &enabled, Cron: "0 3 * * *", RetentionDays: 7}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SaveAdminSmsSettings("admin-target", settingsdto.AdminSmsSettingsPayload{Enabled: true, Sms: settingsdto.SmsAuthSetting{Provider: "aliyun"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SaveAdminPaymentSettings("admin-target", settingsdto.PrivatePaymentSetting{DefaultCurrency: "CNY"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SaveAdminRuntimePolicy("admin-target", settingsdto.RuntimePolicySetting{}); err != nil {
		t.Fatal(err)
	}

	wantTargets := map[string]string{
		"settings.site.update":           "site",
		"settings.public.update":         "public",
		"settings.basic.update":          "basic",
		"settings.sms.update":            "sms",
		"settings.payment.update":        "payment",
		"settings.runtime_policy.update": "runtime_policy",
	}
	for action, wantTarget := range wantTargets {
		var ev audit.AdminAuditEvent
		if err := db.Where("actor_user_id = ? AND action = ?", "admin-target", action).First(&ev).Error; err != nil {
			t.Fatalf("audit for %s missing: %v", action, err)
		}
		if ev.TargetID != wantTarget {
			t.Fatalf("action %s target_id = %q, want %q", action, ev.TargetID, wantTarget)
		}
	}
}
