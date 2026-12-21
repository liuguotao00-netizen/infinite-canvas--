package service

import (
	"net/http"
	"strings"

	"gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsrepository "mfncanvas/internal/modules/channels/repository"
	mediaconfig "mfncanvas/internal/shared/mediaconfig"
)

// RuntimeChannelFromModel 把渠道持久化模型完整投影为运行时类型（含 BridgeID/退役模型/媒体传输）。
func RuntimeChannelFromModel(channel channelsdto.ModelChannel) channelsdto.ChannelRuntime {
	normalized := NormalizeModelChannel(channel)
	models := append([]string(nil), normalized.Models...)
	if models == nil {
		models = []string{}
	}
	var mediaTransport *mediaconfig.ReferenceMediaTransport
	if normalized.MediaTransport != nil {
		cloned := *normalized.MediaTransport
		mediaTransport = &cloned
	}
	return channelsdto.ChannelRuntime{
		ID: normalized.ID, APIFormat: normalized.APIFormat, Name: normalized.Name,
		BaseURL: normalized.BaseURL, APIKey: normalized.APIKey, UploadAPIKey: normalized.UploadAPIKey,
		Models: models, BridgeID: normalized.BridgeID,
		RetiredModels:  append([]string(nil), normalized.RetiredModels...),
		MediaTransport: mediaTransport, Timeout: normalized.Timeout, Enabled: normalized.Enabled, Remark: normalized.Remark,
	}
}

// ModelChannelFromRuntime 把运行时投影还原为渠道模型（供需要渠道拼接/水合能力的既有函数复用）。
func ModelChannelFromRuntime(channel channelsdto.ChannelRuntime) channelsdto.ModelChannel {
	return NormalizeModelChannel(channelsdto.ModelChannel{
		ID: channel.ID, APIFormat: channel.APIFormat, Name: channel.Name, BaseURL: channel.BaseURL,
		APIKey: channel.APIKey, UploadAPIKey: channel.UploadAPIKey, Models: append([]string(nil), channel.Models...),
		BridgeID: channel.BridgeID, RetiredModels: append([]string(nil), channel.RetiredModels...),
		MediaTransport: channel.MediaTransport, Timeout: channel.Timeout, Enabled: channel.Enabled, Remark: channel.Remark,
	})
}

// RuntimeChannel 读取单个渠道的完整运行时投影；不存在返回 found=false。
func RuntimeChannel(store *gorm.DB, id string) (channelsdto.ChannelRuntime, bool, error) {
	channel, found, err := channelsrepository.NewStore(store).GetModelChannel(strings.TrimSpace(id))
	if err != nil || !found {
		return channelsdto.ChannelRuntime{}, found, err
	}
	return RuntimeChannelFromModel(channel), true, nil
}

// ListRuntimeChannels 读取全部系统渠道的运行时投影（按仓库排序）。
func ListRuntimeChannels(store *gorm.DB) ([]channelsdto.ChannelRuntime, error) {
	channels, err := LoadSystemChannels(store)
	if err != nil {
		return nil, err
	}
	out := make([]channelsdto.ChannelRuntime, 0, len(channels))
	for _, channel := range channels {
		out = append(out, RuntimeChannelFromModel(channel))
	}
	return out, nil
}

// SelectRuntimeModelChannel 按模型/渠道选择可用线路并返回运行时投影。
func SelectRuntimeModelChannel(store *gorm.DB, modelName, channelID string) (channelsdto.ChannelRuntime, error) {
	channel, err := SelectModelChannelForModel(store, modelName, channelID)
	if err != nil {
		return channelsdto.ChannelRuntime{}, err
	}
	return RuntimeChannelFromModel(channel), nil
}

// HydrateRuntimeChannels 用水合后的渠道模型补齐运行时投影。
func HydrateRuntimeChannels(store *gorm.DB, channels []channelsdto.ChannelRuntime) ([]channelsdto.ChannelRuntime, error) {
	models := make([]channelsdto.ModelChannel, 0, len(channels))
	for _, channel := range channels {
		models = append(models, ModelChannelFromRuntime(channel))
	}
	hydrated, err := HydrateChannelsFromChannelModels(store, models)
	if err != nil {
		return nil, err
	}
	out := make([]channelsdto.ChannelRuntime, 0, len(hydrated))
	for _, channel := range hydrated {
		out = append(out, RuntimeChannelFromModel(channel))
	}
	return out, nil
}

// EnabledModelKeysByCapability 返回启用渠道下、启用模型且能力匹配的模型 key（去重、保持渠道/模型顺序）。
func EnabledModelKeysByCapability(store *gorm.DB, capability string) ([]string, error) {
	capability = strings.ToLower(strings.TrimSpace(capability))
	if capability == "" {
		return []string{}, nil
	}
	channels, err := LoadSystemChannels(store)
	if err != nil {
		return nil, err
	}
	hydrated, err := HydrateChannelsFromChannelModels(store, channels)
	if err != nil {
		return nil, err
	}
	out := []string{}
	seen := map[string]bool{}
	for _, channel := range hydrated {
		if !channel.Enabled {
			continue
		}
		for _, modelKey := range channel.Models {
			modelKey = strings.TrimSpace(modelKey)
			if modelKey == "" || seen[modelKey] {
				continue
			}
			if strings.ToLower(strings.TrimSpace(channel.ModelCapabilities[modelKey])) != capability {
				continue
			}
			seen[modelKey] = true
			out = append(out, modelKey)
		}
	}
	return out, nil
}

// BuildRuntimeChannelURL 拼接运行时渠道的请求地址。
func BuildRuntimeChannelURL(channel channelsdto.ChannelRuntime, path string) string {
	return BuildModelChannelURL(ModelChannelFromRuntime(channel), path)
}

// IsRuntimeGeminiChannel 判断运行时渠道是否为 Gemini。
func IsRuntimeGeminiChannel(channel channelsdto.ChannelRuntime) bool {
	return IsGeminiChannel(ModelChannelFromRuntime(channel))
}

// SetRuntimeChannelAuthHeader 写入运行时渠道鉴权头。
func SetRuntimeChannelAuthHeader(req *http.Request, channel channelsdto.ChannelRuntime) {
	SetModelChannelAuthHeader(req, ModelChannelFromRuntime(channel))
}
