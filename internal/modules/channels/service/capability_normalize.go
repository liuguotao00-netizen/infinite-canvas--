package service

import (
	"encoding/json"
	"strings"
)

// PrepareCapabilityConfigForSave 保存前补齐 version；以提交合同为主，用协议模板补空分支（仅管理保存路径）。
func PrepareCapabilityConfigForSave(capability, protocol, modelKey string, input json.RawMessage) (json.RawMessage, error) {
	return PrepareCapabilityConfigForSaveWithCatalog(nil, capability, protocol, modelKey, input)
}

// PrepareCapabilityConfigForSaveWithCatalog 使用注入的预设 Catalog 执行保存前能力合同补全。
func PrepareCapabilityConfigForSaveWithCatalog(catalog *PresetCatalog, capability, protocol, modelKey string, input json.RawMessage) (json.RawMessage, error) {
	if len(strings.TrimSpace(string(input))) == 0 {
		return nil, nil
	}
	base := DefaultModelCapabilityConfigForProtocolWithCatalog(catalog, protocol, capability, modelKey)
	var override ModelCapabilityConfig
	if err := json.Unmarshal(input, &override); err != nil {
		return nil, err
	}
	merged := mergeCapabilityConfig(base, &override)
	return marshalCapabilityConfig(merged)
}

func marshalCapabilityConfig(profile *ModelCapabilityConfig) (json.RawMessage, error) {
	if profile == nil {
		return nil, nil
	}
	if profile.Version <= 0 {
		profile.Version = 1
	}
	raw, err := json.Marshal(profile)
	return raw, err
}

func mergeCapabilityConfig(base, override *ModelCapabilityConfig) *ModelCapabilityConfig {
	if base == nil && override == nil {
		return &ModelCapabilityConfig{Version: 1}
	}
	if base == nil {
		base = &ModelCapabilityConfig{Version: 1}
	}
	if override == nil {
		return base
	}
	out := *base
	if override.Version > 0 {
		out.Version = override.Version
	}
	if override.MediaTransport != nil {
		out.MediaTransport = override.MediaTransport
	}
	if override.Text != nil {
		out.Text = override.Text
	}
	if override.Image != nil {
		out.Image = override.Image
	}
	if override.Video != nil {
		out.Video = override.Video
	}
	if override.Workflow != nil {
		out.Workflow = override.Workflow
	}
	if out.Version <= 0 {
		out.Version = 1
	}
	return &out
}
