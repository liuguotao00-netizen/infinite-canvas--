package service

import (
	"fmt"
	"strings"

	"mfncanvas/internal/modules/settings/dto"
	"mfncanvas/internal/modules/settings/repository"
	"mfncanvas/internal/platform/secret"

	"gorm.io/gorm"
)

// SMSConfig 仅向发送任务提供已解密的短信配置，不依赖渠道实现。
func SMSConfig(db *gorm.DB) (dto.SmsAuthSetting, error) {
	s, err := repository.GetSettings(db)
	if err != nil {
		return dto.SmsAuthSetting{}, err
	}
	smsCfg := s.Private.Auth.Sms
	if smsCfg.Aliyun.AccessKeySecret, err = DecryptSmsSecret(smsCfg.Aliyun.AccessKeySecret); err != nil {
		return dto.SmsAuthSetting{}, fmt.Errorf("解密阿里云短信密钥失败: %w", err)
	}
	if smsCfg.Tencent.AccessKeySecret, err = DecryptSmsSecret(smsCfg.Tencent.AccessKeySecret); err != nil {
		return dto.SmsAuthSetting{}, fmt.Errorf("解密腾讯云短信密钥失败: %w", err)
	}
	return smsCfg, nil
}

// DecryptSmsSecret 解密落库的短信厂商 AccessKeySecret；空值原样返回，非密文格式直接拒绝。
func DecryptSmsSecret(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	return secret.DecryptFor(secret.DomainAuthSmsSecret, trimmed)
}
