package repository

import (
	"errors"
	usersdto "mfncanvas/internal/modules/users/dto"
	usersmodel "mfncanvas/internal/modules/users/model"
	kernel "mfncanvas/internal/platform/kernel"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (store *Store) ListUserGroups() ([]usersdto.UserGroup, error) {
	db := store.DB()
	var err error
	var rows []usersmodel.UserGroup
	// 用户组为配置级小集合，上限 500 条。
	err = db.Order("sort_order asc, created_at asc").Limit(500).Find(&rows).Error
	items := make([]usersdto.UserGroup, len(rows))
	for i := range rows {
		items[i] = usersdto.UserGroup(rows[i])
	}
	return items, err
}

func (store *Store) GetUserGroupByID(id string) (*usersdto.UserGroup, error) {
	db := store.DB()
	var row usersmodel.UserGroup
	if err := db.Where("id = ?", id).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, kernel.NotFound("用户组不存在")
		}
		return nil, err
	}
	group := usersdto.UserGroup(row)
	return &group, nil
}

// LockUserGroupByIDTx 在当前事务内对目标 user_groups 行加 FOR UPDATE 锁，
// 与会员订单创建时的 FOR SHARE 锁互斥，防止并发删组。
func (store *Store) LockUserGroupByIDTx(id string) (*usersdto.UserGroup, error) {
	db := store.DB()
	var row usersmodel.UserGroup
	if err := db.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, kernel.NotFound("用户组不存在")
		}
		return nil, err
	}
	group := usersdto.UserGroup(row)
	return &group, nil
}

// CountAllMembershipProductsByGroup 统计引用指定用户组的全部会员卡（不论启停），
// 防止管理员停用会员卡后误删用户组导致已购或待付订单失配。
func (store *Store) CountAllMembershipProductsByGroup(groupCode string) (int64, error) {
	var count int64
	err := store.DB().Table("topup_products").
		Where("kind = ? AND membership_group = ?", "membership", groupCode).
		Count(&count).Error
	return count, err
}

func (store *Store) GetUserGroupByCode(code string) (*usersdto.UserGroup, error) {
	db := store.DB()
	var row usersmodel.UserGroup
	if err := db.Where("code = ?", code).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	group := usersdto.UserGroup(row)
	return &group, nil
}

func (store *Store) CreateUserGroup(group *usersdto.UserGroup, channelIDs []string) error {
	db := store.DB()
	return db.Transaction(func(tx *gorm.DB) error {
		row := usersmodel.UserGroup(*group)
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
		return replaceUserGroupChannels(tx, row.ID, channelIDs)
	})
}

func (store *Store) UpdateUserGroup(group *usersdto.UserGroup, channelIDs []string) error {
	db := store.DB()
	return db.Transaction(func(tx *gorm.DB) error {
		row := usersmodel.UserGroup(*group)
		if err := tx.Save(&row).Error; err != nil {
			return err
		}
		return replaceUserGroupChannels(tx, row.ID, channelIDs)
	})
}

func (store *Store) DeleteUserGroup(id string) error {
	db := store.DB()
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("group_id = ?", id).Delete(&usersmodel.UserGroupChannel{}).Error; err != nil {
			return err
		}
		return tx.Where("id = ?", id).Delete(&usersmodel.UserGroup{}).Error
	})
}

func (store *Store) ListUserGroupChannelIDs(groupID string) ([]string, error) {
	db := store.DB()
	var rows []usersmodel.UserGroupChannel
	// 单个用户组可访问渠道列表，按 2000 条上限保护。
	if err := db.Where("group_id = ?", groupID).Limit(2000).Find(&rows).Error; err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ChannelID)
	}
	return ids, nil
}

func (store *Store) CountUsersInGroup(code string) (int64, error) {
	db := store.DB()
	var err error
	var count int64
	q := db.Model(&usersmodel.User{})
	if code == usersdto.DefaultUserGroupCode {
		err = q.Where("user_group = ? OR user_group = '' OR user_group IS NULL", code).Count(&count).Error
	} else {
		err = q.Where("user_group = ?", code).Count(&count).Error
	}
	return count, err
}

func replaceUserGroupChannels(tx *gorm.DB, groupID string, channelIDs []string) error {
	if err := tx.Where("group_id = ?", groupID).Delete(&usersmodel.UserGroupChannel{}).Error; err != nil {
		return err
	}
	seen := map[string]struct{}{}
	for _, id := range channelIDs {
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		if err := tx.Create(&usersmodel.UserGroupChannel{GroupID: groupID, ChannelID: id}).Error; err != nil {
			return err
		}
	}
	return nil
}

func (store *Store) UpdateUserGroupCode(userID, code string) error {
	db := store.DB()
	return db.Model(&usersmodel.User{}).Where("id = ?", userID).Updates(map[string]any{
		"user_group": code,
		"updated_at": time.Now().UTC().Format(time.RFC3339),
	}).Error
}

func EnsureDefaultUserGroup(db *gorm.DB) error {
	var existing usersmodel.UserGroup
	err := db.Where("code = ?", usersdto.DefaultUserGroupCode).First(&existing).Error
	if err == nil {
		return nil
	}
	if err != gorm.ErrRecordNotFound {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	group := usersmodel.UserGroup{
		ID:               "ug-default",
		Code:             usersdto.DefaultUserGroupCode,
		Name:             "默认组",
		Description:      "系统内置默认用户组",
		BadgeStyle:       "none",
		SortOrder:        0,
		RatioBasisPoints: 10000,
		AllChannels:      true,
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	return db.Create(&group).Error
}
