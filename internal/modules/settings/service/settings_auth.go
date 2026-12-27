package service

import (
	settingsdto "mfncanvas/internal/modules/settings/dto"
	"strings"
)

func normalizePublicAuthSetting(auth settingsdto.PublicAuthSetting) settingsdto.PublicAuthSetting {
	if auth.AllowRegister == nil {
		enabled := true
		auth.AllowRegister = &enabled
	}
	if auth.Legal.TermsURL == "" && auth.Legal.PrivacyURL == "" {
		auth.Legal = settingsdto.PublicLegalSetting{}
	}
	return auth
}

func NormalizeSmsAuthSetting(auth settingsdto.SmsAuthSetting) settingsdto.SmsAuthSetting {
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
	// HasAccessKeySecret 仅由脱敏返回路径按真实 AccessKeySecret 实时计算，归一化与落库阶段统一清零，禁止信任客户端传入值。
	auth.Aliyun.HasAccessKeySecret = false
	auth.Tencent.HasAccessKeySecret = false
	return auth
}
