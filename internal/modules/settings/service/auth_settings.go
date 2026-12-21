package service

import (
	"encoding/json"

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

// ReadAuthSettings 读取并归一化认证设置；只暴露认证模块需要的字段。
func ReadAuthSettings(db *gorm.DB) (AuthSettings, error) {
	s, err := repository.GetSettings[json.RawMessage](db)
	if err != nil {
		return AuthSettings{}, err
	}
	public := NormalizePublicSetting(s.Public)
	allowRegister := true
	if public.Auth.AllowRegister != nil {
		allowRegister = *public.Auth.AllowRegister
	}
	return AuthSettings{
		AllowRegister: allowRegister,
		SmsEnabled:    public.Auth.Sms.Enabled,
		Sms:           NormalizeSmsAuthSetting(s.Private.Auth.Sms),
	}, nil
}
