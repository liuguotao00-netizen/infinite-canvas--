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
		inlineVision := input.Mode == "text" && len(input.Messages) > 0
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
	// 视频处理任务水合完成后强校验源视频必须具备服务端权威时长且来自站内资源，防止绕过准入发送未探测源视频。
	if isVideoProcessingInput(input) {
		for _, media := range input.ReferenceVideos {
			if _, stored := generationsvc.GenerationMediaResourceID(media.StorageKey); !stored {
				return errors.New("视频处理源视频必须使用已上传的站内素材")
			}
			if media.DurationMs <= 0 {
				return errors.New("无法读取源视频权威时长，请重新上传后再试")
			}
		}
	}
	if err := svc.hydrateTextMessageMedia(ctx, store, userID, input, policy, ops); err != nil {
		return err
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

func textMessageMediaKind(partType string) (string, bool) {
	switch strings.TrimSpace(partType) {
	case "image_url", "input_image":
		return "image", true
	case "video_url", "input_video":
		return "video", true
	case "audio_url":
		return "audio", true
	default:
		return "", false
	}
}

// contentMediaParts 统一解包多模态消息分片，同时支持 JSON 解码得到的 []any 与 Go 内存直传的 []map[string]any。
func contentMediaParts(content any) ([]any, bool) {
	switch typed := content.(type) {
	case []any:
		return typed, true
	case []map[string]any:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = item
		}
		return out, true
	default:
		return nil, false
	}
}

func messagePartString(value any) string {
	text, ok := value.(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(text)
}

func resourceIDFromResourceFileURL(value string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return ""
	}
	if index := strings.IndexAny(trimmed, "?#"); index >= 0 {
		trimmed = trimmed[:index]
	}
	const prefix = "/api/resources/"
	const suffix = "/file"
	if !strings.HasPrefix(trimmed, prefix) || !strings.HasSuffix(trimmed, suffix) {
		return ""
	}
	id := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(trimmed, prefix), suffix))
	if id == "" || strings.Contains(id, "/") {
		return ""
	}
	return id
}

// messageMediaFromPart 从结构化消息分片中提取参考媒体；resource:<id> 引用交给后续按协议补全，
// 内嵌 data URL 保留原样，外链地址不读取。
func messageMediaFromPart(kind string, raw any) (*channelsvc.Media, map[string]any) {
	object, isObject := raw.(map[string]any)
	url := ""
	storageKey := ""
	mimeType := ""
	name := ""
	if isObject {
		url = messagePartString(object["url"])
		storageKey = messagePartString(object["storageKey"])
		if storageKey == "" {
			if resourceID := strings.TrimPrefix(messagePartString(object["resourceId"]), "resource:"); resourceID != "" {
				storageKey = "resource:" + resourceID
			}
		}
		mimeType = messagePartString(object["mimeType"])
		name = messagePartString(object["name"])
	} else {
		url = messagePartString(raw)
	}
	if storageKey == "" {
		if strings.HasPrefix(url, "resource:") {
			storageKey, url = url, ""
		} else if resourceID := resourceIDFromResourceFileURL(url); resourceID != "" {
			storageKey, url = "resource:"+resourceID, ""
		}
	}
	if storageKey == "" && url == "" {
		return nil, object
	}
	media := &channelsvc.Media{StorageKey: storageKey, MimeType: mimeType, Type: mimeType, Name: name}
	if strings.HasPrefix(strings.ToLower(url), "data:") {
		media.DataURL = url
	} else {
		media.URL = url
	}
	return media, object
}

func (svc Service) messageMediaPolicy(input *channelsvc.Input, policy generationsvc.ProviderMediaHydrationPolicy, kind string) (generationsvc.ProviderMediaHydrationPolicy, error) {
	transportMode := ""
	switch kind {
	case "image":
		transportMode = input.Config.ResolvedMediaTransport.Image
	case "video":
		transportMode = input.Config.ResolvedMediaTransport.Video
	case "audio":
		transportMode = input.Config.ResolvedMediaTransport.Audio
	}
	var limits *channelsvc.TextReferenceConfig
	if input.Config.CapabilityConfig != nil && input.Config.CapabilityConfig.Text != nil {
		limits = &input.Config.CapabilityConfig.Text.References
	}
	if transportMode != "" {
		resolved, err := generationsvc.ReferenceMediaPolicy(policy, transportMode, false)
		if err != nil {
			return resolved, err
		}
		if limits != nil {
			if kind == "image" && limits.MaxImageBytes > 0 {
				resolved.MaxBytes = limits.MaxImageBytes
			}
			if kind == "video" && limits.MaxVideoBytes > 0 {
				resolved.MaxBytes = limits.MaxVideoBytes
			}
		}
		return resolved, nil
	}
	if kind == "image" {
		if policy.RequireURL {
			if limits != nil && limits.MaxImageBytes > 0 {
				policy.MaxBytes = limits.MaxImageBytes
			}
			return policy, nil
		}
		// 看图为默认协议语义：读取图片字节内联，避免要求上游回源站资源地址。
		inline := generationsvc.ProviderMediaHydrationPolicy{ImageOnly: true}
		if limits != nil {
			inline.MaxBytes = limits.MaxImageBytes
		}
		return inline, nil
	}
	if limits != nil && kind == "video" && limits.MaxVideoBytes > 0 {
		policy.MaxBytes = limits.MaxVideoBytes
	}
	return policy, nil
}

// hydrateTextMessageMedia 让 canvas_text 消息中的参考媒体走与图片/视频任务相同的协议策略：
// 前端只上传并传 resource:<id>，服务端按实际协议与渠道传输配置决定输出 URL 还是内联数据。
func (svc Service) hydrateTextMessageMedia(ctx context.Context, store *gorm.DB, userID string, input *channelsvc.Input, policy generationsvc.ProviderMediaHydrationPolicy, ops generationsvc.GenerationMediaOps) error {
	if input == nil || input.Mode != "text" || len(input.Messages) == 0 {
		return nil
	}
	var limits *channelsvc.TextReferenceConfig
	if input.Config.CapabilityConfig != nil && input.Config.CapabilityConfig.Text != nil {
		limits = &input.Config.CapabilityConfig.Text.References
	}
	counts := map[string]int{}
	for messageIndex := range input.Messages {
		parts, ok := contentMediaParts(input.Messages[messageIndex].Content)
		if !ok {
			continue
		}
		for partIndex := range parts {
			part, ok := parts[partIndex].(map[string]any)
			if !ok {
				continue
			}
			kind, ok := textMessageMediaKind(messagePartString(part["type"]))
			if !ok {
				continue
			}
			raw, exists := part[kind+"_url"]
			if !exists {
				continue
			}
			media, object := messageMediaFromPart(kind, raw)
			if media == nil {
				continue
			}
			counts[kind]++
			if limits != nil {
				switch kind {
				case "image":
					if limits.MaxImages <= 0 {
						return errors.New("当前文字模型不支持图片输入")
					}
					if counts[kind] > limits.MaxImages {
						return fmt.Errorf("当前文字模型最多发送 %d 张图片", limits.MaxImages)
					}
				case "video":
					if limits.MaxVideos <= 0 {
						return errors.New("当前文字模型未开启视频识别")
					}
					if counts[kind] > limits.MaxVideos {
						return fmt.Errorf("当前文字模型最多识别 %d 个参考视频", limits.MaxVideos)
					}
				}
			}
			mediaPolicy, err := svc.messageMediaPolicy(input, policy, kind)
			if err != nil {
				return err
			}
			if err := svc.hydrateProviderMedia(ctx, store, ops, userID, media, mediaPolicy); err != nil {
				return err
			}
			value := strings.TrimSpace(media.DataURL)
			if value == "" {
				value = strings.TrimSpace(media.URL)
			}
			if value == "" {
				return errors.New("参考媒体资源不可用")
			}
			if object != nil {
				object["url"] = value
				delete(object, "storageKey")
				delete(object, "resourceId")
				part[kind+"_url"] = object
			} else {
				part[kind+"_url"] = map[string]any{"url": value}
			}
			parts[partIndex] = part
		}
		input.Messages[messageIndex].Content = parts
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
	// 优先以服务端权威元数据覆写客户端尺寸与时长（包括已带 data: URL 的提前返回分支），防止客户端伪造 DurationMs。
	applyAuthoritativeMediaMeta(media, object)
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
		applyAuthoritativeMediaMeta(media, object)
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
	applyAuthoritativeMediaMeta(media, object)
	media.Bytes = int64(len(data))
	return nil
}

func applyAuthoritativeMediaMeta(media *channelsvc.Media, object generationsvc.GenerationMediaObject) {
	if media == nil {
		return
	}
	media.Bytes = object.Size
	if object.Width > 0 && object.Height > 0 {
		media.Width = object.Width
		media.Height = object.Height
	}
	// 始终保留服务端权威时长，服务端未知（0）时清零客户端伪造值。
	media.DurationMs = object.DurationMs
}

func isVideoProcessingInput(input *channelsvc.Input) bool {
	if input == nil || input.Mode != "video" {
		return false
	}
	if input.Config.CapabilityConfig != nil && input.Config.CapabilityConfig.Video != nil && input.Config.CapabilityConfig.Video.Processing != nil {
		return true
	}
	if input.Metadata != nil {
		if flag, ok := input.Metadata["videoProcessing"].(bool); ok && flag {
			return true
		}
	}
	return false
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
