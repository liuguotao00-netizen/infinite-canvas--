package dto

import (
	"database/sql"
	"encoding/json"
	"time"
)

// ModelCapabilityTemplate 管理员自存的能力配置模板 DTO。
type ModelCapabilityTemplate struct {
	ID                   string          `json:"id"`
	Name                 string          `json:"name"`
	Capability           string          `json:"capability"`
	CapabilityConfigJSON string          `json:"-"`
	CapabilityConfig     json.RawMessage `json:"capabilityConfig"`
	CreatedBy            string          `json:"createdBy"`
	CreatedAt            time.Time       `json:"createdAt"`
	UpdatedAt            time.Time       `json:"updatedAt"`
	DeletedAt            sql.NullTime    `json:"-"`
}
