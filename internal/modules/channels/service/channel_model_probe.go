package service

import (
	"strconv"
	"strings"

	channelsdto "mfncanvas/internal/modules/channels/dto"
)

// ChannelModelProbe 是渠道模型连通性测试的公开入参；generation 执行探测时应依赖本类型，而不是 channels/application 内部结构。
type ChannelModelProbe struct {
	Channel          channelsdto.ModelChannel
	Capability       string
	Protocol         string
	ModelKey         string
	ProviderModelKey string
	Profile          *ModelCapabilityConfig
}

// AdminImageTestDefaults 返回图片能力默认测试尺寸与质量。
func AdminImageTestDefaults(profile *ImageCapabilityConfig) (size, quality string) {
	if profile == nil {
		return "", ""
	}
	if profile.Size.Parameter != "none" {
		size = strings.TrimSpace(profile.Size.Default)
	}
	if profile.Quality.Supported {
		quality = strings.TrimSpace(profile.Quality.Default)
	}
	return size, quality
}

// ChannelModelProbeInput 按渠道公开默认值构造探测请求；生成执行器只负责执行，不改写能力默认值。
func ChannelModelProbeInput(probe ChannelModelProbe) Input {
	capability := strings.ToLower(strings.TrimSpace(probe.Capability))
	prompt := map[string]string{
		"text":  "Reply with OK.",
		"image": "A simple gray circle on a white background.",
		"video": "A static gray circle on a white background.",
		"audio": "Model test.",
	}[capability]
	gen := Input{
		Mode:   capability,
		Prompt: prompt,
		Config: Config{
			ChannelID:        probe.Channel.ID,
			APIFormat:        probe.Channel.APIFormat,
			InterfaceType:    probe.Protocol,
			BaseURL:          probe.Channel.BaseURL,
			APIKey:           probe.Channel.APIKey,
			Model:            probe.ProviderModelKey,
			ChannelModelKey:  probe.ModelKey,
			CapabilityConfig: probe.Profile,
			Count:            "1",
		},
	}
	switch capability {
	case "image":
		if probe.Profile != nil && probe.Profile.Image != nil {
			gen.ImageCapability = probe.Profile.Image
			gen.Config.Size, gen.Config.Quality = AdminImageTestDefaults(probe.Profile.Image)
		}
	case "video":
		if probe.Profile != nil && probe.Profile.Video != nil {
			gen.VideoCapability = probe.Profile.Video
			gen.Config.Size = probe.Profile.Video.DefaultRatio
			gen.Config.VQuality = probe.Profile.Video.DefaultResolution
			gen.Config.VideoGenerateAudio = "false"
			gen.Config.VideoWatermark = "false"
			if VideoDurationSupported(probe.Profile.Video) {
				gen.Config.VideoSeconds = strconv.Itoa(probe.Profile.Video.Duration.Default)
			}
		}
	case "audio":
		gen.Config.AudioVoice = "alloy"
		gen.Config.AudioFormat = "mp3"
		gen.Config.AudioSpeed = "1"
	}
	return gen
}
