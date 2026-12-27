package service

import (
	"fmt"
	"strings"

	settingsdto "mfncanvas/internal/modules/settings/dto"
	"mfncanvas/internal/platform/secret"
)

// NormalizePrivateSetting 归一化私有设置中的通用配置（不处理渠道模型，渠道由 channels 域负责）。
// normalizePayment 允许注入支付域汇率归一化；为空时仅做基础清洗，仍保持销售开关与币种默认值。
func NormalizePrivateSetting(setting settingsdto.PrivateSetting, normalizePayment func(settingsdto.PrivatePaymentSetting) settingsdto.PrivatePaymentSetting) settingsdto.PrivateSetting {
	setting.APILog = NormalizeAPILogSetting(setting.APILog)
	setting.Runtime = NormalizeRuntimePolicy(setting.Runtime)
	setting.Auth.Sms = NormalizeSmsAuthSetting(setting.Auth.Sms)
	if normalizePayment != nil {
		setting.Payment = normalizePayment(setting.Payment)
	} else {
		setting.Payment = NormalizePrivatePaymentSetting(setting.Payment, nil)
	}
	return setting
}

// HidePrivateSecrets 返回用于管理端响应的脱敏副本：清空短信厂商密钥。
func HidePrivateSecrets(settings settingsdto.Settings) settingsdto.Settings {
	return HidePrivateSmsSecrets(settings)
}

// KeepPrivateSmsSecrets 保存短信配置时，留空的厂商密钥沿用既有密文，新传入的明文密钥统一按 DomainAuthSmsSecret 加密落库。
func KeepPrivateSmsSecrets(settings *settingsdto.Settings, saved settingsdto.Settings) error {
	var err error
	settings.Private.Auth.Sms.Aliyun.AccessKeySecret, err = encryptOrKeepSmsSecret(
		settings.Private.Auth.Sms.Aliyun.AccessKeySecret,
		saved.Private.Auth.Sms.Aliyun.AccessKeySecret,
	)
	if err != nil {
		return fmt.Errorf("加密阿里云短信密钥失败: %w", err)
	}
	settings.Private.Auth.Sms.Tencent.AccessKeySecret, err = encryptOrKeepSmsSecret(
		settings.Private.Auth.Sms.Tencent.AccessKeySecret,
		saved.Private.Auth.Sms.Tencent.AccessKeySecret,
	)
	if err != nil {
		return fmt.Errorf("加密腾讯云短信密钥失败: %w", err)
	}
	return nil
}

func encryptOrKeepSmsSecret(incoming, previous string) (string, error) {
	trimmed := strings.TrimSpace(incoming)
	if trimmed == "" {
		return strings.TrimSpace(previous), nil
	}
	if strings.HasPrefix(trimmed, secret.CipherPrefix) {
		return trimmed, nil
	}
	return secret.EncryptFor(secret.DomainAuthSmsSecret, trimmed)
}

// HidePrivateSmsSecrets 依据当前明文密钥填充 HasAccessKeySecret 标记后清空短信厂商明文密钥。
func HidePrivateSmsSecrets(settings settingsdto.Settings) settingsdto.Settings {
	settings.Private.Auth.Sms.Aliyun.HasAccessKeySecret = strings.TrimSpace(settings.Private.Auth.Sms.Aliyun.AccessKeySecret) != ""
	settings.Private.Auth.Sms.Aliyun.AccessKeySecret = ""
	settings.Private.Auth.Sms.Tencent.HasAccessKeySecret = strings.TrimSpace(settings.Private.Auth.Sms.Tencent.AccessKeySecret) != ""
	settings.Private.Auth.Sms.Tencent.AccessKeySecret = ""
	return settings
}
