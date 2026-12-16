package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"mfncanvas/internal/generation"
	"mfncanvas/internal/model"
	"mfncanvas/internal/protocol"
	"mfncanvas/internal/repository"
)

func generationTransportFromModel(value *model.ReferenceMediaTransport) *generation.ReferenceMediaTransport {
	if value == nil {
		return nil
	}
	return &generation.ReferenceMediaTransport{Image: value.Image, Video: value.Video, Audio: value.Audio}
}

func modelTransportFromGeneration(value *generation.ReferenceMediaTransport) *model.ReferenceMediaTransport {
	if value == nil {
		return nil
	}
	return &model.ReferenceMediaTransport{Image: value.Image, Video: value.Video, Audio: value.Audio}
}

const channelMediaTransportSettingPrefix = "channel_media_transport:"

func channelMediaTransportSettingKey(id string) string {
	return channelMediaTransportSettingPrefix + strings.TrimSpace(id)
}

func normalizeReferenceMediaTransport(input *generation.ReferenceMediaTransport) (*generation.ReferenceMediaTransport, error) {
	if input == nil {
		return nil, nil
	}
	value := *input
	for _, field := range []*string{&value.Image, &value.Audio, &value.Video} {
		*field = strings.ToLower(strings.TrimSpace(*field))
		switch *field {
		case "", "inherit", "protocol", "url", "base64":
		default:
			return nil, BadAuthRequest("参考素材发送方式只能是跟随上级、协议默认、URL 或 Base64")
		}
	}
	return &value, nil
}

func resolveReferenceMediaTransport(channel, override *generation.ReferenceMediaTransport) generation.ReferenceMediaTransport {
	resolve := func(parent, child string) string {
		if child == "" || child == "inherit" {
			child = parent
		}
		if child == "url" || child == "base64" {
			return child
		}
		return ""
	}
	if channel == nil {
		channel = &generation.ReferenceMediaTransport{}
	}
	if override == nil {
		override = &generation.ReferenceMediaTransport{}
	}
	return generation.ReferenceMediaTransport{
		Image: resolve(channel.Image, override.Image),
		Audio: resolve(channel.Audio, override.Audio),
		Video: resolve(channel.Video, override.Video),
	}
}

func saveChannelMediaTransportSetting(channelID string, value *model.ReferenceMediaTransport) error {
	channelID = strings.TrimSpace(channelID)
	if channelID == "" {
		return BadAuthRequest("渠道 ID 无效")
	}
	normalized, err := normalizeReferenceMediaTransport(generationTransportFromModel(value))
	if err != nil {
		return err
	}
	if normalized == nil {
		return repository.DeleteSettingByKey(channelMediaTransportSettingKey(channelID))
	}
	raw, err := json.Marshal(normalized)
	if err != nil {
		return err
	}
	return repository.SaveSettingByKey(channelMediaTransportSettingKey(channelID), raw, now())
}

func channelMediaTransport(id string) (*generation.ReferenceMediaTransport, error) {
	id = strings.TrimSpace(id)
	if id == "" || id == "custom" {
		return nil, nil
	}
	raw, found, err := repository.GetSettingByKey(channelMediaTransportSettingKey(id))
	if err != nil || !found || len(strings.TrimSpace(string(raw))) == 0 {
		return nil, err
	}
	var value generation.ReferenceMediaTransport
	if err = json.Unmarshal(raw, &value); err != nil {
		return nil, errors.New("渠道参考素材发送方式配置无效")
	}
	return normalizeReferenceMediaTransport(&value)
}

func applyResolvedMediaTransport(input *generation.Input) error {
	if input == nil {
		return nil
	}
	channelTransport, err := channelMediaTransport(input.Config.ChannelID)
	if err != nil {
		return err
	}
	var modelTransport *generation.ReferenceMediaTransport
	if input.Config.CapabilityConfig != nil {
		modelTransport, err = normalizeReferenceMediaTransport(input.Config.CapabilityConfig.MediaTransport)
		if err != nil {
			return err
		}
	}
	input.Config.ResolvedMediaTransport = resolveReferenceMediaTransport(channelTransport, modelTransport)
	return nil
}

func hasExplicitMediaTransport(input generation.Input) bool {
	transport := input.Config.ResolvedMediaTransport
	return (len(input.ReferenceImages) > 0 && transport.Image != "") ||
		(len(input.ReferenceVideos) > 0 && transport.Video != "") ||
		(len(input.ReferenceAudios) > 0 && transport.Audio != "")
}

func validateReferenceTransportProtocol(ctx context.Context, input generation.Input) error {
	if !hasExplicitMediaTransport(input) || input.Mode == "text" {
		return nil
	}
	if _, ok := generation.ProtocolAdapterForContext(ctx, input.Config.InterfaceType); !ok {
		return errors.New("当前协议未声明可配置的 JSON 素材合同，请将参考素材发送方式设为协议默认")
	}
	return nil
}

func validateMediaTransportRequest(spec protocol.RequestSpec, input generation.Input) error {
	if !hasExplicitMediaTransport(input) {
		return nil
	}
	if len(spec.Files) > 0 || !strings.Contains(strings.ToLower(spec.ContentType), "json") {
		return errors.New("当前协议需要文件或表单上传，请将参考素材发送方式设为协议默认")
	}
	return nil
}
