package service

import (
	"encoding/json"
	"strings"

	"mfncanvas/internal/generation"
	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

// canvasTextInputWantsStream 默认开流式；仅 textOptions.stream===false 时同步返回全文。
func canvasTextInputWantsStream(input map[string]any) bool {
	if input == nil {
		return true
	}
	options, _ := input["textOptions"].(map[string]any)
	if options == nil {
		return true
	}
	raw, ok := options["stream"]
	if !ok || raw == nil {
		return true
	}
	switch typed := raw.(type) {
	case bool:
		return typed
	case string:
		text := strings.ToLower(strings.TrimSpace(typed))
		return text != "false" && text != "0"
	default:
		return true
	}
}

// ensureTaskInputConfig 保证 input.config 存在，供选模三分叉读取。
func ensureTaskInputConfig(input *map[string]any) {
	if input == nil {
		return
	}
	if *input == nil {
		*input = map[string]any{}
	}
	if _, ok := (*input)["config"].(map[string]any); ok {
		return
	}
	(*input)["config"] = map[string]any{}
}

// requireCustomChannelsForTaskInput 自定义渠道：站点开关 + 用户本地直连权限。
func requireCustomChannelsForTaskInput(actor model.AuthUser, input map[string]any) error {
	if !taskInputUsesCustomChannel(input) {
		return nil
	}
	enabled, err := FeatureEnabled(FeatureCustomChannels)
	if err != nil {
		return err
	}
	if !enabled {
		return BadAuthRequest("自定义渠道未开放")
	}
	if !UserCanUseLocalModelChannel(actor) {
		return BadAuthRequest(MsgLocalChannelDenied)
	}
	return nil
}

// resolveCreateTaskChannelModel 在选模之后解析可执行渠道与渠道模型行。
// custom=true 时渠道凭证来自 input.config，不计系统供应图。
func resolveCreateTaskChannelModel(actor model.AuthUser, input map[string]any, routed *RoutedChannelSelection, mode string) (model.ModelChannel, model.ChannelModel, bool, error) {
	if routed != nil {
		row := routed.ChannelModel
		if strings.ToLower(strings.TrimSpace(row.Capability)) != mode && strings.ToLower(strings.TrimSpace(row.Capability)) != "workflow" {
			return model.ModelChannel{}, model.ChannelModel{}, false, BadAuthRequest("模型能力与任务类型不匹配")
		}
		return routed.Channel, row, false, nil
	}
	if taskInputUsesCustomChannel(input) {
		channel, row, err := customChannelModelFromInput(input, mode)
		if err != nil {
			return model.ModelChannel{}, model.ChannelModel{}, false, err
		}
		_ = actor
		return channel, row, true, nil
	}
	config, _ := input["config"].(map[string]any)
	channelID := taskConfigString(config, "channelId")
	modelKey := strings.TrimPrefix(firstNonEmpty(taskConfigString(config, "model"), taskConfigString(config, "channelModelKey")), "models/")
	if channelID == "" || modelKey == "" {
		return model.ModelChannel{}, model.ChannelModel{}, false, BadAuthRequest("必须指定系统渠道和模型")
	}
	channel, found, err := repository.GetModelChannel(channelID)
	if err != nil {
		return model.ModelChannel{}, model.ChannelModel{}, false, err
	}
	if !found || !channel.Enabled {
		return model.ModelChannel{}, model.ChannelModel{}, false, BadAuthRequest("指定的渠道不可用")
	}
	row, found, err := repository.GetChannelModel(channel.ID, modelKey)
	if err != nil {
		return model.ModelChannel{}, model.ChannelModel{}, false, err
	}
	if !found || !row.Enabled {
		return model.ModelChannel{}, model.ChannelModel{}, false, BadAuthRequest("渠道模型未启用")
	}
	if strings.ToLower(strings.TrimSpace(row.Capability)) != mode {
		return model.ModelChannel{}, model.ChannelModel{}, false, BadAuthRequest("模型能力与任务类型不匹配")
	}
	return channel, row, false, nil
}

// matchUserLocalChannelID 用 baseUrl（及可选 model）回查用户偏好里的本地渠道 ID，供视频轮询取密钥。
func matchUserLocalChannelID(userID, baseURL, modelKey string) string {
	userID = strings.TrimSpace(userID)
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	modelKey = strings.TrimSpace(modelKey)
	if userID == "" || baseURL == "" {
		return ""
	}
	config, ok, err := repository.GetUserConfig(userID)
	if err != nil || !ok || strings.TrimSpace(config.ModelConfig) == "" {
		return ""
	}
	for _, channel := range parseUserLocalChannels(config.ModelConfig) {
		if strings.TrimRight(strings.TrimSpace(channel.BaseURL), "/") != baseURL {
			continue
		}
		models := userLocalChannelModels(channel.Models)
		if modelKey != "" && len(models) > 0 && !userLocalChannelHasModel(models, modelKey) {
			continue
		}
		if id := strings.TrimSpace(channel.ID); id != "" {
			return id
		}
	}
	return ""
}

func customChannelModelFromInput(input map[string]any, mode string) (model.ModelChannel, model.ChannelModel, error) {
	config, ok := input["config"].(map[string]any)
	if !ok {
		return model.ModelChannel{}, model.ChannelModel{}, BadAuthRequest("缺少模型配置")
	}
	baseURL := taskConfigString(config, "baseUrl")
	apiKey := taskConfigString(config, "apiKey")
	modelKey := strings.TrimPrefix(firstNonEmpty(taskConfigString(config, "model"), taskConfigString(config, "channelModelKey")), "models/")
	protocol := firstNonEmpty(taskConfigString(config, "interfaceType"), taskConfigString(config, "protocol"))
	if baseURL == "" || apiKey == "" {
		return model.ModelChannel{}, model.ChannelModel{}, BadAuthRequest("本地渠道配置不完整")
	}
	if modelKey == "" {
		return model.ModelChannel{}, model.ChannelModel{}, BadAuthRequest("缺少模型名称")
	}
	if protocol == "" {
		return model.ModelChannel{}, model.ChannelModel{}, BadAuthRequest("模型未绑定请求协议")
	}
	allowed := userCustomChannelProtocolSet()
	if _, ok := allowed[protocol]; !ok {
		return model.ModelChannel{}, model.ChannelModel{}, BadAuthRequest("协议不在用户渠道目录内：" + protocol)
	}
	if IsWorkflowProviderProtocol(protocol) {
		return model.ModelChannel{}, model.ChannelModel{}, BadAuthRequest("自定义渠道不支持工作流协议")
	}
	okDecl, err := IsDeclarativeProtocol(protocol)
	if err != nil {
		return model.ModelChannel{}, model.ChannelModel{}, err
	}
	if !okDecl {
		return model.ModelChannel{}, model.ChannelModel{}, BadAuthRequest("模型协议不可执行")
	}
	apiFormat := taskConfigString(config, "apiFormat")
	if apiFormat == "" {
		apiFormat = "openai"
	}
	channel := model.ModelChannel{
		ID:        "custom",
		APIFormat: normalizeChannelAPIFormat(apiFormat),
		Name:      "自定义渠道",
		BaseURL:   baseURL,
		APIKey:    apiKey,
		Enabled:   true,
		Timeout:   600,
	}
	if secret := taskConfigString(config, "secretKey"); secret != "" {
		// SecretKey 字段若模型有则写入；当前 ModelChannel 用 APIKey 为主。
		_ = secret
	}
	capJSON := ""
	if raw := customCapabilityConfigJSON(input); len(raw) > 0 {
		capJSON = string(raw)
	} else if cfg := generation.DefaultModelCapabilityConfigForProtocol(protocol, mode, modelKey); cfg != nil {
		if encoded, marshalErr := json.Marshal(cfg); marshalErr == nil {
			capJSON = string(encoded)
		}
	}
	row := model.ChannelModel{
		ChannelID:            channel.ID,
		ModelKey:             modelKey,
		ProviderModelKey:     modelKey,
		DisplayName:          modelKey,
		Capability:           mode,
		Protocol:             protocol,
		Enabled:              true,
		CapabilityConfigJSON: capJSON,
	}
	return channel, row, nil
}

func customCapabilityConfigJSON(input map[string]any) []byte {
	config, ok := input["config"].(map[string]any)
	if !ok {
		return nil
	}
	raw, ok := config["capabilityConfig"]
	if !ok || raw == nil {
		return nil
	}
	switch typed := raw.(type) {
	case json.RawMessage:
		return typed
	case []byte:
		return typed
	case string:
		if strings.TrimSpace(typed) == "" {
			return nil
		}
		return []byte(typed)
	default:
		encoded, err := json.Marshal(typed)
		if err != nil {
			return nil
		}
		return encoded
	}
}

// generationInputForBilling 计费用量读创作字段：优先 input 顶层，其次合并 config 中的创作参数。
func generationInputForBilling(input map[string]any) map[string]any {
	out := map[string]any{}
	for key, value := range input {
		if key == "config" {
			continue
		}
		out[key] = value
	}
	config, _ := input["config"].(map[string]any)
	for key, value := range config {
		switch key {
		case "channelId", "channelModelKey", "model", "interfaceType", "protocol", "apiKey", "secretKey", "baseUrl", "headers", "apiFormat", "providerModelKey", "capabilityConfig", "priceTierId":
			continue
		default:
			if _, exists := out[key]; !exists {
				out[key] = value
			}
		}
	}
	return out
}
