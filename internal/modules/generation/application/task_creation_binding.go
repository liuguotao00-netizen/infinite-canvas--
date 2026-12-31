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
	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/secret"
	billingrules "mfncanvas/internal/shared/billingrules"
	"mfncanvas/internal/shared/protocol"
	taskstate "mfncanvas/internal/shared/taskstate"
)

func prepareVideoDraftTask(store *gorm.DB, actor Actor, req *generationsvc.CreateTaskRequest, input map[string]any) (*generationsvc.TaskProtocolBinding, string, error) {
	metadata, _ := input["metadata"].(map[string]any)
	if metadata == nil {
		metadata = map[string]any{}
		input["metadata"] = metadata
	}
	if err := channelsvc.ValidateVideoProviderOptions(metadata); err != nil {
		return nil, "", err
	}
	delete(metadata, "videoDraftProviderTaskId")
	delete(metadata, "videoDraftRouteId")
	draft, err := channelsvc.ParseVideoDraftMetadata(metadata)
	if err != nil {
		return nil, "", err
	}
	if draft == nil {
		delete(metadata, "videoDraftReferenceOnly")
		return nil, "", nil
	}
	creating := draft.Create
	sourceID := strings.TrimSpace(draft.TaskID)
	projectID := strings.TrimSpace(req.SourceID)
	taskType := strings.TrimSpace(req.Type)
	mode := strings.TrimSpace(fmt.Sprint(input["mode"]))
	if (taskType != "canvas_video" && taskType != "video") || mode != "video" || projectID == "" || (creating && sourceID != "") || taskInputUsesWorkflowProvider(input) {
		return nil, "", kernel.BadRequest("视频样片请求无效")
	}
	if creating {
		// 创建样片清理旧 capabilityOptions 中残留的 UI 分辨率（如 1080p），避免污染选路与价档绑定；
		// 同时保留调用方仅放在 capabilityOptions 中的非 vquality 创作选项。
		if options, ok := input["capabilityOptions"].(map[string]any); ok {
			config, _ := input["config"].(map[string]any)
			if config == nil {
				config = map[string]any{}
				input["config"] = config
			}
			for key, value := range options {
				canonical := channelsvc.CanonicalModelOptionName("video", key)
				if canonical == "vquality" || !channelsvc.IsCapabilityOptionFor("video", canonical) {
					continue
				}
				if existing, exists := config[canonical]; !exists || existing == nil || strings.TrimSpace(fmt.Sprint(existing)) == "" {
					config[canonical] = value
				}
			}
		}
		delete(input, "capabilityOptions")
		if refOnly, ok := metadata["videoDraftReferenceOnly"].(bool); ok && refOnly {
			metadata["videoDraftReferenceOnly"] = true
		} else {
			delete(metadata, "videoDraftReferenceOnly")
		}
		return nil, "", nil
	}
	delete(metadata, "videoDraft")
	delete(metadata, "videoDraftReferenceOnly")
	source, found, err := generationrepository.NewStore(store).GetTaskForUser(actor.ID, sourceID)
	if err != nil {
		return nil, "", err
	}
	if !found || (source.Type != "canvas_video" && source.Type != "video") || source.Status != taskstate.TaskStatusSucceeded || source.ProjectID != projectID || strings.TrimSpace(source.ProviderRequestID) == "" {
		return nil, "", kernel.BadRequest("找不到当前画布中已完成的样片任务")
	}
	var originalFields map[string]any
	if json.Unmarshal([]byte(source.InputJSON), &originalFields) != nil || strings.TrimSpace(fmt.Sprint(originalFields["mode"])) != "video" {
		return nil, "", kernel.BadRequest("原样片任务数据无效")
	}
	originalMetadata, _ := originalFields["metadata"].(map[string]any)
	if draft, _ := originalMetadata["videoDraft"].(bool); !draft {
		return nil, "", kernel.BadRequest("原任务没有使用当前协议创建样片，请重新生成样片")
	}
	binding, err := generationsvc.DecodeTaskProtocolBinding(source.ProtocolBindingJSON)
	if err != nil {
		return nil, "", kernel.BadRequest("原样片缺少渠道和协议版本记录")
	}
	sourceLogicalID := strings.TrimSpace(source.LogicalModelID)
	if sourceLogicalID != strings.TrimSpace(req.LogicalModelID) {
		return nil, "", kernel.BadRequest("生成成片必须使用原样片的模型")
	}
	sourceRouteID := strings.TrimSpace(source.RouteID)
	if sourceLogicalID != "" && sourceRouteID == "" {
		return nil, "", kernel.BadRequest("原样片缺少路由记录，请重新生成样片")
	}
	config, _ := input["config"].(map[string]any)
	originalConfig, _ := originalFields["config"].(map[string]any)
	if config == nil || originalConfig == nil {
		return nil, "", channelsvc.InvalidModelSelection("缺少模型配置")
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
	metadata["videoDraftProviderTaskId"] = strings.TrimSpace(source.ProviderRequestID)
	metadata["videoDraftRouteId"] = sourceRouteID
	return &binding, strings.TrimSpace(source.ChannelKeyID), nil
}

// requireSameVideoDraftBinding 强校验升成片任务与原样片任务的渠道、渠道模型、协议摘要、连接凭据及上游模型完全一致，
// 防止跨渠道、更换模型或修改协议版本后拿失效的 providerRequestId 误提交扣费。
func requireSameVideoDraftBinding(original generationsvc.TaskProtocolBinding, currentJSON string) error {
	current, err := generationsvc.DecodeTaskProtocolBinding(currentJSON)
	if err != nil || !sameVideoDraftBinding(original, current) {
		return channelsvc.InvalidModelSelection("原样片的渠道、模型或协议版本已变化，请重新生成样片")
	}
	return nil
}

func sameVideoDraftBinding(original, current generationsvc.TaskProtocolBinding) bool {
	return current.ChannelID == original.ChannelID &&
		current.ChannelModelID == original.ChannelModelID &&
		current.ProviderID == original.ProviderID &&
		current.Digest == original.Digest &&
		current.ConnectionRef == original.ConnectionRef &&
		current.UpstreamModel == original.UpstreamModel
}

func (svc Service) captureTaskProtocolBinding(store *gorm.DB, input map[string]any, selected *ChannelModel) (string, error) {
	binding, _, hasBinding, err := svc.captureTaskProtocolBindingStruct(store, input, nil, selected)
	if err != nil || !hasBinding {
		return "", err
	}
	raw, err := json.Marshal(binding)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// captureTaskProtocolBindingStruct 构造结构化协议发行包绑定并同时返回已选中的发行包注册表：
// 调用方若已加载 channel 与 selected，直接传入即可完全避免重复查库与 JSON 序列化往返。
func (svc Service) captureTaskProtocolBindingStruct(store *gorm.DB, input map[string]any, preloadedChannel *channelsdto.ChannelRuntime, selected *ChannelModel) (generationsvc.TaskProtocolBinding, *protocol.Registry, bool, error) {
	if selected != nil && isWorkflowProviderProtocol(selected.Protocol) {
		return generationsvc.TaskProtocolBinding{}, nil, false, nil
	}
	config, _ := input["config"].(map[string]any)
	if taskInputUsesWorkflowProvider(input) || isWorkflowProviderProtocol(stringValueAny(config["interfaceType"])) {
		return generationsvc.TaskProtocolBinding{}, nil, false, nil
	}
	channelID := stringValueAny(config["channelId"])
	if channelID == "" || channelID == "custom" {
		return generationsvc.TaskProtocolBinding{}, nil, false, nil
	}
	if selected == nil {
		modelKey := strings.TrimPrefix(stringValueAny(config["model"]), "models/")
		if svc.deps.Channels.GetChannelModel == nil {
			return generationsvc.TaskProtocolBinding{}, nil, false, errors.New("渠道查询能力未配置")
		}
		row, found, lookupErr := svc.deps.Channels.GetChannelModel(store, channelID, modelKey)
		if lookupErr != nil {
			return generationsvc.TaskProtocolBinding{}, nil, false, lookupErr
		}
		if !found {
			return generationsvc.TaskProtocolBinding{}, nil, false, channelsvc.InvalidModelSelection("指定的模型不存在")
		}
		selected = &row
	}
	if isWorkflowProviderProtocol(selected.Protocol) {
		return generationsvc.TaskProtocolBinding{}, nil, false, nil
	}
	providerID := strings.TrimSpace(selected.Protocol)
	priceRevision, hasPrice := generationsvc.ConfigRevision(config, "priceRevision")
	profileRevision, hasProfile := generationsvc.ConfigRevision(config, "profileRevision")
	if providerID != stringValueAny(config["interfaceType"]) || selected.ChannelID != channelID || selected.ProtocolRelease != stringValueAny(config["protocolRelease"]) || !hasPrice || !hasProfile || selected.PriceVersion != priceRevision || selected.CapabilityVersion != profileRevision {
		return generationsvc.TaskProtocolBinding{}, nil, false, channelsvc.InvalidModelSelection("模型配置已更新，请重新选择")
	}
	if svc.deps.Runtime.ProtocolRegistry == nil {
		return generationsvc.TaskProtocolBinding{}, nil, false, errors.New("协议注册表不可用")
	}
	registry, err := svc.deps.Runtime.ProtocolRegistry()
	if err != nil {
		return generationsvc.TaskProtocolBinding{}, nil, false, err
	}
	release, err := channelsvc.SelectModelRelease(registry, providerID, selected.ProtocolRelease)
	if err != nil || release.SHA256 == "" {
		return generationsvc.TaskProtocolBinding{}, nil, false, err
	}
	var channel channelsdto.ChannelRuntime
	if preloadedChannel != nil && strings.TrimSpace(preloadedChannel.ID) == channelID {
		channel = *preloadedChannel
	} else {
		if svc.deps.Channels.GetModelChannel == nil {
			return generationsvc.TaskProtocolBinding{}, nil, false, errors.New("渠道查询能力未配置")
		}
		loaded, found, loadErr := svc.deps.Channels.GetModelChannel(store, channelID)
		if loadErr != nil {
			return generationsvc.TaskProtocolBinding{}, nil, false, loadErr
		}
		if !found || !loaded.Enabled {
			return generationsvc.TaskProtocolBinding{}, nil, false, errors.New("系统渠道不存在或已停用")
		}
		channel = loaded
	}
	connection, err := protocolConnectionRef(&channel)
	if err != nil {
		return generationsvc.TaskProtocolBinding{}, nil, false, err
	}
	binding := generationsvc.TaskProtocolBinding{
		PluginID: release.PluginID, Version: release.Version, Digest: release.SHA256, ProviderID: providerID,
		ChannelID: channelID, ChannelModelID: selected.ID, ConnectionRef: connection,
		UpstreamModel: stringValueAny(config["providerModelKey"]), ProfileModel: kernel.FirstNonBlankRaw(selected.ProviderModelKey, selected.ModelKey),
		Capability: selected.Capability, CapabilityConfig: selected.CapabilityConfigJSON,
		CapabilityVersion: selected.CapabilityVersion, PriceVersion: selected.PriceVersion,
	}
	return binding, release.Registry, true, nil
}

// protocolConnectionRef 仅编码渠道连接身份（channel.ID + 规范化 BaseURL），不纳入单把 APIKey：
// 多 Key 池场景下建单阶段尚未选出单 Key，单 Key 粘性由 tasks.channel_key_id 权威承载，
// 避免建单快照与 Worker 选出不同池内 Key 导致误报“原任务的渠道地址或凭据已更换”。
func protocolConnectionRef(channel *channelsdto.ChannelRuntime) (string, error) {
	if channel == nil {
		return "", errors.New("缺少渠道")
	}
	var payload bytes.Buffer
	if err := json.NewEncoder(&payload).Encode([]string{
		"model-protocol-connection",
		channel.ID,
		strings.TrimRight(strings.TrimSpace(channel.BaseURL), "/"),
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

func referenceVideoUsageFromSlice(raw []any) generationsvc.ReferenceVideoUsage {
	if len(raw) == 0 {
		return generationsvc.ReferenceVideoUsage{}
	}
	usage := generationsvc.ReferenceVideoUsage{Count: int64(len(raw)), AllDurationsKnown: true}
	// 与渠道报价 referenceVideoSecondsFromIntent 一致：逐段毫秒向上取整为秒后求和。
	var totalSeconds int64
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
		seconds := billingrules.MillisToCeilSeconds(ms)
		if seconds <= 0 || seconds > math.MaxInt64-totalSeconds {
			// 秒数累加溢出视为证据不可用，由计费准入拒绝开启参考视频计费，禁止静默回绕。
			usage.AllDurationsKnown = false
			continue
		}
		totalSeconds += seconds
	}
	if usage.AllDurationsKnown {
		usage.Seconds = totalSeconds
	}
	return usage
}
