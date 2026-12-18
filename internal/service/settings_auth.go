package service

import (
	"strings"

	"mfncanvas/internal/model"
)

func normalizePublicAuthSetting(auth model.PublicAuthSetting) model.PublicAuthSetting {
	if auth.AllowRegister == nil {
		enabled := true
		auth.AllowRegister = &enabled
	}
	if auth.Legal.TermsURL == "" && auth.Legal.PrivacyURL == "" {
		auth.Legal = model.PublicLegalSetting{}
	}
	return auth
}

func normalizeSmsAuthSetting(auth model.SmsAuthSetting) model.SmsAuthSetting {
	provider := strings.ToLower(strings.TrimSpace(auth.Provider))
	if provider != "tencent" {
		provider = "aliyun"
	}
	auth.Provider = provider
	if auth.CodeTTLSeconds <= 0 {
		auth.CodeTTLSeconds = 300
	}
	if auth.SendIntervalSeconds <= 0 {
		auth.SendIntervalSeconds = 60
	}
	if auth.PhoneHourlyLimit <= 0 {
		auth.PhoneHourlyLimit = 5
	}
	if auth.PhoneDailyLimit <= 0 {
		auth.PhoneDailyLimit = 10
	}
	if auth.IPHourlyLimit <= 0 {
		auth.IPHourlyLimit = 10
	}
	if auth.IPDailyLimit <= 0 {
		auth.IPDailyLimit = 30
	}
	if auth.GlobalDailyLimit <= 0 {
		auth.GlobalDailyLimit = 3000
	}
	if auth.PhoneBlacklist == nil {
		auth.PhoneBlacklist = []string{}
	}
	if auth.IPBlacklist == nil {
		auth.IPBlacklist = []string{}
	}
	auth.Aliyun.Region = strings.TrimSpace(auth.Aliyun.Region)
	auth.Tencent.Region = strings.TrimSpace(auth.Tencent.Region)
	return auth
}

func keepPrivateSmsSecrets(settings *model.Settings, saved model.Settings) {
	if strings.TrimSpace(settings.Private.Auth.Sms.Aliyun.AccessKeySecret) == "" {
		settings.Private.Auth.Sms.Aliyun.AccessKeySecret = saved.Private.Auth.Sms.Aliyun.AccessKeySecret
	}
	if strings.TrimSpace(settings.Private.Auth.Sms.Tencent.AccessKeySecret) == "" {
		settings.Private.Auth.Sms.Tencent.AccessKeySecret = saved.Private.Auth.Sms.Tencent.AccessKeySecret
	}
}

func hidePrivateSmsSecrets(settings model.Settings) model.Settings {
	settings.Private.Auth.Sms.Aliyun.AccessKeySecret = ""
	settings.Private.Auth.Sms.Tencent.AccessKeySecret = ""
	return settings
}
