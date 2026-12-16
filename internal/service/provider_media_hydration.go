package service

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"mfncanvas/internal/generation"
	"mfncanvas/internal/model"
	"mfncanvas/internal/outbound"
	"mfncanvas/internal/repository"

	"gorm.io/gorm"
)

// 生成输入媒体的准备：把 resource:/server: 引用换成供应商可读的签名 URL 或 data URL。
// 遮罩强制走字节。看图压缩仍未接入。

type providerMediaHydrationPolicy struct {
	forceBase64       bool
	explicitTransport string
	requireURL        bool
	preferURL         bool
	imageOnly         bool
	maxBytes          int64
}

type generationMediaObject struct {
	ID            string
	OwnerID       string
	MimeType      string
	Size          int64
	Width         int
	Height        int
	DurationMs    int64
	Ready         bool
	ObjectStorage bool
	PublicURL     string
}

var (
	generationMediaMu         sync.Mutex
	loadGenerationMediaObject = defaultLoadGenerationMediaObject
	openGenerationMediaObject = defaultOpenGenerationMediaObject
	generationMediaByteLimit  = defaultGenerationMediaByteLimit
)

func defaultGenerationMediaByteLimit() int64 {
	limit := megabytes(requireRuntimePolicy().Resource.ResourceUploadMB)
	if limit <= 0 {
		return megabytes(DefaultRuntimePolicy().Resource.ResourceUploadMB)
	}
	return limit
}

func mediaReadLimit() int64 {
	generationMediaMu.Lock()
	limitFn := generationMediaByteLimit
	generationMediaMu.Unlock()
	limit := limitFn()
	if limit <= 0 {
		return megabytes(DefaultRuntimePolicy().Resource.ResourceUploadMB)
	}
	return limit
}

func lookupGenerationMedia(userID, resourceID string) (generationMediaObject, error) {
	generationMediaMu.Lock()
	load := loadGenerationMediaObject
	generationMediaMu.Unlock()
	return load(userID, resourceID)
}

func openGenerationMedia(object generationMediaObject) (io.ReadCloser, error) {
	generationMediaMu.Lock()
	open := openGenerationMediaObject
	generationMediaMu.Unlock()
	return open(object)
}

func defaultLoadGenerationMediaObject(userID, resourceID string) (generationMediaObject, error) {
	if resource, err := repository.GetResource(resourceID); err == nil {
		if resource.Status != model.ResourceStatusReady {
			return generationMediaObject{}, errors.New("任务参考资源尚未上传完成")
		}
		owner := strings.TrimSpace(resource.UserID)
		if owner != "" && owner != strings.TrimSpace(userID) {
			return generationMediaObject{}, errors.New("读取任务参考资源失败：无权访问")
		}
		return generationMediaObject{
			ID: resource.ID, OwnerID: owner, MimeType: resource.MimeType, Size: resource.Size,
			Width: resource.Width, Height: resource.Height, DurationMs: resource.DurationMs, Ready: true,
			ObjectStorage: resourceUsesObjectStorage(resource), PublicURL: resource.PublicURL,
		}, nil
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return generationMediaObject{}, fmt.Errorf("读取任务参考资源失败：%w", err)
	}
	object, err := repository.GetStorageObject(resourceID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return generationMediaObject{}, fmt.Errorf("读取任务参考资源失败：%w", err)
		}
		return generationMediaObject{}, fmt.Errorf("读取任务参考资源失败：%w", err)
	}
	if strings.TrimSpace(object.DeletedAt) != "" {
		return generationMediaObject{}, errors.New("任务参考资源尚未上传完成")
	}
	owner := strings.TrimSpace(object.CreatedBy)
	if owner != "" && owner != strings.TrimSpace(userID) {
		return generationMediaObject{}, errors.New("读取任务参考资源失败：无权访问")
	}
	return generationMediaObject{
		ID: object.ID, OwnerID: owner, MimeType: object.MimeType, Size: object.Bytes,
		Width: object.Width, Height: object.Height, Ready: true,
		ObjectStorage: storageObjectUsesObjectStorage(object), PublicURL: object.PublicURL,
	}, nil
}

func defaultOpenGenerationMediaObject(object generationMediaObject) (io.ReadCloser, error) {
	if resource, err := repository.GetResource(object.ID); err == nil {
		stream, openErr := OpenResourceRange(resource, "")
		if openErr != nil {
			return nil, openErr
		}
		if stream.Body == nil {
			return nil, errors.New("读取任务参考资源失败")
		}
		return stream.Body, nil
	}
	downloaded, err := DownloadStorageObject(object.ID, "")
	if err != nil {
		return nil, err
	}
	if downloaded.Stream == nil {
		return nil, errors.New("读取任务参考资源失败")
	}
	return downloaded.Stream, nil
}

func resourceUsesObjectStorage(resource model.Resource) bool {
	provider := strings.ToLower(strings.TrimSpace(resource.Provider))
	return provider != "" && provider != "local" && provider != model.StorageProviderTypeLocal && provider != localStorageProviderID
}

func storageObjectUsesObjectStorage(object model.StorageObject) bool {
	provider := strings.ToLower(strings.TrimSpace(object.ProviderID))
	vendor := strings.ToLower(strings.TrimSpace(object.Vendor))
	if provider == "" || provider == localStorageProviderID || provider == model.StorageProviderTypeLocal {
		return false
	}
	if vendor == model.StorageVendorLocal || vendor == model.StorageProviderTypeLocal {
		return false
	}
	return true
}

func prepareCanvasGenerationMedia(ctx context.Context, userID string, input *generation.Input) error {
	if input == nil {
		return nil
	}
	if input.Mode == "video" && metadataString(input.Metadata, "videoDraftProviderTaskId") != "" {
		return nil
	}
	if err := applyResolvedMediaTransport(input); err != nil {
		return err
	}
	if err := validateReferenceTransportProtocol(ctx, *input); err != nil {
		return err
	}
	if err := hydrateGenerationMedia(userID, input, providerMediaHydrationPolicyFor(ctx, *input)); err != nil {
		return err
	}
	return prepareArkPrivateAssetReferences(ctx, userID, input)
}

func providerMediaHydrationPolicyFor(ctx context.Context, input generation.Input) providerMediaHydrationPolicy {
	policy := providerMediaHydrationPolicy{preferURL: providerPrefersMediaURLs(input.Config.InterfaceType, input)}
	switch model.ChannelInterfaceType(strings.TrimSpace(input.Config.InterfaceType)) {
	case model.ChannelInterfaceNewAPIVideo, model.ChannelInterfaceNewAPIChannel1, model.ChannelInterfaceNewAPIChannel2,
		model.ChannelInterfaceVolcengineArkVideo, model.ChannelInterfaceVolcengineArkSeedance25, model.ChannelInterfaceVolcengineArkAgentPlanVideo,
		model.ChannelInterfaceMiniMaxVideo:
		policy.requireURL = true
		policy.preferURL = true
	}
	if adapter, ok := generation.ProtocolAdapterForContext(ctx, input.Config.InterfaceType); ok && adapter.Metadata().RequiresPublicMediaURLs {
		policy.requireURL = true
		policy.preferURL = true
	}
	if input.Mask != nil {
		policy.requireURL = false
		policy.preferURL = false
	}
	return policy
}

func providerPrefersMediaURLs(interfaceType string, input generation.Input) bool {
	if input.Mask != nil {
		return false
	}
	switch model.ChannelInterfaceType(strings.TrimSpace(interfaceType)) {
	case model.ChannelInterfaceChatCompletion, model.ChannelInterfaceOpenAIResponse, model.ChannelInterfaceClaudeAPI,
		model.ChannelInterfaceGrokImage, model.ChannelInterfaceVolcengineArkImage, model.ChannelInterfaceVolcengineArkAgentPlanImage,
		model.ChannelInterfaceXAIVideo, model.ChannelInterfaceNovitaVideo, model.ChannelInterfaceMiniMaxVideo,
		model.ChannelInterfaceNewAPIVideo, model.ChannelInterfaceNewAPIChannel1, model.ChannelInterfaceNewAPIChannel2,
		model.ChannelInterfaceVolcengineArkVideo, model.ChannelInterfaceVolcengineArkSeedance25, model.ChannelInterfaceVolcengineArkAgentPlanVideo,
		model.ChannelInterfaceDoubaoStreamingTTS:
		return true
	default:
		return false
	}
}

func hydrateGenerationMedia(userID string, input *generation.Input, policy providerMediaHydrationPolicy) error {
	if input == nil {
		return nil
	}
	groups := [][]generation.Media{input.ReferenceImages, input.ReferenceVideos, input.ReferenceAudios}
	for groupIndex, group := range groups {
		mediaPolicy := policy
		inlineVision := input.Mode == "text" && ((input.AgentRequests != nil && input.AgentRequests.Canonical != nil) || metadataString(input.Metadata, "edit") == "layer-planning")
		if groupIndex == 0 && inlineVision {
			mediaPolicy = providerMediaHydrationPolicy{imageOnly: true}
			if input.Config.CapabilityConfig != nil && input.Config.CapabilityConfig.Text != nil {
				limits := input.Config.CapabilityConfig.Text.References
				if len(group) > limits.MaxImages {
					return errors.New("参考图片数量超过当前模型限制")
				}
				mediaPolicy.maxBytes = limits.MaxImageBytes
			}
		}
		if !inlineVision && len(group) > 0 {
			mode := []string{input.Config.ResolvedMediaTransport.Image, input.Config.ResolvedMediaTransport.Video, input.Config.ResolvedMediaTransport.Audio}[groupIndex]
			var err error
			mediaPolicy, err = referenceMediaPolicy(mediaPolicy, mode, input.Mask != nil && groupIndex == 0)
			if err != nil {
				return err
			}
		}
		for index := range group {
			if err := hydrateProviderMedia(userID, &group[index], mediaPolicy); err != nil {
				return err
			}
		}
	}
	if input.Mask != nil {
		maskPolicy := policy
		maskPolicy.requireURL = false
		maskPolicy.preferURL = false
		maskPolicy.forceBase64 = true
		maskPolicy.explicitTransport = "base64"
		return hydrateProviderMedia(userID, input.Mask, maskPolicy)
	}
	return nil
}

func referenceMediaPolicy(policy providerMediaHydrationPolicy, mode string, hasMask bool) (providerMediaHydrationPolicy, error) {
	switch mode {
	case "url":
		if hasMask {
			return policy, errors.New("带遮罩的图片编辑需要文件素材，请将图片发送方式设为协议默认")
		}
		policy.requireURL = true
		policy.preferURL = true
		policy.explicitTransport = "url"
	case "base64":
		if policy.requireURL {
			return policy, errors.New("当前协议要求公网素材 URL，不能使用 Base64；请改为 URL 或协议默认")
		}
		policy.preferURL = false
		policy.forceBase64 = true
		policy.explicitTransport = "base64"
	case "":
	default:
		return policy, fmt.Errorf("无效的参考素材发送方式")
	}
	return policy, nil
}

func hydrateProviderMedia(userID string, media *generation.Media, policy providerMediaHydrationPolicy) error {
	if media == nil {
		return nil
	}
	resourceID, stored := generationMediaResourceID(media.StorageKey)
	if !stored {
		if policy.explicitTransport == "url" {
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
		if policy.forceBase64 {
			if !strings.HasPrefix(strings.TrimSpace(media.DataURL), "data:") {
				return errors.New("Base64 模式需要已上传素材或内嵌数据，请先把外部链接素材上传到画布")
			}
			media.URL = ""
			return nil
		}
		if policy.requireURL && strings.HasPrefix(strings.TrimSpace(media.DataURL), "data:") {
			return errors.New("当前 JSON 视频协议的参考素材不能使用内嵌数据，请先上传到对象存储或提供公网素材地址")
		}
		return nil
	}
	object, err := lookupGenerationMedia(userID, resourceID)
	if err != nil {
		return err
	}
	if !object.Ready {
		return errors.New("任务参考资源尚未上传完成")
	}
	if policy.imageOnly && !strings.HasPrefix(strings.ToLower(object.MimeType), "image/") {
		return errors.New("看图资源不是图片")
	}
	if !policy.imageOnly && policy.maxBytes > 0 && object.Size > policy.maxBytes {
		return errors.New("参考图片文件超过当前模型大小限制")
	}
	if policy.imageOnly && policy.preferURL && object.ObjectStorage {
		return errors.New("看图必须读取图片字节，不能改发签名地址")
	}
	useObjectURL := policy.requireURL || (policy.preferURL && object.ObjectStorage)
	if useObjectURL {
		signedURL, ok := providerStorageMediaURL(object)
		if !ok {
			return errors.New("生成参考素材地址失败")
		}
		media.URL = signedURL
		media.DataURL = ""
		media.MimeType = firstNonEmpty(media.MimeType, object.MimeType)
		media.Bytes = object.Size
		media.Width = object.Width
		media.Height = object.Height
		media.DurationMs = object.DurationMs
		return nil
	}
	if !policy.imageOnly && !policy.forceBase64 && strings.HasPrefix(strings.TrimSpace(media.DataURL), "data:") {
		return nil
	}
	stream, err := openGenerationMedia(object)
	if err != nil {
		return fmt.Errorf("读取任务参考资源失败：%w", err)
	}
	defer stream.Close()
	resourceLimit := mediaReadLimit()
	if !policy.imageOnly && policy.maxBytes > 0 {
		resourceLimit = min(resourceLimit, policy.maxBytes)
	}
	data, err := io.ReadAll(io.LimitReader(stream, resourceLimit+1))
	if err != nil {
		return err
	}
	if int64(len(data)) > resourceLimit {
		return fmt.Errorf("任务参考资源超过读取上限 %d 字节", resourceLimit)
	}
	if policy.imageOnly && len(data) == 0 {
		return errors.New("看图资源内容为空")
	}
	if policy.imageOnly && policy.maxBytes > 0 && int64(len(data)) > policy.maxBytes {
		return errors.New("参考图片文件超过当前模型大小限制")
	}
	mimeType := normalizedMediaMimeType(firstNonEmpty(media.MimeType, object.MimeType), data)
	media.DataURL = mediaDataURL(mimeType, data)
	if policy.imageOnly || policy.forceBase64 {
		media.URL = ""
	}
	media.MimeType = mimeType
	media.Bytes = int64(len(data))
	media.Width = object.Width
	media.Height = object.Height
	media.DurationMs = object.DurationMs
	return nil
}

func generationMediaResourceID(storageKey string) (string, bool) {
	storageKey = strings.TrimSpace(storageKey)
	for _, prefix := range []string{"resource:", "server:"} {
		if strings.HasPrefix(storageKey, prefix) {
			id := strings.TrimSpace(strings.TrimPrefix(storageKey, prefix))
			return id, id != ""
		}
	}
	return "", false
}

func providerStorageMediaURL(object generationMediaObject) (string, bool) {
	value := strings.TrimSpace(object.PublicURL)
	parsed, err := url.Parse(value)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", false
	}
	return value, true
}

func normalizedMediaMimeType(declared string, data []byte) string {
	declared = strings.TrimSpace(strings.Split(declared, ";")[0])
	if declared != "" && declared != "application/octet-stream" {
		return declared
	}
	detected := strings.TrimSpace(strings.Split(http.DetectContentType(data), ";")[0])
	if detected == "" {
		return "application/octet-stream"
	}
	return detected
}

func mediaDataURL(mimeType string, data []byte) string {
	mimeType = strings.TrimSpace(mimeType)
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	return "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(data)
}
