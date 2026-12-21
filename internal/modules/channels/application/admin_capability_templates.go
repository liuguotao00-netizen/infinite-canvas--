package application

import (
	"encoding/json"
	"errors"
	"strings"

	"gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsrepository "mfncanvas/internal/modules/channels/repository"
	channelssvc "mfncanvas/internal/modules/channels/service"
	settingsservice "mfncanvas/internal/modules/settings/service"
)

// AdminListCapabilityTemplates 列出能力合同模板（可按能力筛选）。
func (svc Service) AdminListCapabilityTemplates(actor Actor, capability string) ([]channelsdto.ModelCapabilityTemplate, error) {
	if err := requireAdminChannelActor(actor); err != nil {
		return nil, err
	}
	return channelsrepository.NewStore(svc.store).ListModelCapabilityTemplates(capability)
}

// AdminCreateCapabilityTemplate 校验并保存能力合同模板。
func (svc Service) AdminCreateCapabilityTemplate(actor Actor, input channelssvc.AdminCapabilityTemplateInput) (channelsdto.ModelCapabilityTemplate, error) {
	store := svc.store
	if err := requireAdminChannelActor(actor); err != nil {
		return channelsdto.ModelCapabilityTemplate{}, err
	}
	name := strings.TrimSpace(input.Name)
	if name == "" {
		return channelsdto.ModelCapabilityTemplate{}, settingsservice.BadRequest("请填写模板名称")
	}
	if len([]rune(name)) > 120 {
		return channelsdto.ModelCapabilityTemplate{}, settingsservice.BadRequest("模板名称不能超过 120 字")
	}
	capability := strings.ToLower(strings.TrimSpace(input.Capability))
	switch capability {
	case "text", "image", "video", "audio":
	default:
		return channelsdto.ModelCapabilityTemplate{}, settingsservice.BadRequest("能力只能是 text / image / video / audio")
	}
	if len(input.CapabilityConfig) == 0 {
		return channelsdto.ModelCapabilityTemplate{}, settingsservice.BadRequest("capabilityConfig 不能为空")
	}
	var probe any
	if err := json.Unmarshal(input.CapabilityConfig, &probe); err != nil {
		return channelsdto.ModelCapabilityTemplate{}, settingsservice.BadRequest("capabilityConfig 须为 JSON 对象")
	}
	if _, ok := probe.(map[string]any); !ok {
		return channelsdto.ModelCapabilityTemplate{}, settingsservice.BadRequest("capabilityConfig 须为 JSON 对象")
	}
	protocolID := strings.TrimSpace(input.Protocol)
	modelKey := strings.TrimSpace(input.ModelKey)
	prepared := input.CapabilityConfig
	if capability != "audio" {
		if protocolID == "" {
			return channelsdto.ModelCapabilityTemplate{}, settingsservice.BadRequest("另存模板须指定调用协议")
		}
		var err error
		prepared, err = svc.prepareCapabilityConfigForSave(capability, protocolID, modelKey, input.CapabilityConfig)
		if err != nil {
			return channelsdto.ModelCapabilityTemplate{}, settingsservice.BadRequest("capabilityConfig 无法解析")
		}
		prepared, err = svc.normalizeCapabilityConfigForSave(capability, protocolID, modelKey, prepared)
		if err != nil {
			var bad *settingsservice.AppError
			if errors.As(err, &bad) && bad != nil {
				return channelsdto.ModelCapabilityTemplate{}, bad
			}
			return channelsdto.ModelCapabilityTemplate{}, settingsservice.BadRequest(err.Error())
		}
	}
	item, err := channelsrepository.NewStore(store).CreateModelCapabilityTemplate(name, capability, actor.ID, prepared)
	if errors.Is(err, gorm.ErrInvalidData) {
		return channelsdto.ModelCapabilityTemplate{}, settingsservice.BadRequest("模板数量已达上限")
	}
	return item, err
}

// AdminRenameCapabilityTemplate 重命名能力合同模板。
func (svc Service) AdminRenameCapabilityTemplate(actor Actor, id, name string) (channelsdto.ModelCapabilityTemplate, error) {
	store := svc.store
	if err := requireAdminChannelActor(actor); err != nil {
		return channelsdto.ModelCapabilityTemplate{}, err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return channelsdto.ModelCapabilityTemplate{}, settingsservice.BadRequest("请填写模板名称")
	}
	item, found, err := channelsrepository.NewStore(store).RenameModelCapabilityTemplate(id, name)
	if err != nil {
		return channelsdto.ModelCapabilityTemplate{}, err
	}
	if !found {
		return channelsdto.ModelCapabilityTemplate{}, settingsservice.BadRequest("模板不存在")
	}
	return item, nil
}

// AdminDeleteCapabilityTemplate 删除能力合同模板。
func (svc Service) AdminDeleteCapabilityTemplate(actor Actor, id string) error {
	store := svc.store
	if err := requireAdminChannelActor(actor); err != nil {
		return err
	}
	ok, err := channelsrepository.NewStore(store).DeleteModelCapabilityTemplate(id)
	if err != nil {
		return err
	}
	if !ok {
		return settingsservice.BadRequest("模板不存在")
	}
	return nil
}

// AdminDefaultCapabilityConfig 生成协议默认能力合同（附带协议声明的图片参数）。
func (svc Service) AdminDefaultCapabilityConfig(actor Actor, protocolID, capability, modelKey string) (json.RawMessage, error) {
	if err := requireAdminChannelActor(actor); err != nil {
		return nil, err
	}
	protocolID = strings.TrimSpace(protocolID)
	profile := svc.defaultCapabilityConfigForProtocol(protocolID, capability, modelKey)
	if profile == nil {
		profile = channelssvc.DefaultModelCapabilityConfig(capability)
	}
	svc.attachProtocolImageParameters(profile, protocolID, modelKey)
	raw, err := json.Marshal(profile)
	if err != nil {
		return nil, err
	}
	return svc.normalizeCapabilityConfigForSave(capability, protocolID, modelKey, raw)
}
