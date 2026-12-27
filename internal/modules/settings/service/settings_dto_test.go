package service

import (
	"encoding/json"
	"strings"
	"testing"

	settingsdto "mfncanvas/internal/modules/settings/dto"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/secret"
)

func TestPaymentRateFormatting(t *testing.T) {
	micros, err := ParseUSDCnyRateMicros("7.250000")
	if err != nil || FormatUSDCnyRate(micros) != "7.25" {
		t.Fatalf("micros=%d err=%v", micros, err)
	}
	if FormatUSDCnyRate(0) != "" || FormatUSDCnyRate(7_000_000) != "7" {
		t.Fatal("format edge cases failed")
	}
	for _, bad := range []string{"abc", "0", "-1", "10001", "1.1234567"} {
		if _, err := ParseUSDCnyRateMicros(bad); err == nil {
			t.Fatalf("rate %q should be rejected", bad)
		}
	}
	normalized := NormalizePrivatePaymentSetting(settingsdto.PrivatePaymentSetting{DefaultCurrency: "usd", UsdCnyRate: "7.2"}, nil)
	if normalized.DefaultCurrency != "USD" || normalized.UsdCnyRate != "7.2" {
		t.Fatalf("normalized payment = %#v", normalized)
	}
	fallback := NormalizePrivatePaymentSetting(settingsdto.PrivatePaymentSetting{DefaultCurrency: "EUR"}, nil)
	if fallback.DefaultCurrency != "CNY" {
		t.Fatalf("invalid currency must fallback CNY: %#v", fallback)
	}
}

func TestSettingsNormalizeHelpers(t *testing.T) {
	oldKey := config.Cfg.DataEncryptKey
	config.Cfg.DataEncryptKey = "test-settings-dto-encrypt-key-32b!"
	t.Cleanup(func() { config.Cfg.DataEncryptKey = oldKey })

	encryptedOld, err := secret.EncryptFor(secret.DomainAuthSmsSecret, "sms-old")
	if err != nil {
		t.Fatal(err)
	}
	saved := settingsdto.Settings{Private: settingsdto.PrivateSetting{
		Auth: settingsdto.PrivateAuthSetting{Sms: settingsdto.SmsAuthSetting{Aliyun: settingsdto.SmsVendorSetting{AccessKeySecret: encryptedOld}}},
	}}
	settings := settingsdto.Settings{Private: settingsdto.PrivateSetting{
		Auth: settingsdto.PrivateAuthSetting{Sms: settingsdto.SmsAuthSetting{Aliyun: settingsdto.SmsVendorSetting{AccessKeySecret: ""}}},
	}}
	if err := KeepPrivateSmsSecrets(&settings, saved); err != nil {
		t.Fatal(err)
	}
	if settings.Private.Auth.Sms.Aliyun.AccessKeySecret != encryptedOld {
		t.Fatal("sms secret ciphertext must be kept")
	}
	hidden := HidePrivateSecrets(settingsdto.Settings{Private: settingsdto.PrivateSetting{
		Auth: settingsdto.PrivateAuthSetting{Sms: settingsdto.SmsAuthSetting{Aliyun: settingsdto.SmsVendorSetting{AccessKeySecret: "s"}}},
	}})
	if hidden.Private.Auth.Sms.Aliyun.AccessKeySecret != "" {
		t.Fatalf("secrets not hidden: %#v", hidden.Private)
	}
	public := NormalizePublicProjection(settingsdto.PublicSetting{
		ModelChannel: settingsdto.PublicModelChannelSetting{
			Channels: []settingsdto.PublicModelChannelInfo{
				{ID: "c1", Name: "a", BaseURL: "https://a", Enabled: true, Models: []string{"t1", "i1"}},
			},
		},
	})
	if public.ModelChannel.Channels == nil || len(public.ModelChannel.Channels) != 0 {
		t.Fatalf("public projection must always clear channels, got %#v", public.ModelChannel)
	}
}

func TestHidePrivateSmsSecretsPopulatesHasAccessKeySecretAndPreservesRegion(t *testing.T) {
	// 1. 阿里云已配密钥、腾讯云仅配了空白密钥：脱敏后分别标记 true/false，明文密钥清空，Region 保留。
	raw := settingsdto.Settings{
		Private: settingsdto.PrivateSetting{
			Auth: settingsdto.PrivateAuthSetting{
				Sms: settingsdto.SmsAuthSetting{
					Provider: "tencent",
					Aliyun: settingsdto.SmsVendorSetting{
						AccessKeyID:     "ali-ak",
						AccessKeySecret: "ali-secret",
						Region:          "cn-hangzhou",
					},
					Tencent: settingsdto.SmsVendorSetting{
						AccessKeyID:     "tc-ak",
						AccessKeySecret: "   ",
						Region:          "ap-beijing",
						SDKAppID:        "1400000001",
					},
				},
			},
		},
	}
	hidden := HidePrivateSmsSecrets(raw)
	if hidden.Private.Auth.Sms.Aliyun.AccessKeySecret != "" || !hidden.Private.Auth.Sms.Aliyun.HasAccessKeySecret {
		t.Fatalf("aliyun should have HasAccessKeySecret=true and empty secret: %#v", hidden.Private.Auth.Sms.Aliyun)
	}
	if hidden.Private.Auth.Sms.Tencent.AccessKeySecret != "" || hidden.Private.Auth.Sms.Tencent.HasAccessKeySecret {
		t.Fatalf("tencent blank secret should have HasAccessKeySecret=false and empty secret: %#v", hidden.Private.Auth.Sms.Tencent)
	}
	if hidden.Private.Auth.Sms.Tencent.Region != "ap-beijing" || hidden.Private.Auth.Sms.Aliyun.Region != "cn-hangzhou" {
		t.Fatalf("vendor regions must be preserved: aliyun=%q tencent=%q", hidden.Private.Auth.Sms.Aliyun.Region, hidden.Private.Auth.Sms.Tencent.Region)
	}

	// 2. JSON 序列化必须显式输出 hasAccessKeySecret:false，避免前端缺省误判已配置。
	encoded, err := json.Marshal(hidden.Private.Auth.Sms.Tencent)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(encoded), `"hasAccessKeySecret":false`) {
		t.Fatalf("JSON must explicitly include hasAccessKeySecret:false, got %s", string(encoded))
	}

	// 3. NormalizeSmsAuthSetting 必须清零客户端伪造的 HasAccessKeySecret 并保留 trim 后的 Region。
	normalized := NormalizeSmsAuthSetting(settingsdto.SmsAuthSetting{
		Provider: "tencent",
		Aliyun:   settingsdto.SmsVendorSetting{HasAccessKeySecret: true, Region: " cn-shanghai "},
		Tencent:  settingsdto.SmsVendorSetting{HasAccessKeySecret: true, Region: " ap-guangzhou "},
	})
	if normalized.Aliyun.HasAccessKeySecret || normalized.Tencent.HasAccessKeySecret {
		t.Fatalf("normalize must clear client-supplied HasAccessKeySecret: %#v", normalized)
	}
	if normalized.Aliyun.Region != "cn-shanghai" || normalized.Tencent.Region != "ap-guangzhou" {
		t.Fatalf("normalize must preserve trimmed regions: aliyun=%q tencent=%q", normalized.Aliyun.Region, normalized.Tencent.Region)
	}
}
