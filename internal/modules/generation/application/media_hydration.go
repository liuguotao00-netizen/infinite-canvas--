package application

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"gorm.io/gorm"

	channelsvc "mfncanvas/internal/modules/channels/service"
	generationsvc "mfncanvas/internal/modules/generation/service"
	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/outbound"
)

const (
	// ephemeralHydratedMediaTTL 是压缩/EXIF 扶正后衍生参考图在对象存储中的短效签名 URL 有效期。
	ephemeralHydratedMediaTTL = 30 * time.Minute
	// jpegExifProbeBytes 仅预读 JPEG 头部前 64KB 即可覆盖 APP1 EXIF 段，避免无旋转大图全量读入内存。
	jpegExifProbeBytes = 64 * 1024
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
	if input.Mask != nil {
		return generationsvc.ProviderMediaHydrationPolicy{}
	}
	policy := generationsvc.ProviderMediaHydrationPolicy{}
	if adapter, ok := channelsvc.ProtocolAdapterForContext(ctx, input.Config.InterfaceType); ok {
		meta := adapter.Metadata()
		policy.RequireURL = meta.RequiresPublicMediaURLs
		policy.PreferURL = meta.RequiresPublicMediaURLs || meta.PrefersPublicMediaURLs
	}
	return policy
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
			// 补齐 image / video 模式下参考图的模型字节上限，确保水合阶段压缩与超限校验使用准确上限。
			if groupIndex == 0 && input.Config.CapabilityConfig != nil {
				switch input.Mode {
				case "image":
					if input.Config.CapabilityConfig.Image != nil && input.Config.CapabilityConfig.Image.References.MaxImageBytes > 0 {
						mediaPolicy.MaxBytes = input.Config.CapabilityConfig.Image.References.MaxImageBytes
					}
				case "video":
					if input.Config.CapabilityConfig.Video != nil && input.Config.CapabilityConfig.Video.References.MaxImageBytes > 0 {
						mediaPolicy.MaxBytes = input.Config.CapabilityConfig.Video.References.MaxImageBytes
					}
				}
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
	isImageObject := strings.HasPrefix(strings.ToLower(object.MimeType), "image/")
	canAutoCompressImage := isImageObject && svc.imageCompressEnabled()
	if !policy.ImageOnly && !canAutoCompressImage && policy.MaxBytes > 0 && object.Size > policy.MaxBytes {
		return errors.New("参考图片文件超过当前模型大小限制")
	}
	if policy.ImageOnly && policy.PreferURL && object.ObjectStorage {
		return errors.New("看图必须读取图片字节，不能改发签名地址")
	}
	useObjectURL := policy.RequireURL || (policy.PreferURL && object.ObjectStorage)
	if useObjectURL {
		// URL 模式下若对象为图片且允许自动压缩/EXIF 扶正，先按需检查是否需要生成内存衍生图并发布短效签名 URL。
		if isImageObject && canAutoCompressImage {
			handled, transformErr := svc.tryHydrateTransformedObjectURL(ctx, store, ops, object, media, policy)
			if transformErr != nil {
				return transformErr
			}
			if handled {
				return nil
			}
		}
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
	data, err := svc.readGenerationMediaBytes(ctx, store, ops, object, policy, canAutoCompressImage)
	if err != nil {
		return err
	}
	if policy.ImageOnly && len(data) == 0 {
		return errors.New("看图资源内容为空")
	}
	mimeType := generationsvc.NormalizedMediaMimeType(kernel.FirstNonBlankRaw(media.MimeType, object.MimeType), data)
	var compressed *generationsvc.CompressedImageResult
	if strings.HasPrefix(strings.ToLower(mimeType), "image/") {
		res := svc.compressHydratedReferenceImage(ctx, data, mimeType, policy.MaxBytes)
		if res.Changed {
			data = res.Data
			mimeType = res.MimeType
			compressed = &res
		}
	}
	if policy.MaxBytes > 0 && int64(len(data)) > policy.MaxBytes {
		return errors.New("参考图片文件超过当前模型大小限制")
	}
	media.DataURL = generationsvc.MediaDataURL(mimeType, data)
	if policy.ImageOnly || policy.ForceBase64 {
		media.URL = ""
	}
	media.MimeType = mimeType
	applyAuthoritativeMediaMeta(media, object)
	// 若图片已执行缩放或 EXIF 旋转，用变换后的最新宽高与字节数覆盖，绝不回退原图旧宽高。
	if compressed != nil && compressed.Width > 0 && compressed.Height > 0 {
		media.Width = compressed.Width
		media.Height = compressed.Height
	}
	media.Bytes = int64(len(data))
	return nil
}

// tryHydrateTransformedObjectURL 在 URL 传输模式下检查图片是否触发体积压缩或 JPEG EXIF 扶正：
// 若仅因 JPEG 可能含 EXIF 而探头且前 64KB 确认 Orientation <= 1，立即返回 handled=false 复用原图签名 URL；
// 若确实产生衍生变换，优先走 PublishEphemeralMedia 生成短效签名 URL，否则对非 RequireURL 协议安全回退 DataURL。
func (svc Service) tryHydrateTransformedObjectURL(
	ctx context.Context,
	store *gorm.DB,
	ops generationsvc.GenerationMediaOps,
	object generationsvc.GenerationMediaObject,
	media *channelsvc.Media,
	policy generationsvc.ProviderMediaHydrationPolicy,
) (bool, error) {
	exceedsMax := policy.MaxBytes > 0 && object.Size > policy.MaxBytes
	reachesTrigger := object.Size >= svc.imageCompressTriggerBytes()
	isJPEG := isJPEGMimeType(kernel.FirstNonBlankRaw(media.MimeType, object.MimeType))
	if !exceedsMax && !reachesTrigger && !isJPEG {
		return false, nil
	}
	stream, err := svc.openGenerationMedia(ctx, store, ops, object)
	if err != nil {
		return false, fmt.Errorf("读取任务参考资源失败：%w", err)
	}
	defer stream.Close()

	resourceLimit, err := svc.mediaReadLimit(store, ops)
	if err != nil {
		return false, err
	}

	var data []byte
	if !exceedsMax && !reachesTrigger && isJPEG {
		// 仅需探测 EXIF Orientation：先读前 64KB，无旋转标记时直接退出，避免不必要的大图全量读取。
		probeLimit := int64(jpegExifProbeBytes)
		if resourceLimit < probeLimit {
			probeLimit = resourceLimit
		}
		head, readErr := io.ReadAll(io.LimitReader(stream, probeLimit))
		if readErr != nil {
			return false, readErr
		}
		if generationsvc.ReadJPEGExifOrientation(head) <= 1 {
			return false, nil
		}
		restLimit := resourceLimit - int64(len(head))
		if restLimit < 0 {
			restLimit = 0
		}
		rest, restErr := io.ReadAll(io.LimitReader(stream, restLimit+1))
		if restErr != nil {
			return false, restErr
		}
		if int64(len(head))+int64(len(rest)) > resourceLimit {
			return false, fmt.Errorf("任务参考资源超过读取上限 %d 字节", resourceLimit)
		}
		data = make([]byte, 0, len(head)+len(rest))
		data = append(data, head...)
		data = append(data, rest...)
	} else {
		var readErr error
		data, readErr = io.ReadAll(io.LimitReader(stream, resourceLimit+1))
		if readErr != nil {
			return false, readErr
		}
		if int64(len(data)) > resourceLimit {
			return false, fmt.Errorf("任务参考资源超过读取上限 %d 字节", resourceLimit)
		}
	}

	mimeType := generationsvc.NormalizedMediaMimeType(kernel.FirstNonBlankRaw(media.MimeType, object.MimeType), data)
	res := svc.compressHydratedReferenceImage(ctx, data, mimeType, policy.MaxBytes)
	if policy.MaxBytes > 0 && int64(len(res.Data)) > policy.MaxBytes {
		return false, errors.New("参考图片文件超过当前模型大小限制")
	}
	if !res.Changed {
		return false, nil
	}

	if svc.deps.Media.PublishEphemeralMedia != nil {
		sum := sha256.Sum256(res.Data)
		ephemeralURL, pubErr := svc.deps.Media.PublishEphemeralMedia(ctx, hex.EncodeToString(sum[:]), res.MimeType, res.Data, ephemeralHydratedMediaTTL)
		if pubErr != nil {
			if !policy.RequireURL {
				media.DataURL = generationsvc.MediaDataURL(res.MimeType, res.Data)
				media.URL = ""
			} else {
				return false, fmt.Errorf("发布衍生参考图签名地址失败：%w", pubErr)
			}
		} else {
			media.URL = ephemeralURL
			media.DataURL = ""
		}
	} else if !policy.RequireURL {
		media.DataURL = generationsvc.MediaDataURL(res.MimeType, res.Data)
		media.URL = ""
	} else if exceedsMax {
		return false, errors.New("生成衍生参考图签名地址失败：未配置临时对象发布能力")
	} else {
		// RequireURL 且未注入 PublishEphemeralMedia 且原图未超模型上限：回退原对象签名地址。
		return false, nil
	}

	media.MimeType = res.MimeType
	applyAuthoritativeMediaMeta(media, object)
	if res.Width > 0 && res.Height > 0 {
		media.Width = res.Width
		media.Height = res.Height
	}
	media.Bytes = int64(len(res.Data))
	return true, nil
}

func (svc Service) readGenerationMediaBytes(
	ctx context.Context,
	store *gorm.DB,
	ops generationsvc.GenerationMediaOps,
	object generationsvc.GenerationMediaObject,
	policy generationsvc.ProviderMediaHydrationPolicy,
	canAutoCompressImage bool,
) ([]byte, error) {
	stream, err := svc.openGenerationMedia(ctx, store, ops, object)
	if err != nil {
		return nil, fmt.Errorf("读取任务参考资源失败：%w", err)
	}
	defer stream.Close()
	resourceLimit, err := svc.mediaReadLimit(store, ops)
	if err != nil {
		return nil, err
	}
	if !policy.ImageOnly && !canAutoCompressImage && policy.MaxBytes > 0 && policy.MaxBytes < resourceLimit {
		resourceLimit = policy.MaxBytes
	}
	data, err := io.ReadAll(io.LimitReader(stream, resourceLimit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > resourceLimit {
		return nil, fmt.Errorf("任务参考资源超过读取上限 %d 字节", resourceLimit)
	}
	return data, nil
}

func isJPEGMimeType(mimeType string) bool {
	lower := strings.ToLower(strings.TrimSpace(mimeType))
	return lower == "image/jpeg" || lower == "image/jpg" || bytes.Equal([]byte(lower), []byte("image/pjpeg"))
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
	if input == nil || input.Mode != "video" {
		return nil
	}
	if !generationsvc.ParseBool(input.Config.ArkPrivateAssetUpload, false) {
		return nil
	}
	_ = ctx
	_ = userID
	return errors.New("方舟可信素材上传未接入：请关闭 videoArkPrivateAssetUpload，或先配置 IAM 与素材绑定")
}
