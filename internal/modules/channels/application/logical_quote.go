package application

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"

	"gorm.io/gorm"

	channelsrepository "mfncanvas/internal/modules/channels/repository"
	channelssvc "mfncanvas/internal/modules/channels/service"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/billingrules"
)

func (svc Service) admitSystemChannelModelSelection(store *gorm.DB, userID string, input map[string]any, taskType, operation string) (map[string]any, error) {
	return svc.admitChannelModelSelectionWithPolicy(store, userID, input, taskType, operation, "channel")
}

func (svc Service) admitChannelModelSelectionWithPolicy(store *gorm.DB, userID string, input map[string]any, taskType, operation, pricePolicy string) (map[string]any, error) {
	bound := svc.withStore(store)
	if bound.deps.ResolveUserGroupAccess != nil {
		if _, err := bound.userGroupAccess(userID); err != nil {
			return input, err
		}
	}
	return bound.resolveSystemChannelModelSelection(store, bound.IsDeclarativeProtocol, Actor{ID: userID}, input, taskType, operation, pricePolicy)
}

// QuoteChannelModel 用与任务相同的价档选择给系统渠道模型报价，不预留积分。
func (svc Service) QuoteChannelModel(userID string, req channelssvc.ChannelModelQuoteRequest) (*channelssvc.ModelQuote, error) {
	store := svc.store
	req.ChannelID = strings.TrimSpace(req.ChannelID)
	req.ModelKey = strings.TrimSpace(req.ModelKey)
	if req.ChannelID == "" || req.ModelKey == "" {
		return nil, kernel.BadRequest("报价必须指定系统渠道和模型")
	}
	if err := channelssvc.ValidateQuoteIntent(req.Intent); err != nil {
		return nil, err
	}
	if svc.deps.RequireChannelAccess == nil {
		return nil, errors.New("渠道访问校验能力未配置")
	}
	if err := svc.deps.RequireChannelAccess(store, userID, req.ChannelID); err != nil {
		return nil, err
	}
	row, found, err := channelsrepository.NewStore(svc.store).GetChannelModel(req.ChannelID, req.ModelKey)
	if err != nil {
		return nil, err
	}
	if !found || !row.Enabled {
		return nil, kernel.BadRequest("指定的模型不存在")
	}
	if !channelssvc.RouteMatchesCapability(row.Capability, req.Intent.Capability) {
		return nil, kernel.BadRequest("模型能力与报价请求不匹配")
	}
	input := quoteInput(req.Intent, req.ModelKey)
	config, _ := input["config"].(map[string]any)
	if config == nil {
		config = map[string]any{}
		input["config"] = config
	}
	config["channelId"] = req.ChannelID
	taskType := "canvas_" + strings.ToLower(strings.TrimSpace(req.Intent.Capability))
	input, err = svc.admitSystemChannelModelSelection(store, userID, input, taskType, req.Intent.Operation)
	if err != nil {
		return nil, err
	}
	input["mode"] = strings.ToLower(strings.TrimSpace(req.Intent.Capability))
	if operation := strings.TrimSpace(req.Intent.Operation); operation != "" {
		input["operation"] = operation
	}
	if err := svc.ValidateTaskCapability(store, input); err != nil {
		return nil, err
	}
	admittedConfig, _ := input["config"].(map[string]any)
	admittedIntent := channelssvc.ModelRequestIntentFromTaskInput(input, taskType, req.Intent.Operation)
	if admittedIntent.Capability == "" {
		admittedIntent.Capability = req.Intent.Capability
	}
	admittedIntent.Inputs = req.Intent.Inputs
	admittedIntent.ReferenceVideoDurationsMs = req.Intent.ReferenceVideoDurationsMs
	quoteReq := quotePriceRequestFromConfig(userID, admittedIntent, admittedConfig)
	quoteReq.ChannelID = row.ChannelID
	quoteReq.ModelKey = row.ModelKey
	quoteReq.PriceTierID = taskConfigString(admittedConfig, "priceTierId")
	if err := requireVideoQuoteQuantity(admittedIntent, quoteReq); err != nil {
		return nil, err
	}
	quoted, err := svc.QuoteChannelPrice(store, quoteReq)
	if err != nil {
		return nil, err
	}
	return quoted, nil
}

// QuoteLogicalModel 将逻辑模型解析为供应线路后，执行与真实下单一致的模型能力准入与默认值补全，
// 再按对应价档/统一定价规则计算报价（不预留积分）。
func (svc Service) QuoteLogicalModel(userID string, logicalModelID string, intent channelssvc.ModelRequestIntent) (*channelssvc.ModelQuote, error) {
	store := svc.store
	if err := channelssvc.ValidateQuoteIntent(intent); err != nil {
		return nil, err
	}
	access, err := svc.userGroupAccess(userID)
	if err != nil {
		return nil, kernel.BadRequest("用户不存在")
	}
	routed, err := svc.resolveLogicalModel(access, logicalModelID, intent, "", nil)
	if err != nil {
		return nil, err
	}
	// 复用规范 quoteInput，完整保留 referenceImages/referenceVideos（含 durationMs）/referenceAudios，
	// 保证后续视频处理准入与 ValidateTaskCapability 校验与实际下单 100% 一致。
	quoteIntent := routed.Intent
	quoteIntent.Inputs = intent.Inputs
	quoteIntent.ReferenceVideoDurationsMs = append([]int64(nil), intent.ReferenceVideoDurationsMs...)
	input := quoteInput(quoteIntent, routed.ChannelModel.ModelKey)
	capability := strings.ToLower(strings.TrimSpace(routed.Intent.Capability))
	if capability != "" {
		input["mode"] = capability
	}
	if operation := strings.TrimSpace(routed.Intent.Operation); operation != "" {
		input["operation"] = operation
	}
	seedQuoteVideoProcessingOptions(input, routed.ChannelModel.Protocol, quoteIntent.Options)
	input = applyRoutedProviderSelection(input, routed)
	taskType := "canvas_" + capability
	// 恢复模型能力准入、默认值补全、视频处理时长/帧率推导与价档重选，统一价允许仅配成本价档的供应线路。
	input, err = svc.admitChannelModelSelectionWithPolicy(store, userID, input, taskType, routed.Intent.Operation, routed.LogicalModel.PricePolicy)
	if err != nil {
		return nil, err
	}
	if capability != "" {
		input["mode"] = capability
	}
	if operation := strings.TrimSpace(routed.Intent.Operation); operation != "" {
		input["operation"] = operation
	}
	if err := svc.ValidateTaskCapability(store, input); err != nil {
		return nil, err
	}
	config, _ := input["config"].(map[string]any)
	admittedIntent := channelssvc.ModelRequestIntentFromTaskInput(input, taskType, routed.Intent.Operation)
	if admittedIntent.Capability == "" {
		admittedIntent.Capability = routed.Intent.Capability
	}
	// 报价用量必须沿用原始意图的输入素材数量与参考视频时长，不因路由配置写回而丢失。
	admittedIntent.Inputs = intent.Inputs
	admittedIntent.ReferenceVideoDurationsMs = append([]int64(nil), intent.ReferenceVideoDurationsMs...)
	quoteReq := quotePriceRequestFromConfig(userID, admittedIntent, config)
	quoteReq.ChannelID = routed.ChannelModel.ChannelID
	quoteReq.ModelKey = routed.ChannelModel.ModelKey
	quoteReq.PriceTierID = taskConfigString(config, "priceTierId")
	quoteReq.LogicalModelID = routed.LogicalModel.ID
	quoteReq.PricePolicy = routed.LogicalModel.PricePolicy
	if err := requireVideoQuoteQuantity(admittedIntent, quoteReq); err != nil {
		return nil, err
	}
	quoted, err := svc.QuoteChannelPrice(store, quoteReq)
	if err != nil {
		return nil, err
	}
	quoted.LogicalModelID = routed.LogicalModel.ID
	quoted.LogicalModelRevisionID = routed.Revision.ID
	quoted.LogicalModelCode = routed.LogicalModel.Code
	if strings.TrimSpace(quoted.PricePolicy) == "" {
		quoted.PricePolicy = "channel"
	}
	return quoted, nil
}

// seedQuoteVideoProcessingOptions 将报价意图中传递的视频处理参数（fps/fpsBand/bitrate 等）
// 写入当前协议的 providerOptions 命名空间，供 ApplyVideoProcessingAdmission 推导计费档位。
func seedQuoteVideoProcessingOptions(input map[string]any, protocolID string, options map[string]any) {
	protocolID = strings.TrimSpace(protocolID)
	if input == nil || protocolID == "" || len(options) == 0 {
		return
	}
	picked := map[string]any{}
	for _, key := range []string{"fps", "fpsBand", "bitrate_level", "bitrate"} {
		if value, exists := options[key]; exists && value != nil && strings.TrimSpace(fmt.Sprint(value)) != "" {
			picked[key] = value
		}
	}
	if len(picked) == 0 {
		return
	}
	metadata, _ := input["metadata"].(map[string]any)
	if metadata == nil {
		metadata = map[string]any{}
		input["metadata"] = metadata
	}
	providerOptions, _ := metadata["providerOptions"].(map[string]any)
	if providerOptions == nil {
		providerOptions = map[string]any{}
		metadata["providerOptions"] = providerOptions
	}
	scoped, _ := providerOptions[protocolID].(map[string]any)
	if scoped == nil {
		scoped = map[string]any{}
		providerOptions[protocolID] = scoped
	}
	for key, value := range picked {
		if _, exists := scoped[key]; !exists {
			scoped[key] = value
		}
	}
}

func microToCredits(micro int64) float64 {
	return float64(micro) / float64(creditsScale)
}

func requireVideoQuoteQuantity(intent channelssvc.ModelRequestIntent, req QuotePriceRequest) error {
	if strings.EqualFold(intent.Capability, "video") && billingrules.RequestedBusinessQuantity("video", req.AdmittedConfig, nil) <= 0 {
		return kernel.BadRequest("缺少视频时长（videoSeconds）")
	}
	return nil
}

func quotePriceRequestFromConfig(userID string, intent channelssvc.ModelRequestIntent, admittedConfig map[string]any) QuotePriceRequest {
	return QuotePriceRequest{
		UserID:         userID,
		Intent:         intent,
		AdmittedConfig: admittedConfig,
	}
}

// quoteInput 与生成任务 QuoteInput 保持一致：把意图转换为选模输入。
func quoteInput(intent channelssvc.ModelRequestIntent, modelKey string) map[string]any {
	config := make(map[string]any, len(intent.Options)+1)
	for key, value := range intent.Options {
		if channelssvc.IsCapabilityOptionFor(intent.Capability, key) {
			config[key] = channelssvc.NormalizedScalar(value)
		} else {
			config[key] = value
		}
	}
	config["model"] = modelKey
	input := map[string]any{"mode": intent.Capability, "config": config}
	for kind, key := range map[string]string{"image": "referenceImages", "video": "referenceVideos", "audio": "referenceAudios"} {
		if count := intent.Inputs[kind]; count > 0 {
			references := make([]any, count)
			if kind == "video" && len(intent.ReferenceVideoDurationsMs) == count {
				for index, duration := range intent.ReferenceVideoDurationsMs {
					references[index] = map[string]any{"durationMs": duration}
				}
			}
			input[key] = references
		}
	}
	return input
}

func applyRoutedProviderSelection(input map[string]any, routed *channelssvc.RoutedModel) map[string]any {
	if input == nil {
		input = map[string]any{}
	}
	config, _ := input["config"].(map[string]any)
	nextConfig := make(map[string]any, len(config)+8)
	for key, value := range config {
		switch key {
		case "channelId", "channelModelKey", "priceTierId", "providerModelKey", "apiFormat", "interfaceType", "baseUrl", "apiKey", "secretKey", "headers", "model", "capabilityConfig":
			continue
		default:
			nextConfig[key] = value
		}
	}
	for key, value := range routed.Defaults {
		canonical := channelssvc.CanonicalModelOptionName(routed.Intent.Capability, key)
		if !channelssvc.IsProviderCapabilityOption(canonical) {
			continue
		}
		if existing, exists := nextConfig[canonical]; !exists || existing == nil || strings.TrimSpace(fmt.Sprint(existing)) == "" {
			nextConfig[canonical] = providerConfigOptionValue(value)
		}
	}
	if options, ok := input["capabilityOptions"].(map[string]any); ok {
		for key, value := range options {
			canonical := channelssvc.CanonicalModelOptionName(routed.Intent.Capability, key)
			if channelssvc.IsProviderCapabilityOption(canonical) {
				nextConfig[canonical] = providerConfigOptionValue(value)
			}
		}
	}
	nextConfig["channelId"] = routed.ChannelModel.ChannelID
	nextConfig["model"] = routed.ChannelModel.ModelKey
	nextConfig["interfaceType"] = strings.TrimSpace(routed.ChannelModel.Protocol)
	nextConfig["protocolRelease"] = routed.ChannelModel.ProtocolRelease
	nextConfig["priceRevision"] = routed.ChannelModel.PriceVersion
	nextConfig["profileRevision"] = routed.ChannelModel.CapabilityVersion
	providerModelKey := routed.ChannelModel.ProviderModelKey
	if routed.PriceTier != nil {
		nextConfig["priceTierId"] = routed.PriceTier.ID
		providerModelKey = kernel.FirstNonBlankRaw(routed.PriceTier.ProviderModelKey, providerModelKey)
	}
	nextConfig["providerModelKey"] = kernel.FirstNonBlankRaw(providerModelKey, routed.ChannelModel.ModelKey)
	if routed.Intent.Capability == "image" && routed.CapabilitySpec.ImageParameters != nil {
		nextConfig["imageParameters"] = maps.Clone(routed.Intent.Options)
		for _, key := range []string{"size", "quality", "imageResolution", "transparentBackground", "count"} {
			delete(nextConfig, key)
			if value, exists := routed.Intent.Options[key]; exists {
				nextConfig[key] = providerConfigOptionValue(value)
			}
		}
	}
	input["config"] = nextConfig
	return input
}

func providerConfigOptionValue(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case json.Number:
		return typed.String()
	default:
		return fmt.Sprint(value)
	}
}

func taskConfigString(config map[string]any, key string) string {
	if config == nil {
		return ""
	}
	raw, ok := config[key]
	if !ok || raw == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(raw))
}

func generationInputForBilling(config map[string]any) map[string]any {
	out := map[string]any{}
	for key, value := range config {
		switch key {
		case "channelId", "channelModelKey", "model", "interfaceType", "apiKey", "secretKey", "baseUrl", "headers", "apiFormat", "providerModelKey", "capabilityConfig", "priceTierId", "protocolRelease", "priceRevision", "profileRevision":
			continue
		default:
			out[key] = value
		}
	}
	return out
}
