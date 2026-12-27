package dto

import "mfncanvas/internal/shared/verifications"

// SmsAuthSetting 短信登录配置，各厂商保存凭据、签名与模板，运行时仅使用 Provider 指定的一家。
type SmsAuthSetting struct {
	Provider            string           `json:"provider"`
	CodeTTLSeconds      int              `json:"codeTtlSeconds"`
	SendIntervalSeconds int              `json:"sendIntervalSeconds"`
	PhoneHourlyLimit    int              `json:"phoneHourlyLimit"`
	PhoneDailyLimit     int              `json:"phoneDailyLimit"`
	IPHourlyLimit       int              `json:"ipHourlyLimit"`
	IPDailyLimit        int              `json:"ipDailyLimit"`
	GlobalDailyLimit    int              `json:"globalDailyLimit"`
	PhoneBlacklist      []string         `json:"phoneBlacklist"`
	IPBlacklist         []string         `json:"ipBlacklist"`
	Aliyun              SmsVendorSetting `json:"aliyun"`
	Tencent             SmsVendorSetting `json:"tencent"`
}

// SmsVendorSetting 单个短信厂商配置。
// HasAccessKeySecret 仅用于管理端脱敏返回标记（不加 omitempty，确保未配置密钥时明确输出 false，避免前端误判已配置）。
type SmsVendorSetting struct {
	AccessKeyID        string             `json:"accessKeyId"`
	AccessKeySecret    string             `json:"accessKeySecret"`
	HasAccessKeySecret bool               `json:"hasAccessKeySecret"`
	Region             string             `json:"region"`
	SDKAppID           string             `json:"sdkAppId"`
	SignName           string             `json:"signName"`
	Templates          SmsTemplateSetting `json:"templates"`
}

// SmsTemplateSetting 各场景模板 ID。
type SmsTemplateSetting struct {
	Login         string `json:"login"`
	Register      string `json:"register"`
	ResetPassword string `json:"resetPassword"`
	Bind          string `json:"bind"`
}

// TemplateID 返回场景对应的模板 ID。
func (setting SmsTemplateSetting) TemplateID(scene verifications.VerificationScene) string {
	switch scene {
	case verifications.SceneLogin:
		return setting.Login
	case verifications.SceneRegister:
		return setting.Register
	case verifications.SceneReset:
		return setting.ResetPassword
	case verifications.SceneBind:
		return setting.Bind
	default:
		return ""
	}
}
