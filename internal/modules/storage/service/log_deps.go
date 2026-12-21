package service

import (
	"strings"

	"gorm.io/gorm"

	storagedto "mfncanvas/internal/modules/storage/dto"
	storagerepository "mfncanvas/internal/modules/storage/repository"
)

// ResourcesForLog 批量读取日志引用的资源投影。
func ResourcesForLog(store *gorm.DB, ids []string) ([]storagedto.Resource, error) {
	return storagerepository.NewStore(store).ResourcesByIDs(ids)
}

// ResourceForLogUser 读取指定用户拥有的资源，供日志参考媒体下载校验。
func ResourceForLogUser(store *gorm.DB, userID, id string) (storagedto.Resource, error) {
	return storagerepository.NewStore(store).GetResourceForUser(userID, id)
}

// ResourceIDFromLogReference 从参考引用中解析或校验资源 ID。
func ResourceIDFromLogReference(ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	if id := ParseResourceID(ref); id != "" {
		return id
	}
	return ValidResourceID(ref)
}
