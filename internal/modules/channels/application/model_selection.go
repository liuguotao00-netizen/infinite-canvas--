package application

import (
	"errors"
	"fmt"
	"maps"
	"strings"

	"gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsrepository "mfncanvas/internal/modules/channels/repository"
	channelssvc "mfncanvas/internal/modules/channels/service"
	settingsservice "mfncanvas/internal/modules/settings/service"
	"mfncanvas/internal/platform/kernel"
)

// IsDeclarativeProtocol 报告协议是否由当前插件运行时以声明式执行器提供。
func (svc Service) IsDeclarativeProtocol(protocolID string) (bool, error) {
	protocolID = strings.TrimSpace(protocolID)
	if protocolID == "" {
		return false, nil
	}
	registry, err := svc.protocolRegistry()
	if err != nil {
		return false, err
	}
	adapter, ok := registry.Resolve(protocolID)
	if !ok || adapter.Metadata().Execution != "declarative" {
		return false, nil
	}
	return true, nil
}

func validateChannelModelProtocolSelection(check func(string) (bool, error), row channelsdto.ChannelModel) error {
	protocolID := strings.TrimSpace(row.Protocol)
	if protocolID == "" {
		return settingsservice.BadRequest("指定的模型未配置请求协议")
	}
	if channelsdto.IsWorkflowProviderProtocol(protocolID) {
		return nil
	}
	if check == nil {
		return errors.New("协议校验能力未配置")
	}
	ok, err := check(protocolID)
	if err != nil {
		return err
	}
	if !ok {
		return settingsservice.BadRequest("模型协议不可执行")
	}
	return nil
}

// ResolveSystemChannelModelSelection 选择系统渠道、价档并写入协议绑定与能力默认值。
// 渠道报价、工作流选模与生成任务共用这一套唯一规则。
func (svc Service) ResolveSystemChannelModelSelection(store *gorm.DB, check func(string) (bool, error), actor Actor, input map[string]any, taskType, operation string) (map[string]any, error) {
	if input == nil {
		input = map[string]any{}
	}
	if check == nil {
		check = svc.IsDeclarativeProtocol
	}
	config, ok := input["config"].(map[string]any)
	if !ok {
		return input, channelssvc.InvalidModelSelection("缺少模型配置")
	}
	channelID := taskConfigString(config, "channelId")
	modelKey := strings.TrimPrefix(taskConfigString(config, "model"), "models/")
	if channelID == "" || modelKey == "" {
		return input, channelssvc.InvalidModelSelection("必须指定系统渠道和模型")
	}
	repo := channelsrepository.NewStore(store)
	channel, found, err := repo.GetModelChannel(channelID)
	if err != nil {
		return input, err
	}
	if !found || !channel.Enabled {
		return input, channelssvc.InvalidModelSelection("指定的渠道不可用")
	}
	if svc.deps.RequireChannelAccess != nil {
		if err := svc.deps.RequireChannelAccess(store, actor.ID, channel.ID); err != nil {
			return input, err
		}
	}
	channelModel, found, err := repo.GetChannelModel(channel.ID, modelKey)
	if err != nil {
		return input, err
	}
	if !found || !channelModel.Enabled {
		return input, channelssvc.InvalidModelSelection("指定的模型不存在")
	}
	if err := validateChannelModelProtocolSelection(check, channelModel); err != nil {
		return input, err
	}
	if err := repo.AttachChannelModelPriceTiers(&channelModel); err != nil {
		return input, err
	}
	nextConfig := make(map[string]any, len(config)+8)
	for key, value := range config {
		switch key {
		case "channelId", "channelModelKey", "priceTierId", "providerModelKey", "apiFormat", "interfaceType", "baseUrl", "apiKey", "secretKey", "headers", "model", "capabilityConfig":
			continue
		default:
			nextConfig[key] = value
		}
	}
	if options, ok := input["capabilityOptions"].(map[string]any); ok {
		for key, value := range options {
			canonical := channelssvc.CanonicalModelOptionName(channelModel.Capability, key)
			if channelssvc.IsCapabilityOptionFor(channelModel.Capability, canonical) {
				nextConfig[canonical] = value
			}
		}
	}
	capabilityConfig, err := svc.resolveStoredChannelModelCapability(channelModel)
	if err != nil {
		return input, channelssvc.InvalidModelSelection("指定的模型能力配置无效，请联系管理员")
	}
	var capabilitySpec *channelssvc.CapabilitySpec
	if channelssvc.NormalizeCapability(channelModel.Capability) != "audio" {
		spec, specErr := channelssvc.CapabilitySpecFromModelCapabilityConfig(capabilityConfig, channelModel.Capability)
		if specErr != nil {
			return input, channelssvc.InvalidModelSelection("指定的模型能力配置无效，请联系管理员")
		}
		capabilitySpec = &spec
	}
	channelssvc.ApplyChannelCapabilityDefaults(nextConfig, channelModel.Capability, capabilityConfig)
	if err := channelssvc.ApplyVideoProcessingAdmission(input, nextConfig, capabilityConfig); err != nil {
		return input, err
	}
	nextConfig["channelId"] = channel.ID
	input["config"] = nextConfig
	var declaredOptions map[string]channelssvc.OptionConstraint
	if capabilitySpec != nil {
		declaredOptions = capabilitySpec.Options
	}
	input["capabilityOptions"] = channelssvc.CapabilityOptionsFromConfig(channelModel.Capability, nextConfig, declaredOptions)
	intent := channelssvc.ModelRequestIntentFromTaskInput(input, taskType, operation)
	if capabilitySpec != nil && channelssvc.NormalizeCapability(intent.Capability) == "image" {
		intent = NormalizeImageSizeIntent(*capabilitySpec, intent)
		input["capabilityOptions"] = maps.Clone(intent.Options)
		for key, value := range intent.Options {
			if channelssvc.IsProviderCapabilityOption(key) {
				nextConfig[key] = channelssvc.ProviderConfigOptionValue(value)
			}
		}
	}
	if channelssvc.NormalizeCapability(intent.Capability) != channelssvc.NormalizeCapability(channelModel.Capability) {
		return input, channelssvc.ModelCapabilityNotSupported("所选模型与任务能力不匹配")
	}
	pricingIntent := intent
	if channelssvc.NormalizeCapability(channelModel.Capability) == "image" && (capabilityConfig == nil || capabilityConfig.Image == nil || capabilityConfig.Image.Parameters == nil) {
		pricingOptions := make(map[string]any, len(intent.Options)+2)
		for k, v := range intent.Options {
			pricingOptions[k] = v
		}
		rawQuality := strings.ToLower(strings.TrimSpace(fmt.Sprint(nextConfig["quality"])))
		if capabilityConfig == nil || capabilityConfig.Image == nil || !capabilityConfig.Image.Resolution.Supported {
			if rawQuality != "" && rawQuality != "<nil>" && rawQuality != "auto" && rawQuality != "any" {
				pricingOptions["quality"] = rawQuality
			}
		}
		if rawResolution := strings.ToLower(strings.TrimSpace(fmt.Sprint(nextConfig["imageResolution"]))); rawResolution != "" && rawResolution != "<nil>" && rawResolution != "auto" {
			pricingOptions["imageResolution"] = rawResolution
		}
		if rawSize := strings.ToLower(strings.TrimSpace(fmt.Sprint(nextConfig["size"]))); rawSize != "" && rawSize != "<nil>" && rawSize != "auto" {
			pricingOptions["size"] = rawSize
		}
		pricingIntent.Options = pricingOptions
	}
	if channelssvc.NormalizeCapability(channelModel.Capability) == "video" && capabilityConfig != nil && capabilityConfig.Video != nil && len(capabilityConfig.Video.Resolutions) == 1 {
		fixed := channelssvc.Input{Config: channelssvc.Config{VQuality: taskConfigString(nextConfig, "vquality")}}
		channelssvc.ApplyFixedVideoResolution(&fixed, capabilityConfig.Video)
		if quality := strings.TrimSpace(fixed.Config.VQuality); quality != "" {
			pricingOptions := make(map[string]any, len(pricingIntent.Options)+1)
			for k, v := range pricingIntent.Options {
				pricingOptions[k] = v
			}
			pricingOptions["vquality"] = quality
			pricingIntent.Options = pricingOptions
		}
	}
	var pricingSpecs []channelssvc.CapabilitySpec
	if capabilitySpec != nil {
		pricingSpecs = append(pricingSpecs, *capabilitySpec)
	}
	var priceTier *channelsdto.ChannelModelPriceTier
	if tier := channelssvc.ChannelModelPriceTierForIntent(channelModel, pricingIntent, pricingSpecs...); tier != nil {
		priceTier = tier
	} else if tier := channelssvc.ChannelModelPriceTierForIntent(channelModel, intent, pricingSpecs...); tier != nil {
		priceTier = tier
	}
	if priceTier == nil || !priceTier.Enabled || !priceTier.PriceConfigured {
		return input, channelssvc.ModelPriceNotConfigured("当前模型尚未配置所选规格的用户积分价格")
	}
	nextConfig["channelId"] = channel.ID
	nextConfig["model"] = channelModel.ModelKey
	nextConfig["priceTierId"] = priceTier.ID
	nextConfig["providerModelKey"] = kernel.FirstNonBlankRaw(priceTier.ProviderModelKey, channelModel.ProviderModelKey, channelModel.ModelKey)
	nextConfig["interfaceType"] = strings.TrimSpace(channelModel.Protocol)
	if apiFormat := strings.TrimSpace(channel.APIFormat); apiFormat != "" {
		nextConfig["apiFormat"] = apiFormat
	}
	nextConfig["protocolRelease"] = channelModel.ProtocolRelease
	nextConfig["priceRevision"] = channelModel.PriceVersion
	nextConfig["profileRevision"] = channelModel.CapabilityVersion
	input["config"] = nextConfig
	return input, nil
}
