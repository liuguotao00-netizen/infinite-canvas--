package service

import (
	"testing"

	settingsdto "mfncanvas/internal/modules/settings/dto"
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
	saved := settingsdto.Settings[settingsdto.ChannelConfig]{Private: settingsdto.PrivateSetting[settingsdto.ChannelConfig]{
		Channels: []settingsdto.ChannelConfig{
			{ID: "c1", Name: "渠道", BaseURL: "https://api.example", APIKey: "k1", UploadAPIKey: "u1"},
			{Name: "按名匹配", BaseURL: "https://b.example", APIKey: "k2"},
		},
		Auth: settingsdto.PrivateAuthSetting{Sms: settingsdto.SmsAuthSetting{Aliyun: settingsdto.SmsVendorSetting{AccessKeySecret: "sms-old"}}},
	}}
	channels := []settingsdto.ChannelConfig{
		{ID: "c1", APIKey: "", UploadAPIKey: ""},
		{Name: "按名匹配", BaseURL: "https://b.example", APIKey: ""},
	}
	KeepPrivateAPIKeys(channels, saved.Private.Channels)
	if channels[0].APIKey != "k1" || channels[0].UploadAPIKey != "u1" || channels[1].APIKey != "k2" {
		t.Fatalf("private api keys not kept: %#v", channels)
	}
	settings := settingsdto.Settings[settingsdto.ChannelConfig]{Private: settingsdto.PrivateSetting[settingsdto.ChannelConfig]{
		Auth: settingsdto.PrivateAuthSetting{Sms: settingsdto.SmsAuthSetting{Aliyun: settingsdto.SmsVendorSetting{AccessKeySecret: ""}}},
	}}
	KeepPrivateSmsSecrets(&settings, saved)
	if settings.Private.Auth.Sms.Aliyun.AccessKeySecret != "sms-old" {
		t.Fatal("sms secret must be kept")
	}
	hidden := HidePrivateSecrets(settingsdto.Settings[settingsdto.ChannelConfig]{Private: settingsdto.PrivateSetting[settingsdto.ChannelConfig]{
		Channels: []settingsdto.ChannelConfig{{ID: "c1", APIKey: "k", UploadAPIKey: "u"}},
		Auth:     settingsdto.PrivateAuthSetting{Sms: settingsdto.SmsAuthSetting{Aliyun: settingsdto.SmsVendorSetting{AccessKeySecret: "s"}}},
	}})
	if hidden.Private.Channels[0].APIKey != "" || hidden.Private.Channels[0].UploadAPIKey != "" || hidden.Private.Auth.Sms.Aliyun.AccessKeySecret != "" {
		t.Fatalf("secrets not hidden: %#v", hidden.Private)
	}
	public := NormalizePublicProjection(settingsdto.PublicSetting{}, []settingsdto.ChannelConfig{
		{ID: "c1", Name: "a", BaseURL: "https://a", Enabled: true, Models: []string{"t1", "i1"}, ModelCapabilities: map[string]string{"t1": "text", "i1": "image"}},
		{ID: "c2", Name: "b", BaseURL: "https://b", Enabled: false, Models: []string{"x"}},
	})
	if len(public.ModelChannel.Channels) != 1 || public.ModelChannel.Channels[0].ID != "c1" || len(public.ModelChannel.Channels[0].Models) != 2 {
		t.Fatalf("public projection = %#v", public.ModelChannel)
	}
}
