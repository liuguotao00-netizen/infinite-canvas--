package model

import (
	"encoding/json"
	"time"

	"gorm.io/gorm"
)

// ModelCapabilityTemplate 管理员自存的能力配置模板持久化表模型（表 model_capability_templates）。
type ModelCapabilityTemplate struct {
	ID                   string          `json:"id" gorm:"primaryKey;size:64"`
	Name                 string          `json:"name" gorm:"size:120;not null"`
	Capability           string          `json:"capability" gorm:"size:32;index;not null"`
	CapabilityConfigJSON string          `json:"-" gorm:"type:text;not null"`
	CapabilityConfig     json.RawMessage `json:"capabilityConfig" gorm:"-"`
	CreatedBy            string          `json:"createdBy" gorm:"size:64;index"`
	CreatedAt            time.Time       `json:"createdAt"`
	UpdatedAt            time.Time       `json:"updatedAt"`
	DeletedAt            gorm.DeletedAt  `json:"-" gorm:"index"`
}
