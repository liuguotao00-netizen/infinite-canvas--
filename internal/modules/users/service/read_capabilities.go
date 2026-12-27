package service

import (
	"time"

	usersdto "mfncanvas/internal/modules/users/dto"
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

// UserActive 返回账号存在且状态为可用；查询失败必须显式返回，不得当作仍可用。
func UserActive(db *gorm.DB, id string) (bool, error) {
	user, ok, err := usersrepository.NewStore(db).GetUserByID(id)
	if err != nil {
		return false, err
	}
	return ok && user.Status == usersdto.UserStatusActive, nil
}

// LockActiveAdminGuardTx 在调用方事务内获取活跃管理员不变量保护锁。
func LockActiveAdminGuardTx(tx *gorm.DB) error {
	return usersrepository.LockActiveAdminGuardTx(tx)
}

// LockUserActiveTx 在调用方事务内锁定用户行并返回账号是否存在且状态为可用。
func LockUserActiveTx(tx *gorm.DB, id string) (bool, error) {
	return usersrepository.LockUserActiveTx(tx, id)
}
