package service

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path"
	"strings"

	"gorm.io/gorm"

	storagedto "mfncanvas/internal/modules/storage/dto"
	storagerepo "mfncanvas/internal/modules/storage/repository"
	kernel "mfncanvas/internal/platform/kernel"
)

// ErrSystemObjectNotFound 是底层系统对象存储缺失的通用基础设施错误（不含上层业务文案）。
var ErrSystemObjectNotFound = kernel.NotFound("系统存储对象不存在")

// SystemObjectStream 是平台级对象的流式读取句柄，调用方负责关闭 Body。
type SystemObjectStream struct {
	Body     io.ReadCloser
	MimeType string
	Size     int64
}

func sanitizeSystemObjectKey(raw string) (string, error) {
	key := strings.TrimSpace(raw)
	if key == "" {
		return "", kernel.BadRequest("对象存储键不能为空")
	}
	if strings.ContainsAny(key, "\\\x00") {
		return "", kernel.BadRequest("对象存储键非法")
	}
	cleaned := path.Clean("/" + key)
	cleaned = strings.TrimLeft(cleaned, "/")
	if cleaned == "" || cleaned == "." || strings.HasPrefix(cleaned, "..") {
		return "", kernel.BadRequest("对象存储键非法")
	}
	return cleaned, nil
}

func resolveSystemObjectStoredKey(provider storagedto.StorageProvider, isCloud bool, cleanKey string) string {
	if !isCloud {
		return cleanKey
	}
	prefix := strings.Trim(provider.PathPrefix, "/")
	if prefix == "" || strings.HasPrefix(cleanKey, prefix+"/") {
		return cleanKey
	}
	return prefix + "/" + cleanKey
}

func (svc Service) activeSystemStorageProvider() (storagedto.StorageProvider, bool, error) {
	storageSetting, err := svc.loadStorageSettings()
	if err != nil {
		return storagedto.StorageProvider{}, false, err
	}
	storageSetting = NormalizePrivateStorageSetting(storageSetting)
	if HasAdminStorageProvider(storageSetting) {
		provider, selectErr := selectCloudStorageProvider(storageSetting)
		if selectErr != nil {
			return storagedto.StorageProvider{}, false, selectErr
		}
		return provider, true, nil
	}
	return localDiskProvider(), false, nil
}

// PutSystemObject 将平台级媒体对象写入当前生效的对象存储（云存储优先，未配置云存储时回退受控本地对象存储）。
// 返回与部署 PathPrefix 解耦的规范相对逻辑键，读取时按当前生效配置动态拼接前缀。
func (svc Service) PutSystemObject(ctx context.Context, objectKey, contentType string, data []byte) (string, error) {
	cleanKey, err := sanitizeSystemObjectKey(objectKey)
	if err != nil {
		return "", err
	}
	provider, isCloud, err := svc.activeSystemStorageProvider()
	if err != nil {
		return "", err
	}
	storedKey := resolveSystemObjectStoredKey(provider, isCloud, cleanKey)
	open := func() (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(data)), nil
	}
	if err := svc.putStorageObjectStreamContext(ctx, provider, storedKey, contentType, int64(len(data)), open); err != nil {
		return "", err
	}
	return cleanKey, nil
}

// OpenSystemObjectStream 以流式方式打开平台级存储对象（避免大文件整包进堆），缺失时返回 ErrSystemObjectNotFound。
func (svc Service) OpenSystemObjectStream(ctx context.Context, objectKey string) (SystemObjectStream, error) {
	cleanKey, err := sanitizeSystemObjectKey(objectKey)
	if err != nil {
		return SystemObjectStream{}, ErrSystemObjectNotFound
	}
	provider, isCloud, err := svc.activeSystemStorageProvider()
	if err != nil {
		return SystemObjectStream{}, err
	}
	storedKey := resolveSystemObjectStoredKey(provider, isCloud, cleanKey)
	stream, err := svc.getStorageObjectStreamContext(ctx, provider, storedKey, "")
	// 若动态前缀键未命中且与逻辑键不同，回退直查逻辑键（兼容历史已含前缀的存储键）。
	if err != nil && storedKey != cleanKey && (errors.Is(err, os.ErrNotExist) || isMissingSystemObjectErr(err)) {
		stream, err = svc.getStorageObjectStreamContext(ctx, provider, cleanKey, "")
	}
	if err != nil {
		if errors.Is(err, os.ErrNotExist) || isMissingSystemObjectErr(err) {
			return SystemObjectStream{}, ErrSystemObjectNotFound
		}
		return SystemObjectStream{}, err
	}
	if stream.Body == nil {
		return SystemObjectStream{}, ErrSystemObjectNotFound
	}
	return SystemObjectStream{
		Body:     stream.Body,
		MimeType: stream.MimeType,
		Size:     stream.ContentLength,
	}, nil
}

// ReadSystemObject 从对象存储读取平台级对象的完整字节与内容类型，缺失时返回 ErrSystemObjectNotFound。
func (svc Service) ReadSystemObject(ctx context.Context, objectKey string, maxBytes int64) ([]byte, string, error) {
	stream, err := svc.OpenSystemObjectStream(ctx, objectKey)
	if err != nil {
		return nil, "", err
	}
	defer stream.Body.Close()
	if maxBytes <= 0 {
		maxBytes = 20 << 20
	}
	data, readErr := io.ReadAll(io.LimitReader(stream.Body, maxBytes+1))
	if readErr != nil {
		return nil, "", readErr
	}
	if int64(len(data)) > maxBytes {
		return nil, "", kernel.BadRequest("对象内容超过读取大小上限")
	}
	return data, stream.MimeType, nil
}

// DeleteSystemObject 从对象存储删除平台级对象；对象键为空或已不存在时幂等返回 nil。
func (svc Service) DeleteSystemObject(ctx context.Context, objectKey string) error {
	if strings.TrimSpace(objectKey) == "" {
		return nil
	}
	cleanKey, err := sanitizeSystemObjectKey(objectKey)
	if err != nil {
		return nil
	}
	provider, isCloud, err := svc.activeSystemStorageProvider()
	if err != nil {
		return err
	}
	storedKey := resolveSystemObjectStoredKey(provider, isCloud, cleanKey)
	if err := svc.deleteStorageObjectDataContext(ctx, provider, storedKey); err != nil {
		if !(errors.Is(err, os.ErrNotExist) || isMissingSystemObjectErr(err)) {
			return err
		}
		if storedKey != cleanKey {
			if fallbackErr := svc.deleteStorageObjectDataContext(ctx, provider, cleanKey); fallbackErr != nil && !(errors.Is(fallbackErr, os.ErrNotExist) || isMissingSystemObjectErr(fallbackErr)) {
				return fallbackErr
			}
		}
	}
	return nil
}

func isMissingSystemObjectErr(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "nosuchkey") || strings.Contains(msg, "notfound") || strings.Contains(msg, "404")
}

// UserOwnsResource 校验指定托管资源是否存在且归属目标用户，供 users 等上游业务模块安全复核资源所有权（避免跨模块直连 storage/repository）。
func UserOwnsResource(db *gorm.DB, userID, resourceID string) (bool, error) {
	if db == nil || strings.TrimSpace(userID) == "" || strings.TrimSpace(resourceID) == "" {
		return false, nil
	}
	if _, err := storagerepo.NewStore(db).GetResourceForUser(userID, resourceID); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}
