package service

import (
	"time"

	usersdto "mfncanvas/internal/modules/users/dto"

	storagedto "mfncanvas/internal/modules/storage/dto"
	usersrepository "mfncanvas/internal/modules/users/repository"

	"gorm.io/gorm"
)

// 本文件收敛 bootstrap 需要的 users 只读查询与少量写回能力，避免装配层直接访问 repository。
func GetUserByID(store *gorm.DB, id string) (usersdto.User, bool, error) {
	return usersrepository.NewStore(store).GetUserByID(id)
}

func UsersByIDs(store *gorm.DB, ids []string) (map[string]usersdto.User, error) {
	return usersrepository.NewStore(store).UsersByIDs(ids)
}

func UserIDsMatchingKeyword(store *gorm.DB, keyword string, limit int) ([]string, error) {
	return usersrepository.NewStore(store).UserIDsMatchingKeyword(keyword, limit)
}

func GetUserGroupByCode(store *gorm.DB, code string) (*usersdto.UserGroup, error) {
	return usersrepository.NewStore(store).GetUserGroupByCode(code)
}

func CountAssets(store *gorm.DB, userID string) (int64, error) {
	return usersrepository.NewStore(store).CountAssets(userID)
}

func ListStorageObjectReferences(store *gorm.DB, objectID string) ([]storagedto.StorageObjectRef, error) {
	return usersrepository.NewStore(store).ListStorageObjectReferences(objectID)
}

func AnalyticsNames(store *gorm.DB, ids []string) ([]usersdto.Name, error) {
	return usersrepository.NewStore(store).AnalyticsNames(ids)
}

func ActivityCounts(store *gorm.DB, ids []string, from, to time.Time) (map[string]int64, error) {
	return usersrepository.NewStore(store).ActivityCounts(ids, from, to)
}

// EnsureDefaultUserGroup 确保默认用户组存在（启动种子用例）。
func EnsureDefaultUserGroup(store *gorm.DB) error {
	return usersrepository.EnsureDefaultUserGroup(store)
}
