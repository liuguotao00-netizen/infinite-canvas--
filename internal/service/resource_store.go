package service

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"path"
	"strings"
	"time"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"

	"github.com/google/uuid"
	"golang.org/x/image/webp"
	"gorm.io/gorm"
)

// StoredResource 写入后的对外引用（影策同构合同）。
type StoredResource struct {
	ID         string
	URL        string
	StorageKey string
	Bytes      int64
	MimeType   string
	Width      int
	Height     int
	DurationMs int64
}

// StoreGeneratedResource 将生成字节落入 Resource（无 OSS 时默认本机）。
// 对齐影策：图片缺宽高时 DecodeConfig；视频/音频缺规格时 ffprobe，探测不到保持未知。
func StoreGeneratedResource(userID, mimeType string, data []byte, width, height int, durationMs int64) (StoredResource, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return StoredResource{}, errors.New("生成结果无法保存为存储引用")
	}
	if len(data) == 0 {
		return StoredResource{}, errors.New("上游返回空作品")
	}
	mimeType = strings.TrimSpace(strings.Split(mimeType, ";")[0])
	if mimeType == "" {
		mimeType = http.DetectContentType(data)
	}
	kind := normalizeResourceKind("", mimeType)
	if kind == "image" && (width <= 0 || height <= 0) {
		if decodedWidth, decodedHeight := imageDimensions(data); decodedWidth > 0 && decodedHeight > 0 {
			width, height = decodedWidth, decodedHeight
		}
	}
	resource, err := storeResourceBytes(userID, kind, "generated"+extensionForContentType(mimeType), mimeType, data, width, height, durationMs, nil)
	if err != nil {
		return StoredResource{}, err
	}
	return toStoredResource(resource), nil
}

// UploadUserResource 用户上传硬切进 Resource；idempotencyKey 非空时按 UploadKey 幂等。
// width/height/durationMs 对齐影策：由前端上报；图片缺失时 DecodeConfig，视频/音频缺失时 ffprobe。
func UploadUserResource(userID, fileName, mimeType string, data []byte, idempotencyKey string, width, height int, durationMs int64) (StoredResource, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return StoredResource{}, errors.New(MsgLoginRequired)
	}
	if len(data) == 0 {
		return StoredResource{}, errors.New("请选择要上传的文件")
	}
	mimeType = strings.TrimSpace(strings.Split(mimeType, ";")[0])
	if mimeType == "" {
		mimeType = http.DetectContentType(data)
	}
	kind := normalizeResourceKind("", mimeType)
	if strings.TrimSpace(fileName) == "" {
		fileName = "upload" + extensionForContentType(mimeType)
	}
	if kind == "image" && (width <= 0 || height <= 0) {
		if decodedWidth, decodedHeight := imageDimensions(data); decodedWidth > 0 && decodedHeight > 0 {
			width, height = decodedWidth, decodedHeight
		}
	}
	uploadKey := normalizedResourceUploadKey(idempotencyKey)
	if uploadKey != nil {
		existing, err := repository.GetResourceByUploadKey(userID, *uploadKey)
		if err == nil {
			if existing.Status == model.ResourceStatusPending {
				return StoredResource{}, errors.New("相同文件正在上传，请稍后重试")
			}
			if existing.Status == model.ResourceStatusReady {
				return toStoredResource(&existing), nil
			}
			// failed / 其它：允许同键重试，清掉旧行再写
			_ = repository.DeleteResourceRow(existing.ID)
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return StoredResource{}, err
		}
	}
	resource, err := storeResourceBytes(userID, kind, fileName, mimeType, data, width, height, durationMs, uploadKey)
	if err != nil {
		return StoredResource{}, err
	}
	return toStoredResource(resource), nil
}

// imageDimensions 对齐影策：从图片字节探测宽高；失败返回 0,0。
func imageDimensions(data []byte) (int, int) {
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		// webp 不在标准库，单独尝试。
		if cfg, err := webp.DecodeConfig(bytes.NewReader(data)); err == nil {
			return cfg.Width, cfg.Height
		}
		return 0, 0
	}
	return config.Width, config.Height
}

func toStoredResource(resource *model.Resource) StoredResource {
	return StoredResource{
		ID: resource.ID, URL: ResourceFileURL(resource.ID), StorageKey: ResourceStorageKey(resource.ID),
		Bytes: resource.Size, MimeType: resource.MimeType, Width: resource.Width, Height: resource.Height, DurationMs: resource.DurationMs,
	}
}

func normalizedResourceUploadKey(identity string) *string {
	identity = strings.TrimSpace(identity)
	if identity == "" {
		return nil
	}
	digest := sha256.Sum256([]byte(identity))
	value := hex.EncodeToString(digest[:])
	return &value
}

func storeResourceBytes(userID, kind, fileName, mimeType string, data []byte, width, height int, durationMs int64, uploadKey *string) (*model.Resource, error) {
	settings, err := repository.GetSettings()
	if err != nil {
		return nil, err
	}
	storage := normalizePrivateStorageSetting(settings.Private.Storage)

	now := time.Now()
	resource := &model.Resource{
		ID: uuid.NewString(), UserID: userID, Kind: kind, Status: model.ResourceStatusPending,
		Provider: "local", MimeType: mimeType, Size: int64(len(data)), Width: width, Height: height,
		DurationMs: durationMs, UploadKey: uploadKey, CreatedAt: now, UpdatedAt: now,
	}
	resource.ObjectKey = localResourceObjectKey(userID, kind, fileName, mimeType, now)

	var cloudProvider model.StorageProvider
	useOSS := false
	if HasAdminStorageProvider(storage) {
		if provider, selectErr := selectCloudStorageProvider(storage); selectErr == nil {
			cloudProvider = provider
			useOSS = true
			resource.Provider = firstNonEmpty(provider.Vendor, provider.Type, provider.ID)
			resource.Endpoint = provider.Endpoint
			resource.Bucket = provider.Bucket
			resource.ObjectKey = strings.Trim(strings.Trim(provider.PathPrefix, "/")+"/"+userID+"/"+kind+"/"+now.Format("2006/01/02")+"/"+resource.ID+extensionForContentType(mimeType), "/")
			if location, _ := upsertPlatformStorageLocation(provider); location != nil {
				resource.StorageSettingID = location.ID
			}
		}
	}

	if err := repository.CreateResource(resource); err != nil {
		return nil, err
	}

	sum := sha256.Sum256(data)
	payloadHash := hex.EncodeToString(sum[:])
	var writeErr error
	if useOSS {
		targetKey := resource.ObjectKey
		writeErr = putStorageObject(cloudProvider, targetKey, mimeType, data, payloadHash)
		if writeErr != nil {
			// 影策同构：平台对象存储失败时兜底本机，不静默丢作品。
			if budgetErr := ensureLocalOffloadBudget(storage, int64(len(data))); budgetErr == nil {
				localKey := localResourceObjectKey(userID, kind, fileName, mimeType, now)
				if localErr := putLocalObject(localKey, data); localErr == nil {
					locationID := resource.StorageSettingID
					resource.Provider = "local"
					resource.Endpoint = ""
					resource.Bucket = ""
					resource.StorageSettingID = ""
					resource.ObjectKey = localKey
					resource.PublicURL = ""
					writeErr = nil
					_ = EnqueueResourceOffload(resource.ID, userID, localKey, cloudProvider.ID, locationID, cloudProvider.Endpoint, cloudProvider.Bucket, targetKey, int64(len(data)))
				}
			}
		} else {
			resource.PublicURL = objectURL(cloudProvider, targetKey)
			resource.ETag = payloadHash
		}
	} else {
		writeErr = putLocalObject(resource.ObjectKey, data)
		resource.ETag = payloadHash
	}

	resource.UpdatedAt = time.Now()
	if writeErr != nil {
		resource.Status = model.ResourceStatusFailed
		resource.Error = writeErr.Error()
		_ = repository.SaveResource(resource)
		return nil, fmt.Errorf("生成内容写入资源存储失败：%w", writeErr)
	}
	resource.Status = model.ResourceStatusReady
	resource.Error = ""
	applyStoredMediaProbe(resource, data)
	if err := repository.SaveResource(resource); err != nil {
		return nil, err
	}
	if resource.Kind == "video" {
		schedulePlaybackTranscode(resource.ID)
	}
	return resource, nil
}

func localResourceObjectKey(userID, kind, fileName, mimeType string, now time.Time) string {
	ext := path.Ext(fileName)
	if ext == "" {
		ext = extensionForContentType(mimeType)
	}
	return path.Join("users", safeResourceSegment(userID), kind, now.Format("2006/01/02"), uuid.NewString()+ext)
}

func safeResourceSegment(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "unknown"
	}
	var b strings.Builder
	for _, char := range value {
		if (char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') || (char >= '0' && char <= '9') || char == '-' || char == '_' {
			b.WriteRune(char)
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}

func normalizeResourceKind(kind, mimeType string) string {
	kind = strings.ToLower(strings.TrimSpace(kind))
	switch kind {
	case "image", "video", "audio", "file":
		return kind
	}
	mimeType = strings.ToLower(strings.TrimSpace(mimeType))
	switch {
	case strings.HasPrefix(mimeType, "image/"):
		return "image"
	case strings.HasPrefix(mimeType, "video/"):
		return "video"
	case strings.HasPrefix(mimeType, "audio/"):
		return "audio"
	default:
		return "file"
	}
}

// GetReadyResource 取就绪资源；校验归属。
func GetReadyResource(userID, id string) (model.Resource, error) {
	resource, err := repository.GetResource(id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return model.Resource{}, err
		}
		return model.Resource{}, err
	}
	if resource.Status != model.ResourceStatusReady {
		return model.Resource{}, errors.New("资源尚未就绪")
	}
	if userID != "" && resource.UserID != "" && resource.UserID != userID {
		return model.Resource{}, errors.New("无权访问该资源")
	}
	return resource, nil
}

// OpenResourceFile 按 variant 打开资源；playback 未就绪时回退原件。
func OpenResourceFile(resource model.Resource, variant, rangeHeader string) (storageObjectStream, error) {
	if strings.TrimSpace(variant) == "playback" {
		stream, err := OpenResourcePlaybackRange(resource, rangeHeader)
		if err == nil {
			if stream.MimeType == "" {
				stream.MimeType = "video/mp4"
			}
			return stream, nil
		}
		if !errors.Is(err, ErrPlaybackNotReady) {
			return storageObjectStream{}, err
		}
	}
	stream, err := OpenResourceRange(resource, rangeHeader)
	if err != nil {
		return storageObjectStream{}, err
	}
	if stream.MimeType == "" {
		stream.MimeType = resource.MimeType
	}
	return stream, nil
}

// OpenResourceRange 打开资源字节流（本机或对象存储）。
func OpenResourceRange(resource model.Resource, rangeHeader string) (storageObjectStream, error) {
	if resource.Provider == "local" || resource.Provider == model.StorageProviderTypeLocal || resource.Provider == localStorageProviderID {
		return getLocalObjectStream(resource.ObjectKey, rangeHeader)
	}
	settings, err := repository.GetSettings()
	if err != nil {
		return storageObjectStream{}, err
	}
	storage := normalizePrivateStorageSetting(settings.Private.Storage)
	provider, ok := findStorageProviderForObject(model.StorageObject{
		ProviderID: resource.Provider, Endpoint: resource.Endpoint, Bucket: resource.Bucket,
		ObjectKey: resource.ObjectKey, LocationID: resource.StorageSettingID, PublicURL: resource.PublicURL,
	}, storage.Providers)
	if !ok || !storageProviderConfigured(provider) {
		if resource.PublicURL != "" {
			return fetchPublicResourceStream(resource.PublicURL, rangeHeader)
		}
		return storageObjectStream{}, errors.New("无法读取资源文件")
	}
	switch provider.Type {
	case model.StorageProviderTypeS3:
		return getS3ObjectStream(provider, resource.ObjectKey, rangeHeader)
	case model.StorageProviderTypeLocal:
		return getLocalObjectStream(resource.ObjectKey, rangeHeader)
	default:
		if resource.PublicURL != "" {
			return fetchPublicResourceStream(resource.PublicURL, rangeHeader)
		}
		return storageObjectStream{}, errors.New("无法读取资源文件")
	}
}

func fetchPublicResourceStream(publicURL, rangeHeader string) (storageObjectStream, error) {
	request, err := http.NewRequest(http.MethodGet, publicURL, nil)
	if err != nil {
		return storageObjectStream{}, err
	}
	if strings.TrimSpace(rangeHeader) != "" {
		request.Header.Set("Range", rangeHeader)
	}
	response, err := SafeProxyHTTPClient().Do(request)
	if err != nil {
		return storageObjectStream{}, err
	}
	if !storageDownloadStatus(response.StatusCode) {
		body, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
		_ = response.Body.Close()
		return storageObjectStream{}, fmt.Errorf("资源读取失败: %s %s", response.Status, string(body))
	}
	return httpStorageObjectStream(response, response.Header.Get("Accept-Ranges") != ""), nil
}

// selectCloudStorageProvider 仅返回已测通的云对象存储；不含本机兜底。
func selectCloudStorageProvider(storage model.PrivateStorageSetting) (model.StorageProvider, error) {
	for _, provider := range storage.Providers {
		if !provider.Enabled || !storageProviderConfigured(provider) {
			continue
		}
		if provider.Type == model.StorageProviderTypeLocal {
			continue
		}
		if provider.CapacityExceeded {
			return model.StorageProvider{}, safeMessageError{message: "对象存储已达到容量上限"}
		}
		if !storageProviderTestMatches(provider) {
			return model.StorageProvider{}, safeMessageError{message: "对象存储尚未通过连接测试"}
		}
		return provider, nil
	}
	return model.StorageProvider{}, errors.New("没有可用对象存储配置")
}
