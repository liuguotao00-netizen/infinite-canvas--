package service

import (
	settingssvc "mfncanvas/internal/modules/settings/service"

	"context"
	"errors"

	channelsservice "mfncanvas/internal/modules/channels/service"

	"mfncanvas/internal/shared/protocol"
	"strings"
)

func NormalizeReferenceMediaTransport(input *channelsservice.ReferenceMediaTransport) (*channelsservice.ReferenceMediaTransport, error) {
	if input == nil {
		return nil, nil
	}
	value := *input
	for _, field := range []*string{&value.Image, &value.Audio, &value.Video} {
		*field = strings.ToLower(strings.TrimSpace(*field))
		switch *field {
		case "", "inherit", "protocol", "url", "base64":
		default:
			return nil, settingssvc.BadRequest("参考素材发送方式只能是跟随上级、协议默认、URL 或 Base64")
		}
	}
	return &value, nil
}

func ResolveReferenceMediaTransport(channel, override *channelsservice.ReferenceMediaTransport) channelsservice.ReferenceMediaTransport {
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
		channel = &channelsservice.ReferenceMediaTransport{}
	}
	if override == nil {
		override = &channelsservice.ReferenceMediaTransport{}
	}
	return channelsservice.ReferenceMediaTransport{
		Image: resolve(channel.Image, override.Image),
		Audio: resolve(channel.Audio, override.Audio),
		Video: resolve(channel.Video, override.Video),
	}
}

func hasExplicitMediaTransport(input channelsservice.Input) bool {
	transport := input.Config.ResolvedMediaTransport
	return (len(input.ReferenceImages) > 0 && transport.Image != "") ||
		(len(input.ReferenceVideos) > 0 && transport.Video != "") ||
		(len(input.ReferenceAudios) > 0 && transport.Audio != "")
}

func ValidateReferenceTransportProtocol(ctx context.Context, input channelsservice.Input) error {
	if !hasExplicitMediaTransport(input) || input.Mode == "text" {
		return nil
	}
	if _, ok := channelsservice.ProtocolAdapterForContext(ctx, input.Config.InterfaceType); !ok {
		return errors.New("当前协议未声明可配置的 JSON 素材合同，请将参考素材发送方式设为协议默认")
	}
	return nil
}

func ValidateMediaTransportRequest(spec protocol.RequestSpec, input channelsservice.Input) error {
	if !hasExplicitMediaTransport(input) {
		return nil
	}
	if len(spec.Files) > 0 || !strings.Contains(strings.ToLower(spec.ContentType), "json") {
		return errors.New("当前协议需要文件或表单上传，请将参考素材发送方式设为协议默认")
	}
	return nil
}
