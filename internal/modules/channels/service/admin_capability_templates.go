package service

import (
	"encoding/json"
)

type AdminCapabilityTemplateInput struct {
	Name             string          `json:"name"`
	Capability       string          `json:"capability"`
	Protocol         string          `json:"protocol"`
	ModelKey         string          `json:"modelKey"`
	CapabilityConfig json.RawMessage `json:"capabilityConfig"`
}
