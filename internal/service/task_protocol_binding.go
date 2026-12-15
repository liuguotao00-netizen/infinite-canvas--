package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"

	"mfncanvas/internal/generation"
	"mfncanvas/internal/model"
	"mfncanvas/internal/outbound"
	"mfncanvas/internal/protocol"
	"mfncanvas/internal/repository"
	"mfncanvas/internal/service/secret"
)

type taskProtocolBinding struct {
	PluginID          string `json:"pluginId"`
	Version           string `json:"version"`
	Digest            string `json:"packageSHA256"`
	ProviderID        string `json:"providerId"`
	ChannelID         string `json:"channelId"`
	ChannelModelID    string `json:"channelModelId"`
	UpstreamModel     string `json:"upstreamModel"`
	ProfileModel      string `json:"profileModel"`
	Capability        string `json:"capability"`
	CapabilityVersion int64  `json:"capabilityVersion"`
	PriceVersion      int64  `json:"priceVersion"`
	CapabilityConfig  string `json:"capabilityConfig"`
	ConnectionRef     string `json:"connectionRef"`
}

type resolvedProviderConfig struct {
	Registry         *protocol.Registry
	VideoPoll        protocol.Adapter
	Pinned           bool
	ReleaseWithdrawn bool
}

type pinnedVideoPollKey struct{}

// channelSecretAndHeaders 对齐影策连接指纹里的第二密钥和自定义头。
// 当前 ModelChannel 只落 APIKey；这两项保持空字符串，指纹形状仍包含它们。
func channelSecretAndHeaders(channel *model.ModelChannel) (string, string) {
	if channel == nil {
		return "", ""
	}
	return "", ""
}

func protocolConnectionRef(channel *model.ModelChannel) (string, error) {
	if channel == nil {
		return "", errors.New("缺少渠道")
	}
	secretKey, headersJSON := channelSecretAndHeaders(channel)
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
	return secret.HMACHex(payload.Bytes()), nil
}

func captureTaskProtocolBinding(input map[string]any, selected *model.ChannelModel) (string, error) {
	if selected != nil && IsWorkflowProviderProtocol(selected.Protocol) {
		return "", nil
	}
	config, _ := input["config"].(map[string]any)
	if taskInputUsesWorkflowProvider(input) || IsWorkflowProviderProtocol(stringValue(config["interfaceType"])) {
		return "", nil
	}
	channelID := stringValue(config["channelId"])
	if channelID == "" || channelID == "custom" {
		return "", nil
	}
	var err error
	if selected == nil {
		modelKey := strings.TrimPrefix(firstNonEmpty(stringValue(config["channelModelKey"]), stringValue(config["model"])), "models/")
		row, found, lookupErr := repository.GetChannelModel(channelID, modelKey)
		if lookupErr != nil {
			return "", lookupErr
		}
		if !found {
			return "", InvalidModelSelection("指定的模型不存在")
		}
		selected = &row
	}
	if IsWorkflowProviderProtocol(selected.Protocol) {
		return "", nil
	}
	providerID := strings.TrimSpace(selected.Protocol)
	priceRevision, hasPrice := configRevision(config, "priceRevision")
	profileRevision, hasProfile := configRevision(config, "profileRevision")
	if providerID != stringValue(config["interfaceType"]) || selected.ChannelID != channelID || selected.ProtocolRelease != stringValue(config["protocolRelease"]) || !hasPrice || !hasProfile || selected.PriceVersion != priceRevision || selected.CapabilityVersion != profileRevision {
		return "", InvalidModelSelection("模型配置已更新，请重新选择")
	}
	registry, err := activeProtocolRegistry()
	if err != nil {
		return "", err
	}
	release, err := selectModelRelease(registry, providerID, selected.ProtocolRelease)
	if err != nil || release.SHA256 == "" {
		return "", err
	}
	channel, found, err := repository.GetModelChannel(channelID)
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
	binding := taskProtocolBinding{
		PluginID: release.PluginID, Version: release.Version, Digest: release.SHA256, ProviderID: providerID,
		ChannelID: channelID, ChannelModelID: selected.ID, ConnectionRef: connection,
		UpstreamModel: stringValue(config["providerModelKey"]), ProfileModel: firstNonEmpty(selected.ProviderModelKey, selected.ModelKey),
		Capability: selected.Capability, CapabilityConfig: selected.CapabilityConfigJSON,
		CapabilityVersion: selected.CapabilityVersion, PriceVersion: selected.PriceVersion,
	}
	raw, err := json.Marshal(binding)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func decodeTaskProtocolBinding(raw string) (taskProtocolBinding, error) {
	var binding taskProtocolBinding
	if err := json.Unmarshal([]byte(raw), &binding); err != nil {
		return binding, err
	}
	if binding.Digest == "" || binding.ProviderID == "" || binding.UpstreamModel == "" || binding.ChannelID == "" || binding.ChannelModelID == "" {
		return binding, errors.New("任务原始渠道模型绑定无效")
	}
	return binding, nil
}

func boundChannelModel(binding taskProtocolBinding, channel *model.ModelChannel, item *model.ChannelModel, input *generation.Input) (*protocol.Registry, protocol.Adapter, error) {
	if channel == nil || item == nil {
		return nil, nil, errors.New("任务原始渠道模型绑定无效")
	}
	if binding.ChannelID != channel.ID || binding.ChannelModelID != item.ID {
		return nil, nil, errors.New("任务原始渠道模型绑定无效")
	}
	connection, err := protocolConnectionRef(channel)
	if err != nil {
		return nil, nil, err
	}
	if connection != binding.ConnectionRef {
		return nil, nil, errors.New("原任务的渠道地址或凭据已更换，请核对原账号")
	}
	registry, err := activeProtocolRegistry()
	if err != nil {
		return nil, nil, err
	}
	release, err := registry.BoundRelease(binding.ProviderID, binding.Digest)
	if err != nil {
		return nil, nil, err
	}
	var videoPoll protocol.Adapter
	if binding.Capability == "video" && strings.TrimSpace(item.Protocol) == binding.ProviderID && item.ProtocolRelease != binding.Digest {
		selected, selectErr := selectModelRelease(registry, binding.ProviderID, item.ProtocolRelease)
		if selectErr == nil && selected.PluginID == release.PluginID && selected.SHA256 != release.SHA256 && selected.Registry != nil && selected.Registry.IsCapability(binding.ProviderID, protocol.CapabilityVideo) {
			if adapter, ok := selected.Registry.Get(binding.ProviderID); ok {
				videoPoll = adapter
			}
		}
	}
	item.Protocol = binding.ProviderID
	item.Capability = binding.Capability
	item.CapabilityConfigJSON = binding.CapabilityConfig
	item.ProviderModelKey = binding.ProfileModel
	if input != nil {
		input.ProtocolPinned = true
		input.ReleaseWithdrawn = !release.Selectable
		input.Config.ProviderModelKey = binding.UpstreamModel
		input.Config.Model = firstNonEmpty(binding.UpstreamModel, binding.ProfileModel)
		input.Config.InterfaceType = binding.ProviderID
	}
	if release.Registry == nil {
		return nil, videoPoll, errors.New("请求协议 " + binding.ProviderID + " 的已锁定发行包不可用，请核对原包")
	}
	return release.Registry, videoPoll, nil
}

func resolveProviderConfig(task *model.Task, channel model.ModelChannel, channelModel *model.ChannelModel, input *generation.Input) (resolvedProviderConfig, error) {
	if input == nil {
		return resolvedProviderConfig{}, errors.New("缺少任务输入")
	}
	if channelModel == nil {
		return resolvedProviderConfig{}, errors.New("当前系统渠道未授权该模型")
	}
	if strings.TrimSpace(channel.ID) == "" || channel.ID == "custom" {
		registry, err := activeProtocolRegistry()
		if err != nil {
			return resolvedProviderConfig{}, err
		}
		if err := copyChannelCredentials(input, channel); err != nil {
			return resolvedProviderConfig{}, err
		}
		return resolvedProviderConfig{Registry: registry}, nil
	}
	if task == nil || strings.TrimSpace(task.ProtocolBindingJSON) == "" {
		return resolvedProviderConfig{}, errors.New("任务缺少协议钉扎")
	}
	binding, err := decodeTaskProtocolBinding(task.ProtocolBindingJSON)
	if err != nil {
		return resolvedProviderConfig{}, err
	}
	if strings.TrimSpace(binding.Digest) == "" {
		return resolvedProviderConfig{}, errors.New("任务协议钉扎无效")
	}
	item := channelModel
	if item.ID != binding.ChannelModelID || item.ChannelID != binding.ChannelID {
		loaded, ok, err := repository.GetChannelModelByID(binding.ChannelModelID)
		if err != nil {
			return resolvedProviderConfig{}, err
		}
		if !ok || loaded.ChannelID != binding.ChannelID {
			return resolvedProviderConfig{}, errors.New("任务原始渠道模型绑定无效")
		}
		*channelModel = loaded
		item = channelModel
	}
	if !item.Enabled {
		return resolvedProviderConfig{}, errors.New("当前系统渠道未授权该模型")
	}
	resolved := resolvedProviderConfig{}
	pinned, videoPoll, bindErr := boundChannelModel(binding, &channel, item, input)
	if bindErr != nil {
		return resolvedProviderConfig{}, bindErr
	}
	resolved.Registry = pinned
	resolved.VideoPoll = videoPoll
	resolved.Pinned = true
	resolved.ReleaseWithdrawn = input.ReleaseWithdrawn
	if err := reloadTaskCapability(input, item); err != nil {
		return resolvedProviderConfig{}, err
	}
	if err := copyChannelCredentials(input, channel); err != nil {
		return resolvedProviderConfig{}, err
	}
	return resolved, nil
}

func reloadTaskCapability(input *generation.Input, item *model.ChannelModel) error {
	if input == nil || item == nil {
		return nil
	}
	protocolID := strings.TrimSpace(item.Protocol)
	modelName := firstNonEmpty(item.ProviderModelKey, item.ModelKey)
	profile, err := resolveStoredChannelModelCapability(*item)
	if err != nil {
		return InvalidModelSelection("指定的模型能力配置无效，请联系管理员")
	}
	input.Config.CapabilityConfig = profile
	if protocolID != "" {
		input.Config.InterfaceType = protocolID
	}
	if key := strings.TrimSpace(item.ModelKey); key != "" {
		input.Config.ChannelModelKey = key
	}
	if input.ProtocolPinned {
		input.Config.Model = firstNonEmpty(input.Config.ProviderModelKey, input.Config.Model, modelName)
		return nil
	}
	input.Config.ProviderModelKey = firstNonEmpty(item.ProviderModelKey, input.Config.ProviderModelKey, item.ModelKey)
	input.Config.Model = firstNonEmpty(input.Config.ProviderModelKey, item.ModelKey)
	return nil
}

func copyChannelCredentials(input *generation.Input, channel model.ModelChannel) error {
	if input == nil {
		return nil
	}
	if id := strings.TrimSpace(channel.ID); id != "" && id != "custom" {
		input.Config.ChannelID = id
	}
	if base := strings.TrimSpace(channel.BaseURL); base != "" {
		input.Config.BaseURL = channel.BaseURL
	}
	if key := strings.TrimSpace(channel.APIKey); key != "" {
		input.Config.APIKey = channel.APIKey
	}
	if format := strings.TrimSpace(channel.APIFormat); format != "" {
		input.Config.APIFormat = normalizeChannelAPIFormat(format)
	}
	if strings.TrimSpace(channel.ID) == "" || channel.ID == "custom" {
		return nil
	}
	secretKey, headersJSON := channelSecretAndHeaders(&channel)
	input.Config.SecretKey = secretKey
	if strings.TrimSpace(headersJSON) == "" {
		input.Config.Headers = nil
		return nil
	}
	headers, err := outbound.ParseOutboundHeadersJSON(headersJSON)
	if err != nil {
		return err
	}
	input.Config.Headers = headers
	return nil
}

func configRevision(config map[string]any, key string) (int64, bool) {
	if config == nil {
		return 0, false
	}
	value, ok := config[key]
	if !ok || value == nil {
		return 0, false
	}
	switch n := value.(type) {
	case int64:
		return n, true
	case int:
		return int64(n), true
	case int32:
		return int64(n), true
	case float64:
		if n != float64(int64(n)) {
			return 0, false
		}
		return int64(n), true
	case json.Number:
		parsed, err := n.Int64()
		return parsed, err == nil
	default:
		return 0, false
	}
}

func pinnedVideoPollAdapter(ctx context.Context) protocol.Adapter {
	if ctx == nil {
		return nil
	}
	adapter, _ := ctx.Value(pinnedVideoPollKey{}).(protocol.Adapter)
	return adapter
}
