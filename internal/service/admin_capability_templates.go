package service

import (
	"encoding/json"
	"strings"

	"gorm.io/gorm"
	"mfncanvas/internal/generation"
	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

type AdminCapabilityTemplateInput struct {
	Name             string          `json:"name"`
	Capability       string          `json:"capability"`
	Protocol         string          `json:"protocol"`
	ModelKey         string          `json:"modelKey"`
	CapabilityConfig json.RawMessage `json:"capabilityConfig"`
}

func AdminListCapabilityTemplates(actor model.AuthUser, capability string) ([]model.ModelCapabilityTemplate, error) {
	if actor.Role != model.UserRoleAdmin {
		return nil, ForbiddenError("需要管理员权限")
	}
	return repository.ListModelCapabilityTemplates(capability)
}

func AdminCreateCapabilityTemplate(actor model.AuthUser, input AdminCapabilityTemplateInput) (model.ModelCapabilityTemplate, error) {
	if actor.Role != model.UserRoleAdmin {
		return model.ModelCapabilityTemplate{}, ForbiddenError("需要管理员权限")
	}
	name := strings.TrimSpace(input.Name)
	if name == "" {
		return model.ModelCapabilityTemplate{}, BadAuthRequest("请填写模板名称")
	}
	if len([]rune(name)) > 120 {
		return model.ModelCapabilityTemplate{}, BadAuthRequest("模板名称不能超过 120 字")
	}
	capability := strings.ToLower(strings.TrimSpace(input.Capability))
	switch capability {
	case "text", "image", "video", "audio":
	default:
		return model.ModelCapabilityTemplate{}, BadAuthRequest("能力只能是 text / image / video / audio")
	}
	if len(input.CapabilityConfig) == 0 {
		return model.ModelCapabilityTemplate{}, BadAuthRequest("capabilityConfig 不能为空")
	}
	var probe any
	if err := json.Unmarshal(input.CapabilityConfig, &probe); err != nil {
		return model.ModelCapabilityTemplate{}, BadAuthRequest("capabilityConfig 须为 JSON 对象")
	}
	if _, ok := probe.(map[string]any); !ok {
		return model.ModelCapabilityTemplate{}, BadAuthRequest("capabilityConfig 须为 JSON 对象")
	}
	protocol := strings.TrimSpace(input.Protocol)
	modelKey := strings.TrimSpace(input.ModelKey)
	prepared := input.CapabilityConfig
	if capability != "audio" {
		if protocol == "" {
			return model.ModelCapabilityTemplate{}, BadAuthRequest("另存模板须指定调用协议")
		}
		var err error
		prepared, err = generation.PrepareCapabilityConfigForSave(capability, protocol, modelKey, input.CapabilityConfig)
		if err != nil {
			return model.ModelCapabilityTemplate{}, BadAuthRequest("capabilityConfig 无法解析")
		}
		prepared, err = normalizeCapabilityConfigForSave(capability, protocol, modelKey, prepared)
		if err != nil {
			if bad, ok := err.(*AppError); ok {
				return model.ModelCapabilityTemplate{}, bad
			}
			return model.ModelCapabilityTemplate{}, BadAuthRequest(err.Error())
		}
	}
	item, err := repository.CreateModelCapabilityTemplate(name, capability, actor.ID, prepared)
	if err == gorm.ErrInvalidData {
		return model.ModelCapabilityTemplate{}, BadAuthRequest("模板数量已达上限")
	}
	return item, err
}

func AdminRenameCapabilityTemplate(actor model.AuthUser, id, name string) (model.ModelCapabilityTemplate, error) {
	if actor.Role != model.UserRoleAdmin {
		return model.ModelCapabilityTemplate{}, ForbiddenError("需要管理员权限")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return model.ModelCapabilityTemplate{}, BadAuthRequest("请填写模板名称")
	}
	item, found, err := repository.RenameModelCapabilityTemplate(id, name)
	if err != nil {
		return model.ModelCapabilityTemplate{}, err
	}
	if !found {
		return model.ModelCapabilityTemplate{}, BadAuthRequest("模板不存在")
	}
	return item, nil
}

func AdminDeleteCapabilityTemplate(actor model.AuthUser, id string) error {
	if actor.Role != model.UserRoleAdmin {
		return ForbiddenError("需要管理员权限")
	}
	ok, err := repository.DeleteModelCapabilityTemplate(id)
	if err != nil {
		return err
	}
	if !ok {
		return BadAuthRequest("模板不存在")
	}
	return nil
}

func AdminDefaultCapabilityConfig(actor model.AuthUser, protocol, capability, modelKey string) (json.RawMessage, error) {
	if actor.Role != model.UserRoleAdmin {
		return nil, ForbiddenError("需要管理员权限")
	}
	protocol = strings.TrimSpace(protocol)
	profile := generation.DefaultModelCapabilityConfigForProtocol(protocol, capability, modelKey)
	if profile == nil {
		profile = generation.DefaultModelCapabilityConfig(capability)
	}
	attachProtocolImageParameters(profile, protocol, modelKey)
	raw, err := json.Marshal(profile)
	if err != nil {
		return nil, err
	}
	return normalizeCapabilityConfigForSave(capability, protocol, modelKey, raw)
}

func attachProtocolImageParameters(profile *generation.ModelCapabilityConfig, protocolID, modelKey string) {
	if profile == nil || profile.Image == nil {
		return
	}
	registry, err := ProtocolRegistry()
	if err != nil || registry == nil {
		return
	}
	adapter, ok := registry.Resolve(strings.TrimSpace(protocolID))
	if !ok {
		return
	}
	params := adapter.Metadata().ImageParameters
	if len(params) == 0 {
		return
	}
	out := make([]generation.ImageProtocolParameter, 0, len(params))
	for _, param := range params {
		if !param.IsEnabled() || !param.AppliesTo(modelKey) {
			continue
		}
		out = append(out, generation.ImageProtocolParameter{
			Name: param.Name, Label: param.Label, Type: param.Type, Description: param.Description,
			Values: param.Values, Min: param.Min, Max: param.Max, Step: param.Step, MaxLength: param.MaxLength,
			Default: param.Default, Required: param.Required, Pricing: param.Pricing, Binding: param.Binding,
			Encoding: param.Encoding, Models: param.Models, Enabled: param.Enabled,
		})
	}
	if len(out) > 0 {
		profile.Image.Parameters = out
	}
}
