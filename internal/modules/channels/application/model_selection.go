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
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/protocol"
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
	return channelssvc.IsDeclarativeProtocolInRegistry(registry, protocolID), nil
}

func validateChannelModelProtocolSelection(check func(string) (bool, error), row channelsdto.ChannelModel) error {
	protocolID := strings.TrimSpace(row.Protocol)
	if protocolID == "" {
		return kernel.BadRequest("指定的模型未配置请求协议")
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
		return kernel.BadRequest("模型协议不可执行").WithPublicMessage("当前模型暂不可用，请联系管理员处理")
	}
	return nil
}

// ResolveSystemChannelModelSelection 选择系统渠道、价档并写入协议绑定与能力默认值。
// 真实下单、工作流选模与生成任务共用这一套唯一规则（严格按真实执行态校验视频处理帧率）。
func (svc Service) ResolveSystemChannelModelSelection(store *gorm.DB, check func(string) (bool, error), actor Actor, input map[string]any, taskType, operation string) (map[string]any, error) {
	return svc.resolveSystemChannelModelSelection(store, check, actor, input, taskType, operation, "channel", channelssvc.VideoProcessingAdmissionExecute)
}

// resolveSystemChannelModelSelection 是渠道与逻辑模型共用的唯一模型准入、默认值补全与价档绑定实现。
// pricePolicy="unified" 时校验成本价档（允许仅配成本、不配渠道销售价）；其余策略校验有效销售价档。
// processingMode 明确区分真实下单态（必须传具体 fps）与报价估算态（允许校验通过的 fpsBand）。
func (svc Service) resolveSystemChannelModelSelection(store *gorm.DB, check func(string) (bool, error), actor Actor, input map[string]any, taskType, operation, pricePolicy string, processingMode channelssvc.VideoProcessingAdmissionMode) (map[string]any, error) {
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
	// 选模与报价热路径仅校验渠道存在与启用态，严禁全池 AES-GCM 解密明文 APIKey；凭据由实际出站前的 AcquireChannelRuntime 单把按需解密。
	channel, found, err := repo.GetModelChannelMeta(channelID)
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
	if channelssvc.NormalizeCapability(channelModel.Capability) == "video" {
		metadata, _ := input["metadata"].(map[string]any)
		if err := channelssvc.ValidateVideoProviderOptions(metadata); err != nil {
			return input, err
		}
		draft, draftErr := channelssvc.ParseVideoDraftMetadata(metadata)
		if draftErr != nil {
			return input, draftErr
		}
		if draft != nil {
			var videoCap *channelssvc.VideoCapabilityConfig
			if capabilityConfig != nil {
				videoCap = capabilityConfig.Video
			}
			// 必须在默认值补全与确定 priceTierId 之前完成样片/升成片权威目标分辨率归一化与校验，
			// 避免默认分辨率（如 480p）覆写空 vquality 导致升成片错选价档或校验失败。
			resolvedRes, resErr := channelssvc.ResolveVideoDraftResolution(videoCap, draft, taskConfigString(nextConfig, "vquality"))
			if resErr != nil {
				return input, resErr
			}
			nextConfig["vquality"] = resolvedRes
		}
	}
	channelssvc.ApplyChannelCapabilityDefaults(nextConfig, channelModel.Capability, capabilityConfig)
	if protocolID := strings.TrimSpace(channelModel.Protocol); protocolID != "" {
		nextConfig["interfaceType"] = protocolID
	}
	if err := channelssvc.ApplyVideoProcessingAdmission(input, nextConfig, capabilityConfig, processingMode); err != nil {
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
		intent = channelssvc.NormalizeImageSizeIntent(*capabilitySpec, intent)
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
	if strings.EqualFold(strings.TrimSpace(pricePolicy), "unified") {
		if tier := channelssvc.ChannelModelCostTierForIntent(channelModel, pricingIntent, pricingSpecs...); tier != nil {
			priceTier = tier
		} else if tier := channelssvc.ChannelModelCostTierForIntent(channelModel, intent, pricingSpecs...); tier != nil {
			priceTier = tier
		}
		if priceTier == nil || !priceTier.Enabled || !channelssvc.CostPricingReady(channelModel.Capability, priceTier.BillingMode, priceTier.CostPricing) {
			return input, channelssvc.ModelPriceNotConfigured("当前模型供应线路尚未配置所选规格的成本价")
		}
	} else {
		if tier := channelssvc.ChannelModelPriceTierForIntent(channelModel, pricingIntent, pricingSpecs...); tier != nil {
			priceTier = tier
		} else if tier := channelssvc.ChannelModelPriceTierForIntent(channelModel, intent, pricingSpecs...); tier != nil {
			priceTier = tier
		}
		if priceTier == nil || !priceTier.Enabled || !priceTier.PriceConfigured {
			return input, channelssvc.ModelPriceNotConfigured("当前模型尚未配置所选规格的用户积分价格")
		}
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

// AgentToolCapable 报告已安装的声明式协议是否声明并可执行原生 Agent 工具调用。
func (svc Service) AgentToolCapable(protocolID string) bool {
	registry, err := svc.protocolRegistry()
	if err != nil || registry == nil {
		return false
	}
	adapter, ok := registry.Resolve(strings.TrimSpace(protocolID))
	if !ok || adapter.Metadata().Execution != "declarative" {
		return false
	}
	agentAdapter, ok := adapter.(protocol.AgentAdapter)
	if !ok || agentAdapter == nil {
		return false
	}
	if capability, ok := adapter.(protocol.AgentCapability); ok && !capability.AgentAvailable() {
		return false
	}
	return true
}
