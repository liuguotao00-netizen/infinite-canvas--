package application

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"gorm.io/gorm"

	channelsvc "mfncanvas/internal/modules/channels/service"
	generationsvc "mfncanvas/internal/modules/generation/service"
	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/outbound"
)

// applyResolvedMediaTransport 合并渠道默认发送方式与模型覆盖，写入 input.Config.ResolvedMediaTransport。
func (svc Service) applyResolvedMediaTransport(store *gorm.DB, input *channelsvc.Input) error {
	if input == nil {
		return nil
	}
	var channelTransport *channelsvc.ReferenceMediaTransport
	if svc.deps.Channels.ChannelMediaTransport == nil {
		return errors.New("渠道参考素材传输能力未配置")
	}
	loaded, err := svc.deps.Channels.ChannelMediaTransport(store, input.Config.ChannelID)
	if err != nil {
		return err
	}
	channelTransport = loaded
	var modelTransport *channelsvc.ReferenceMediaTransport
	if input.Config.CapabilityConfig != nil {
		var err error
		modelTransport, err = generationsvc.NormalizeReferenceMediaTransport(input.Config.CapabilityConfig.MediaTransport)
		if err != nil {
			return err
		}
	}
	input.Config.ResolvedMediaTransport = generationsvc.ResolveReferenceMediaTransport(channelTransport, modelTransport)
	return nil
}

func (svc Service) defaultGenerationMediaOps(store *gorm.DB) generationsvc.GenerationMediaOps {
	return generationsvc.GenerationMediaOps{
		Load: func(userID, resourceID string) (generationsvc.GenerationMediaObject, error) {
			if svc.deps.Media.LoadGenerationMedia == nil {
				return generationsvc.GenerationMediaObject{}, errors.New("读取任务参考资源失败：能力未配置")
			}
			return svc.deps.Media.LoadGenerationMedia(userID, resourceID)
		},
		Open: func(ctx context.Context, object generationsvc.GenerationMediaObject) (io.ReadCloser, error) {
			if svc.deps.Media.OpenGenerationMedia == nil {
				return nil, errors.New("读取任务参考资源失败：能力未配置")
			}
			return svc.deps.Media.OpenGenerationMedia(ctx, object)
		},
		ByteLimit: func() (int64, error) {
			if svc.deps.Media.MediaByteLimit != nil {
				return svc.deps.Media.MediaByteLimit(store)
			}
			return 32 << 20, nil
		},
	}
}

func (svc Service) defaultGenerationMediaByteLimit(store *gorm.DB) (int64, error) {
	return svc.defaultGenerationMediaOps(store).ByteLimit()
}

func (svc Service) mediaReadLimit(store *gorm.DB, ops generationsvc.GenerationMediaOps) (int64, error) {
	limitFn := ops.ByteLimit
	if limitFn == nil {
		limitFn = func() (int64, error) { return svc.defaultGenerationMediaByteLimit(store) }
	}
	limit, err := limitFn()
	if err != nil {
		return 0, err
	}
	if limit <= 0 {
		return 32 << 20, nil
	}
	return limit, nil
}

func (svc Service) lookupGenerationMedia(store *gorm.DB, ops generationsvc.GenerationMediaOps, userID, resourceID string) (generationsvc.GenerationMediaObject, error) {
	load := ops.Load
	if load == nil {
		load = func(v0 string, v1 string) (generationsvc.GenerationMediaObject, error) {
			return svc.defaultGenerationMediaOps(store).Load(v0, v1)
		}
	}
	return load(userID, resourceID)
}

func (svc Service) openGenerationMedia(ctx context.Context, store *gorm.DB, ops generationsvc.GenerationMediaOps, object generationsvc.GenerationMediaObject) (io.ReadCloser, error) {
	open := ops.Open
	if open == nil {
		open = func(ctx context.Context, object generationsvc.GenerationMediaObject) (io.ReadCloser, error) {
			return svc.defaultGenerationMediaOps(store).Open(ctx, object)
		}
	}
	return open(ctx, object)
}

func (svc Service) prepareCanvasGenerationMedia(store *gorm.DB, ctx context.Context, userID string, input *channelsvc.Input) error {
	if input == nil {
		return nil
	}
	if input.Mode == "video" && generationsvc.MetadataString(input.Metadata, "videoDraftProviderTaskId") != "" {
		return nil
	}
	if err := svc.applyResolvedMediaTransport(store, input); err != nil {
		return err
	}
	if err := generationsvc.ValidateReferenceTransportProtocol(ctx, *input); err != nil {
		return err
	}
	if err := svc.hydrateGenerationMedia(ctx, store, userID, input, providerMediaHydrationPolicyFor(ctx, *input)); err != nil {
		return err
	}
	return prepareArkPrivateAssetReferences(ctx, userID, input)
}

func providerMediaHydrationPolicyFor(ctx context.Context, input channelsvc.Input) generationsvc.ProviderMediaHydrationPolicy {
	policy := generationsvc.ProviderMediaHydrationPolicy{PreferURL: providerPrefersMediaURLs(input.Config.InterfaceType, input)}
	switch strings.TrimSpace(input.Config.InterfaceType) {
	case "newapi", "newapi-channel-1", "newapi-channel-2",
		"volcengine-ark-video", "volcengine-ark-seedance-25", "volcengine-ark-agent-plan-video",
		"minimax-video":
		policy.RequireURL = true
		policy.PreferURL = true
	}
	if adapter, ok := channelsvc.ProtocolAdapterForContext(ctx, input.Config.InterfaceType); ok && adapter.Metadata().RequiresPublicMediaURLs {
		policy.RequireURL = true
		policy.PreferURL = true
	}
	if input.Mask != nil {
		policy.RequireURL = false
		policy.PreferURL = false
	}
	return policy
}

func providerPrefersMediaURLs(interfaceType string, input channelsvc.Input) bool {
	if input.Mask != nil {
		return false
	}
	switch strings.TrimSpace(interfaceType) {
	case "chat-completion", "openai-response", "claude-api", "grok-image",
		"volcengine-ark-image", "volcengine-ark-agent-plan-image", "xai-video",
		"novita-video", "minimax-video", "newapi", "newapi-channel-1", "newapi-channel-2",
		"volcengine-ark-video", "volcengine-ark-seedance-25", "volcengine-ark-agent-plan-video",
		"doubao-streaming-tts":
		return true
	default:
		return false
	}
}

func (svc Service) hydrateGenerationMedia(ctx context.Context, store *gorm.DB, userID string, input *channelsvc.Input, policy generationsvc.ProviderMediaHydrationPolicy) error {
	return svc.hydrateGenerationMediaWithOps(ctx, store, userID, input, policy, svc.defaultGenerationMediaOps(store))
}

func (svc Service) hydrateGenerationMediaWithOps(ctx context.Context, store *gorm.DB, userID string, input *channelsvc.Input, policy generationsvc.ProviderMediaHydrationPolicy, ops generationsvc.GenerationMediaOps) error {
	if input == nil {
		return nil
	}
	groups := [][]channelsvc.Media{input.ReferenceImages, input.ReferenceVideos, input.ReferenceAudios}
	for groupIndex, group := range groups {
		mediaPolicy := policy
		inlineVision := input.Mode == "text" && ((input.AgentRequests != nil && input.AgentRequests.Canonical != nil) || generationsvc.MetadataString(input.Metadata, "edit") == "layer-planning")
		if groupIndex == 0 && inlineVision {
			mediaPolicy = generationsvc.ProviderMediaHydrationPolicy{ImageOnly: true}
			if input.Config.CapabilityConfig != nil && input.Config.CapabilityConfig.Text != nil {
				limits := input.Config.CapabilityConfig.Text.References
				if len(group) > limits.MaxImages {
					return errors.New("参考图片数量超过当前模型限制")
				}
				mediaPolicy.MaxBytes = limits.MaxImageBytes
			}
		}
		if !inlineVision && len(group) > 0 {
			mode := []string{input.Config.ResolvedMediaTransport.Image, input.Config.ResolvedMediaTransport.Video, input.Config.ResolvedMediaTransport.Audio}[groupIndex]
			var err error
			mediaPolicy, err = generationsvc.ReferenceMediaPolicy(mediaPolicy, mode, input.Mask != nil && groupIndex == 0)
			if err != nil {
				return err
			}
		}
		for index := range group {
			if err := svc.hydrateProviderMedia(ctx, store, ops, userID, &group[index], mediaPolicy); err != nil {
				return err
			}
		}
	}
	if input.Mask != nil {
		maskPolicy := policy
		maskPolicy.RequireURL = false
		maskPolicy.PreferURL = false
		maskPolicy.ForceBase64 = true
		maskPolicy.ExplicitTransport = "base64"
		return svc.hydrateProviderMedia(ctx, store, ops, userID, input.Mask, maskPolicy)
	}
	return nil
}

func (svc Service) hydrateProviderMedia(ctx context.Context, store *gorm.DB, ops generationsvc.GenerationMediaOps, userID string, media *channelsvc.Media, policy generationsvc.ProviderMediaHydrationPolicy) error {
	if media == nil {
		return nil
	}
	resourceID, stored := generationsvc.GenerationMediaResourceID(media.StorageKey)
	if !stored {
		if policy.ExplicitTransport == "url" {
			value := strings.TrimSpace(media.URL)
			if value == "" || strings.HasPrefix(value, "data:") {
				return errors.New("URL 模式需要已上传素材或公网地址，请先把素材上传到画布")
			}
			if _, err := outbound.ValidateOutboundURL(value); err != nil {
				return err
			}
			media.URL = value
			media.DataURL = ""
			return nil
		}
		if policy.ForceBase64 {
			if !strings.HasPrefix(strings.TrimSpace(media.DataURL), "data:") {
				return errors.New("Base64 模式需要已上传素材或内嵌数据，请先把外部链接素材上传到画布")
			}
			media.URL = ""
			return nil
		}
		if policy.RequireURL && strings.HasPrefix(strings.TrimSpace(media.DataURL), "data:") {
			return errors.New("当前 JSON 视频协议的参考素材不能使用内嵌数据，请先上传到对象存储或提供公网素材地址")
		}
		return nil
	}
	object, err := svc.lookupGenerationMedia(store, ops, userID, resourceID)
	if err != nil {
		return err
	}
	if !object.Ready {
		return errors.New("任务参考资源尚未上传完成")
	}
	if policy.ImageOnly && !strings.HasPrefix(strings.ToLower(object.MimeType), "image/") {
		return errors.New("看图资源不是图片")
	}
	if !policy.ImageOnly && policy.MaxBytes > 0 && object.Size > policy.MaxBytes {
		return errors.New("参考图片文件超过当前模型大小限制")
	}
	if policy.ImageOnly && policy.PreferURL && object.ObjectStorage {
		return errors.New("看图必须读取图片字节，不能改发签名地址")
	}
	useObjectURL := policy.RequireURL || (policy.PreferURL && object.ObjectStorage)
	if useObjectURL {
		if svc.deps.Media.ProviderResourceURL == nil {
			return errors.New("生成参考素材地址失败：资源签名能力未配置")
		}
		signedURL, err := svc.deps.Media.ProviderResourceURL(store, object)
		if err != nil {
			return fmt.Errorf("生成参考素材地址失败：%w", err)
		}
		media.URL = signedURL
		media.DataURL = ""
		media.MimeType = kernel.FirstNonBlankRaw(media.MimeType, object.MimeType)
		media.Bytes = object.Size
		media.Width = object.Width
		media.Height = object.Height
		media.DurationMs = object.DurationMs
		return nil
	}
	if !policy.ImageOnly && !policy.ForceBase64 && strings.HasPrefix(strings.TrimSpace(media.DataURL), "data:") {
		return nil
	}
	stream, err := svc.openGenerationMedia(ctx, store, ops, object)
	if err != nil {
		return fmt.Errorf("读取任务参考资源失败：%w", err)
	}
	defer stream.Close()
	resourceLimit, err := svc.mediaReadLimit(store, ops)
	if err != nil {
		return err
	}
	if !policy.ImageOnly && policy.MaxBytes > 0 && policy.MaxBytes < resourceLimit {
		resourceLimit = policy.MaxBytes
	}
	data, err := io.ReadAll(io.LimitReader(stream, resourceLimit+1))
	if err != nil {
		return err
	}
	if int64(len(data)) > resourceLimit {
		return fmt.Errorf("任务参考资源超过读取上限 %d 字节", resourceLimit)
	}
	if policy.ImageOnly && len(data) == 0 {
		return errors.New("看图资源内容为空")
	}
	if policy.ImageOnly && policy.MaxBytes > 0 && int64(len(data)) > policy.MaxBytes {
		return errors.New("参考图片文件超过当前模型大小限制")
	}
	mimeType := generationsvc.NormalizedMediaMimeType(kernel.FirstNonBlankRaw(media.MimeType, object.MimeType), data)
	media.DataURL = generationsvc.MediaDataURL(mimeType, data)
	if policy.ImageOnly || policy.ForceBase64 {
		media.URL = ""
	}
	media.MimeType = mimeType
	media.Bytes = int64(len(data))
	media.Width = object.Width
	media.Height = object.Height
	media.DurationMs = object.DurationMs
	return nil
}

func prepareArkPrivateAssetReferences(ctx context.Context, userID string, input *channelsvc.Input) error {
	if input == nil || input.Mode != "video" || !isArkPrivateAssetVideoConfig(input.Config.InterfaceType) {
		return nil
	}
	if !generationsvc.ParseBool(input.Config.ArkPrivateAssetUpload, false) {
		return nil
	}
	_ = ctx
	_ = userID
	return errors.New("方舟可信素材上传未接入：请关闭 videoArkPrivateAssetUpload，或先配置 IAM 与素材绑定")
}

func isArkPrivateAssetVideoConfig(interfaceType string) bool {
	switch strings.TrimSpace(interfaceType) {
	case "volcengine-ark-image", "volcengine-ark-agent-plan-image":
		return false
	case "volcengine-ark-video", "volcengine-ark-seedance-25", "volcengine-ark-agent-plan-video":
		return true
	default:
		return false
	}
}
