package model

import (
	"encoding/json"

	settingsdto "mfncanvas/internal/modules/settings/dto"
)

// Setting 系统配置持久化表模型（纯模块内部表）。
type Setting struct {
	Key       settingsdto.SettingKey `gorm:"primaryKey"`
	Value     json.RawMessage        `gorm:"serializer:json"`
	CreatedAt string                 `gorm:"size:64"`
	UpdatedAt string                 `gorm:"size:64"`
}
