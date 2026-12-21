package service

import (
	"encoding/json"
	"errors"
	"strings"

	"gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsrepository "mfncanvas/internal/modules/channels/repository"
	settingsservice "mfncanvas/internal/modules/settings/service"
	mediaconfig "mfncanvas/internal/shared/mediaconfig"
)

// NormalizeModelChannel 归一化系统渠道：APIFormat、稳定 ID、超时、退役模型与媒体传输默认值。
func NormalizeModelChannel(channel channelsdto.ModelChannel) channelsdto.ModelChannel {
	channel.APIFormat = NormalizeChannelAPIFormat(channel.APIFormat)
	if channel.ID == "" {
		channel.ID = StableModelChannelID(channel)
	}
	if channel.Models == nil {
		channel.Models = []string{}
	}
	if channel.Timeout <= 0 {
		channel.Timeout = 600
	}
	if strings.TrimSpace(channel.RetiredModelsJSON) != "" {
		var retired []string
		if err := json.Unmarshal([]byte(channel.RetiredModelsJSON), &retired); err == nil {
			channel.RetiredModels = retired
		}
	} else if len(channel.RetiredModels) > 0 {
		if encoded, err := json.Marshal(channel.RetiredModels); err == nil {
			channel.RetiredModelsJSON = string(encoded)
		}
	}
	if channel.MediaTransport == nil && strings.TrimSpace(channel.MediaTransportJSON) != "" {
		var parsed mediaconfig.ReferenceMediaTransport
		if err := json.Unmarshal([]byte(channel.MediaTransportJSON), &parsed); err == nil {
			channel.MediaTransport = &parsed
		}
	}
	if channel.MediaTransport == nil {
		channel.MediaTransport = &mediaconfig.ReferenceMediaTransport{}
	}
	if encoded, err := json.Marshal(channel.MediaTransport); err == nil {
		channel.MediaTransportJSON = string(encoded)
	}
	return channel
}

// StableModelChannelID 按渠道名称与地址生成稳定 ID。
func StableModelChannelID(channel channelsdto.ModelChannel) string {
	return "channel-" + settingsservice.ProviderSecureHash([]string{channel.Name, channel.BaseURL})
}

// LoadSystemChannels 读取系统渠道真相源（model_channels），媒体传输配置随渠道列一并加载。
func LoadSystemChannels(store *gorm.DB) ([]channelsdto.ModelChannel, error) {
	channels, err := channelsrepository.NewStore(store).ListModelChannels()
	if err != nil {
		return nil, err
	}
	out := make([]channelsdto.ModelChannel, 0, len(channels))
	for _, channel := range channels {
		if raw := strings.TrimSpace(channel.MediaTransportJSON); raw != "" {
			var value mediaconfig.ReferenceMediaTransport
			if err := json.Unmarshal([]byte(raw), &value); err != nil {
				return nil, errors.New("渠道参考素材发送方式配置无效")
			}
			normalized, normalizeErr := NormalizeMediaTransport(&value)
			if normalizeErr != nil {
				return nil, normalizeErr
			}
			channel.MediaTransport = normalized
		}
		out = append(out, NormalizeModelChannel(channel))
	}
	return out, nil
}

// ChannelMediaTransport 读取渠道级参考素材发送方式配置。
func ChannelMediaTransport(store *gorm.DB, id string) (*mediaconfig.ReferenceMediaTransport, error) {
	id = strings.TrimSpace(id)
	if id == "" || id == "custom" {
		return nil, nil
	}
	raw, found, err := channelsrepository.NewStore(store).GetModelChannelMediaTransportJSON(id)
	if err != nil || !found || len(strings.TrimSpace(raw)) == 0 {
		return nil, err
	}
	var value mediaconfig.ReferenceMediaTransport
	if err := json.Unmarshal([]byte(raw), &value); err != nil {
		return nil, errors.New("渠道参考素材发送方式配置无效")
	}
	return NormalizeMediaTransport(&value)
}

// NormalizeMediaTransport 归一化参考素材发送方式（空/inherit/protocol/url/base64）。
func NormalizeMediaTransport(input *mediaconfig.ReferenceMediaTransport) (*mediaconfig.ReferenceMediaTransport, error) {
	if input == nil {
		return nil, nil
	}
	value := *input
	for _, field := range []*string{&value.Image, &value.Audio, &value.Video} {
		*field = strings.ToLower(strings.TrimSpace(*field))
		switch *field {
		case "", "inherit", "protocol", "url", "base64":
		default:
			return nil, settingsservice.BadRequest("参考素材发送方式只能是跟随上级、协议默认、URL 或 Base64")
		}
	}
	return &value, nil
}

// SaveChannelMediaTransportSetting 保存或删除渠道级媒体传输配置。
func SaveChannelMediaTransportSetting(store *gorm.DB, channelID string, value *mediaconfig.ReferenceMediaTransport) error {
	channelID = strings.TrimSpace(channelID)
	if channelID == "" {
		return settingsservice.BadRequest("渠道 ID 无效")
	}
	normalized, err := NormalizeMediaTransport(value)
	if err != nil {
		return err
	}
	if normalized == nil {
		return channelsrepository.NewStore(store).SaveModelChannelMediaTransportJSON(channelID, "")
	}
	raw, err := json.Marshal(normalized)
	if err != nil {
		return err
	}
	return channelsrepository.NewStore(store).SaveModelChannelMediaTransportJSON(channelID, string(raw))
}

// BootstrapModelChannels 硬切：只同步已有 channel_models / 供应图，不从 settings 导入渠道。
func BootstrapModelChannels(store *gorm.DB) error {
	channels, err := LoadSystemChannels(store)
	if err != nil {
		return err
	}
	for _, channel := range channels {
		if err := UpsertMissingChannelModels(store, channel); err != nil {
			return err
		}
		if err := RefreshChannelModelsCache(store, channel.ID); err != nil {
			return err
		}
	}
	return nil
}

// SelectModelChannel 按模型名选择启用渠道中的第一条可用线路。
func SelectModelChannel(store *gorm.DB, modelName string) (channelsdto.ModelChannel, error) {
	return SelectModelChannelForModel(store, modelName, "")
}

// SelectModelChannelForModel 选择指定渠道或按模型名查找到的启用渠道。
func SelectModelChannelForModel(store *gorm.DB, modelName string, channelID string) (channelsdto.ModelChannel, error) {
	modelName = strings.TrimSpace(modelName)
	channelID = strings.TrimSpace(channelID)
	if channelID != "" {
		channel, found, err := channelsrepository.NewStore(store).GetModelChannel(channelID)
		if err != nil {
			return channelsdto.ModelChannel{}, err
		}
		if !found || !channel.Enabled {
			return channelsdto.ModelChannel{}, errors.New("指定模型渠道不可用")
		}
		if modelName != "" {
			row, ok, err := channelsrepository.NewStore(store).GetChannelModel(channel.ID, modelName)
			if err != nil {
				return channelsdto.ModelChannel{}, err
			}
			if !ok || !row.Enabled {
				return channelsdto.ModelChannel{}, errors.New("指定模型渠道不可用")
			}
		}
		return channel, nil
	}
	if modelName == "" {
		return channelsdto.ModelChannel{}, errors.New("缺少模型")
	}
	enabled := true
	rows, err := channelsrepository.NewStore(store).ListChannelModels(channelsrepository.ChannelModelListFilter{Enabled: &enabled})
	if err != nil {
		return channelsdto.ModelChannel{}, err
	}
	for _, row := range rows {
		if strings.TrimSpace(row.ModelKey) != modelName {
			continue
		}
		channel, found, err := channelsrepository.NewStore(store).GetModelChannel(row.ChannelID)
		if err != nil {
			return channelsdto.ModelChannel{}, err
		}
		if found && channel.Enabled {
			return channel, nil
		}
	}
	return channelsdto.ModelChannel{}, errors.New("没有可用供应线路")
}

// BuildModelChannelURL 拼接渠道请求地址；Gemini 走专用路径，OpenAI 兼容自动补 /v1。
func BuildModelChannelURL(channel channelsdto.ModelChannel, path string) string {
	if IsGeminiChannel(channel) {
		return BuildGeminiChannelURL(channel, path)
	}
	return BuildOpenAIModelChannelURL(channel, path)
}

// BuildOpenAIModelChannelURL 拼接 OpenAI 兼容渠道地址（不覆盖已有版本后缀）。
func BuildOpenAIModelChannelURL(channel channelsdto.ModelChannel, path string) string {
	baseURL := settingsservice.NormalizeModelChannelBaseURL(channel.BaseURL)
	lowerBaseURL := strings.ToLower(baseURL)
	if !strings.HasSuffix(lowerBaseURL, "/v1") && !strings.HasSuffix(lowerBaseURL, "/api/v3") && !strings.HasSuffix(lowerBaseURL, "/api/plan/v3") && !strings.HasSuffix(lowerBaseURL, "/api/paas/v4") {
		baseURL += "/v1"
	}
	return baseURL + path
}
