package service

import (
	"encoding/json"
	"mfncanvas/internal/modules/settings/dto"
	"mfncanvas/internal/modules/settings/repository"

	"gorm.io/gorm"
)

// SMSConfig 仅向发送任务提供短信配置，渠道字段留作原始 JSON，不依赖渠道实现。
func SMSConfig(db *gorm.DB) (dto.SmsAuthSetting, error) {
	s, err := repository.GetSettings[json.RawMessage](db)
	return s.Private.Auth.Sms, err
}
