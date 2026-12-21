package application

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsvc "mfncanvas/internal/modules/channels/service"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	generationsvc "mfncanvas/internal/modules/generation/service"
	settingssvc "mfncanvas/internal/modules/settings/service"
	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/secret"
	taskstate "mfncanvas/internal/shared/taskstate"
)

func prepareVideoDraftTask(store *gorm.DB, actor Actor, req *generationsvc.CreateTaskRequest, input map[string]any) error {
	metadata, _ := input["metadata"].(map[string]any)
	if metadata == nil {
		metadata = map[string]any{}
		input["metadata"] = metadata
	}
	delete(metadata, "videoDraftProviderTaskId")
	delete(metadata, "videoDraftRouteId")
	sourceID := strings.TrimSpace(fmt.Sprint(metadata["videoDraftSourceTaskId"]))
	if sourceID == "<nil>" {
		sourceID = ""
	}
	creating, _ := metadata["videoDraft"].(bool)
	if !creating && sourceID == "" {
		return nil
	}
	projectID := strings.TrimSpace(req.SourceID)
	taskType := strings.TrimSpace(req.Type)
	mode := strings.TrimSpace(fmt.Sprint(input["mode"]))
	if (taskType != "canvas_video" && taskType != "video") || mode != "video" || projectID == "" || (creating && sourceID != "") || taskInputUsesWorkflowProvider(input) {
		return settingssvc.BadRequest("视频样片请求无效")
	}
	if creating {
		return nil
	}
	source, found, err := generationrepository.NewStore(store).GetTaskForUser(actor.ID, sourceID)
	if err != nil {
		return err
	}
	if !found || (source.Type != "canvas_video" && source.Type != "video") || source.Status != taskstate.TaskStatusSucceeded || source.ProjectID != projectID || strings.TrimSpace(source.ProviderRequestID) == "" {
		return settingssvc.BadRequest("找不到当前画布中已完成的样片任务")
	}
	var originalFields map[string]any
	if json.Unmarshal([]byte(source.InputJSON), &originalFields) != nil || strings.TrimSpace(fmt.Sprint(originalFields["mode"])) != "video" {
		return settingssvc.BadRequest("原样片任务数据无效")
	}
	originalMetadata, _ := originalFields["metadata"].(map[string]any)
	if draft, _ := originalMetadata["videoDraft"].(bool); !draft {
		return settingssvc.BadRequest("原任务没有使用当前协议创建样片，请重新生成样片")
	}
	config, _ := input["config"].(map[string]any)
	originalConfig, _ := originalFields["config"].(map[string]any)
	if config == nil || originalConfig == nil {
		return channelsvc.InvalidModelSelection("缺少模型配置")
	}
	for _, key := range []string{"size", "videoSeconds", "videoGenerateAudio", "videoWatermark"} {
		delete(config, key)
		if value, ok := originalConfig[key]; ok {
			config[key] = value
		}
	}
	delete(input, "capabilityOptions")
	for _, key := range []string{"referenceImages", "referenceVideos", "referenceAudios"} {
		delete(input, key)
		if items, exists := originalFields[key]; exists {
			input[key] = items
		}
	}
	if source.Operation != "" {
		req.Operation = source.Operation
	}
	metadata["videoEditOperation"] = source.Operation
	metadata["videoDraftProviderTaskId"] = source.ProviderRequestID
	metadata["videoDraftRouteId"] = source.RouteID
	return nil
}

func (svc Service) captureTaskProtocolBinding(store *gorm.DB, input map[string]any, selected *ChannelModel) (string, error) {
	if selected != nil && isWorkflowProviderProtocol(selected.Protocol) {
		return "", nil
	}
	config, _ := input["config"].(map[string]any)
	if taskInputUsesWorkflowProvider(input) || isWorkflowProviderProtocol(stringValueAny(config["interfaceType"])) {
		return "", nil
	}
	channelID := stringValueAny(config["channelId"])
	if channelID == "" || channelID == "custom" {
		return "", nil
	}
	if selected == nil {
		modelKey := strings.TrimPrefix(stringValueAny(config["model"]), "models/")
		if svc.deps.Channels.GetChannelModel == nil {
			return "", errors.New("渠道查询能力未配置")
		}
		row, found, lookupErr := svc.deps.Channels.GetChannelModel(store, channelID, modelKey)
		if lookupErr != nil {
			return "", lookupErr
		}
		if !found {
			return "", channelsvc.InvalidModelSelection("指定的模型不存在")
		}
		selected = &row
	}
	if isWorkflowProviderProtocol(selected.Protocol) {
		return "", nil
	}
	providerID := strings.TrimSpace(selected.Protocol)
	priceRevision, hasPrice := generationsvc.ConfigRevision(config, "priceRevision")
	profileRevision, hasProfile := generationsvc.ConfigRevision(config, "profileRevision")
	if providerID != stringValueAny(config["interfaceType"]) || selected.ChannelID != channelID || selected.ProtocolRelease != stringValueAny(config["protocolRelease"]) || !hasPrice || !hasProfile || selected.PriceVersion != priceRevision || selected.CapabilityVersion != profileRevision {
		return "", channelsvc.InvalidModelSelection("模型配置已更新，请重新选择")
	}
	if svc.deps.Runtime.ProtocolRegistry == nil {
		return "", errors.New("协议注册表不可用")
	}
	registry, err := svc.deps.Runtime.ProtocolRegistry()
	if err != nil {
		return "", err
	}
	release, err := channelsvc.SelectModelRelease(registry, providerID, selected.ProtocolRelease)
	if err != nil || release.SHA256 == "" {
		return "", err
	}
	if svc.deps.Channels.GetModelChannel == nil {
		return "", errors.New("渠道查询能力未配置")
	}
	channel, found, err := svc.deps.Channels.GetModelChannel(store, channelID)
	if err != nil {
		return "", err
	}
	if !found || !channel.Enabled {
		return "", errors.New("系统渠道不存在或已停用")
	}
	connection, err := protocolConnectionRef(&channel)
	if err != nil {
		return "", err
	}
	binding := generationsvc.TaskProtocolBinding{
		PluginID: release.PluginID, Version: release.Version, Digest: release.SHA256, ProviderID: providerID,
		ChannelID: channelID, ChannelModelID: selected.ID, ConnectionRef: connection,
		UpstreamModel: stringValueAny(config["providerModelKey"]), ProfileModel: kernel.FirstNonBlankRaw(selected.ProviderModelKey, selected.ModelKey),
		Capability: selected.Capability, CapabilityConfig: selected.CapabilityConfigJSON,
		CapabilityVersion: selected.CapabilityVersion, PriceVersion: selected.PriceVersion,
	}
	raw, err := json.Marshal(binding)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func protocolConnectionRef(channel *channelsdto.ChannelRuntime) (string, error) {
	if channel == nil {
		return "", errors.New("缺少渠道")
	}
	secretKey, headersJSON := "", ""
	var payload bytes.Buffer
	if err := json.NewEncoder(&payload).Encode([]string{
		"model-protocol-connection",
		channel.ID,
		strings.TrimRight(strings.TrimSpace(channel.BaseURL), "/"),
		channel.APIKey,
		secretKey,
		headersJSON,
	}); err != nil {
		return "", err
	}
	return secret.HMAC("fingerprint-hmac", payload.Bytes())
}

func stringValueAny(value any) string {
	if value == nil {
		return ""
	}
	text := strings.TrimSpace(fmt.Sprint(value))
	if text == "<nil>" {
		return ""
	}
	return text
}

// referenceVideoUsageFromInput 从 create_task / 工作流 input 解析参考视频时长。
func referenceVideoUsageFromInput(input map[string]any) generationsvc.ReferenceVideoUsage {
	if input == nil {
		return generationsvc.ReferenceVideoUsage{}
	}
	raw, _ := input["referenceVideos"].([]any)
	if len(raw) == 0 {
		return generationsvc.ReferenceVideoUsage{}
	}
	return referenceVideoUsageFromSlice(raw)
}

// referenceVideoUsageFromTaskInput 优先读取任务顶层参考视频，其次回落到计费 config，避免丢掉参考素材。
func referenceVideoUsageFromTaskInput(input, billInput map[string]any) generationsvc.ReferenceVideoUsage {
	if usage := referenceVideoUsageFromInput(input); usage.Count > 0 {
		return usage
	}
	return referenceVideoUsageFromInput(billInput)
}

func countTaskBillingImageInputs(input map[string]any) int64 {
	if input == nil {
		return 0
	}
	count := int64(0)
	switch images := input["referenceImages"].(type) {
	case []any:
		count += int64(len(images))
	}
	if mask, ok := input["mask"]; ok && mask != nil {
		if text, isString := mask.(string); !isString || strings.TrimSpace(text) != "" {
			count++
		}
	}
	if count > 0 {
		return count
	}
	return generationsvc.CountBillingImageInputs(input)
}

func referenceVideoUsageFromSlice(raw []any) generationsvc.ReferenceVideoUsage {
	if len(raw) == 0 {
		return generationsvc.ReferenceVideoUsage{}
	}
	usage := generationsvc.ReferenceVideoUsage{Count: int64(len(raw)), AllDurationsKnown: true}
	var totalMs int64
	for _, item := range raw {
		media, _ := item.(map[string]any)
		ms := int64(0)
		if media != nil {
			if v, ok := media["durationMs"]; ok {
				if parsed, err := strconv.ParseInt(strings.TrimSpace(fmt.Sprint(v)), 10, 64); err == nil && parsed > 0 {
					ms = parsed
				}
			}
		}
		if ms <= 0 {
			usage.AllDurationsKnown = false
			continue
		}
		if ms > math.MaxInt64-totalMs {
			// 时长累加溢出视为证据不可用，由计费准入拒绝开启参考视频计费，禁止静默回绕。
			usage.AllDurationsKnown = false
			continue
		}
		totalMs += ms
	}
	if usage.AllDurationsKnown {
		if totalMs > math.MaxInt64-999 {
			usage.AllDurationsKnown = false
		} else {
			usage.Seconds = (totalMs + 999) / 1000
		}
	}
	return usage
}
