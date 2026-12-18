package service

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"mfncanvas/internal/generation"
	"mfncanvas/internal/model"
)

type AdminChannelModelTestResult struct {
	DurationMs int64 `json:"durationMs"`
}

func TestAdminChannelModel(ctx context.Context, actor model.AuthUser, channelID string, input AdminChannelModelSaveInput) (*AdminChannelModelTestResult, error) {
	if actor.Role != model.UserRoleAdmin {
		return nil, ForbiddenError("需要管理员权限")
	}
	channel, err := adminSystemChannel(channelID)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(channel.BaseURL) == "" || strings.TrimSpace(channel.APIKey) == "" {
		return nil, BadAuthRequest("请先在渠道中配置 Base URL 和 API Key")
	}
	profile, capability, protocol, modelKey, providerKey, err := prepareAdminChannelModelCapabilityForProbe(input)
	if err != nil {
		return nil, err
	}
	prompt := map[string]string{
		"text":  "Reply with OK.",
		"image": "A simple gray circle on a white background.",
		"video": "A static gray circle on a white background.",
		"audio": "Model test.",
	}[capability]
	gen := generation.Input{
		Mode:   capability,
		Prompt: prompt,
		Config: generation.Config{
			ChannelID:        channel.ID,
			APIFormat:        channel.APIFormat,
			InterfaceType:    protocol,
			BaseURL:          channel.BaseURL,
			APIKey:           channel.APIKey,
			Model:            providerKey,
			ChannelModelKey:  modelKey,
			CapabilityConfig: profile,
			Count:            "1",
		},
	}
	switch capability {
	case "image":
		if profile.Image != nil {
			gen.ImageCapability = profile.Image
			gen.Config.Size, gen.Config.Quality = adminImageTestDefaults(profile.Image)
		}
	case "video":
		if profile.Video != nil {
			gen.VideoCapability = profile.Video
			gen.Config.Size = profile.Video.DefaultRatio
			gen.Config.VQuality = profile.Video.DefaultResolution
			gen.Config.VideoGenerateAudio = "false"
			gen.Config.VideoWatermark = "false"
			if generation.VideoDurationSupported(profile.Video) {
				gen.Config.VideoSeconds = strconv.Itoa(profile.Video.Duration.Default)
			}
		}
	case "audio":
		gen.Config.AudioVoice = "alloy"
		gen.Config.AudioFormat = "mp3"
		gen.Config.AudioSpeed = "1"
	}
	if err := applyResolvedMediaTransport(&gen); err != nil {
		return nil, err
	}
	testCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	testCtx, err = ContextWithProtocolRegistry(testCtx)
	if err != nil {
		return nil, err
	}
	startedAt := time.Now()
	var runErr error
	switch capability {
	case "text":
		_, _, runErr = ExecuteCanvasText(testCtx, model.ChannelModel{Protocol: protocol, ModelKey: modelKey, ProviderModelKey: providerKey}, gen, nil)
	case "image", "video", "audio":
		ch := channel
		out, handled, submitErr := SubmitDeclarativeGenerationFromInput(testCtx, capability, ch, modelKey, gen)
		if !handled {
			if submitErr != nil {
				runErr = submitErr
			} else {
				runErr = BadAuthRequest("当前模型协议未安装或未启用")
			}
		} else {
			runErr = submitErr
			if runErr == nil && capability == "video" {
				upstreamID, status, videoURL, _ := VideoTaskCreateFromDeclarativeSubmit(out)
				if upstreamID != "" && videoURL == "" && !IsCompletedVideoTaskStatus(status) {
					runErr = BadAuthRequest("视频测试任务已提交但未在时限内完成，请到创作端查看")
				}
			}
		}
	default:
		runErr = BadAuthRequest("不支持的能力类型")
	}
	if runErr != nil {
		status := http.StatusBadGateway
		if errors.Is(runErr, context.DeadlineExceeded) {
			status = http.StatusGatewayTimeout
		}
		return nil, WrapAppError(status, "模型测试失败："+runErr.Error(), runErr)
	}
	return &AdminChannelModelTestResult{DurationMs: time.Since(startedAt).Milliseconds()}, nil
}

func prepareAdminChannelModelCapabilityForProbe(input AdminChannelModelSaveInput) (*generation.ModelCapabilityConfig, string, string, string, string, error) {
	capability := strings.ToLower(strings.TrimSpace(input.Capability))
	if capability == "" {
		return nil, "", "", "", "", BadAuthRequest("请选择模型能力")
	}
	protocol, err := CanonicalizeChannelModelProtocolForSave(input.Protocol, capability)
	if err != nil {
		return nil, "", "", "", "", err
	}
	if strings.TrimSpace(protocol) == "" {
		return nil, "", "", "", "", BadAuthRequest("请选择有效的模型请求协议")
	}
	modelKey := strings.TrimSpace(input.ModelKey)
	providerKey := strings.TrimPrefix(strings.TrimSpace(input.ProviderModelKey), "models/")
	if providerKey == "" {
		providerKey = modelKey
	}
	if providerKey == "" {
		return nil, "", "", "", "", BadAuthRequest("请填写上游模型 ID")
	}
	if modelKey == "" {
		modelKey = providerKey
	}
	modelName := providerKey
	var prepared = input.CapabilityConfig
	if IsWorkflowProviderProtocol(protocol) {
		prepared, err = prepareWorkflowCapabilityConfigForSave(modelName, input.CapabilityConfig)
	} else if capability == "audio" {
		prepared = nil
	} else {
		if len(strings.TrimSpace(string(input.CapabilityConfig))) == 0 {
			return nil, "", "", "", "", BadAuthRequest("请配置能力合同")
		}
		prepared, err = generation.PrepareCapabilityConfigForSave(capability, protocol, modelKey, input.CapabilityConfig)
		if err != nil {
			return nil, "", "", "", "", BadAuthRequest("capabilityConfig 无法解析")
		}
		prepared, err = normalizeCapabilityConfigForSave(capability, protocol, modelName, prepared)
	}
	if err != nil {
		return nil, "", "", "", "", err
	}
	profile, err := generation.DecodeModelCapabilityConfig(prepared)
	if err != nil || profile == nil {
		return nil, "", "", "", "", BadAuthRequest("capabilityConfig 无法解析")
	}
	return profile, capability, protocol, modelKey, providerKey, nil
}

func adminImageTestDefaults(profile *generation.ImageCapabilityConfig) (size, quality string) {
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
