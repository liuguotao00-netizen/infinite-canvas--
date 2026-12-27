package service

import (
	"fmt"

	"gorm.io/gorm"

	settingsdto "mfncanvas/internal/modules/settings/dto"
	"mfncanvas/internal/modules/settings/repository"
)

// AuthSettings 是认证/短信业务所需的公开与私有认证设置投影。
type AuthSettings struct {
	AllowRegister bool
	SmsEnabled    bool
	Sms           settingsdto.SmsAuthSetting
}

// ReadAuthSettings 读取并归一化认证设置；短信厂商 AccessKeySecret 按 DomainAuthSmsSecret 自动解密。
func ReadAuthSettings(db *gorm.DB) (AuthSettings, error) {
	s, err := repository.GetSettings(db)
	if err != nil {
		return AuthSettings{}, err
	}
	public := NormalizePublicSetting(s.Public)
	allowRegister := true
	if public.Auth.AllowRegister != nil {
		allowRegister = *public.Auth.AllowRegister
	}
	smsCfg := NormalizeSmsAuthSetting(s.Private.Auth.Sms)
	if smsCfg.Aliyun.AccessKeySecret, err = DecryptSmsSecret(smsCfg.Aliyun.AccessKeySecret); err != nil {
		return AuthSettings{}, fmt.Errorf("解密阿里云短信密钥失败: %w", err)
	}
	if smsCfg.Tencent.AccessKeySecret, err = DecryptSmsSecret(smsCfg.Tencent.AccessKeySecret); err != nil {
		return AuthSettings{}, fmt.Errorf("解密腾讯云短信密钥失败: %w", err)
	}
	return AuthSettings{
		AllowRegister: allowRegister,
		SmsEnabled:    public.Auth.Sms.Enabled,
		Sms:           smsCfg,
	}, nil
}
