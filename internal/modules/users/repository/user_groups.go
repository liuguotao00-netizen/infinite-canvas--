package repository

import (
	"errors"
	usersdto "mfncanvas/internal/modules/users/dto"
	"time"

	"gorm.io/gorm"
)

func (store *Store) ListUserGroups() ([]usersdto.UserGroup, error) {
	db := store.DB()
	var err error
	var items []usersdto.UserGroup
	// 用户组为配置级小集合，上限 500 条。
	err = db.Order("sort_order asc, created_at asc").Limit(500).Find(&items).Error
	return items, err
}

func (store *Store) GetUserGroupByID(id string) (*usersdto.UserGroup, error) {
	db := store.DB()
	var group usersdto.UserGroup
	if err := db.Where("id = ?", id).First(&group).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errors.New("用户组不存在")
		}
		return nil, err
	}
	return &group, nil
}

func (store *Store) GetUserGroupByCode(code string) (*usersdto.UserGroup, error) {
	db := store.DB()
	var group usersdto.UserGroup
	if err := db.Where("code = ?", code).First(&group).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &group, nil
}

func (store *Store) CreateUserGroup(group *usersdto.UserGroup, channelIDs []string) error {
	db := store.DB()
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(group).Error; err != nil {
			return err
		}
		return replaceUserGroupChannels(tx, group.ID, channelIDs)
	})
}

func (store *Store) UpdateUserGroup(group *usersdto.UserGroup, channelIDs []string) error {
	db := store.DB()
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(group).Error; err != nil {
			return err
		}
		return replaceUserGroupChannels(tx, group.ID, channelIDs)
	})
}

func (store *Store) DeleteUserGroup(id string) error {
	db := store.DB()
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("group_id = ?", id).Delete(&usersdto.UserGroupChannel{}).Error; err != nil {
			return err
		}
		return tx.Where("id = ?", id).Delete(&usersdto.UserGroup{}).Error
	})
}

func (store *Store) ListUserGroupChannelIDs(groupID string) ([]string, error) {
	db := store.DB()
	var rows []usersdto.UserGroupChannel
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
	q := db.Model(&usersdto.User{})
	if code == usersdto.DefaultUserGroupCode {
		err = q.Where("user_group = ? OR user_group = '' OR user_group IS NULL", code).Count(&count).Error
	} else {
		err = q.Where("user_group = ?", code).Count(&count).Error
	}
	return count, err
}

func replaceUserGroupChannels(tx *gorm.DB, groupID string, channelIDs []string) error {
	if err := tx.Where("group_id = ?", groupID).Delete(&usersdto.UserGroupChannel{}).Error; err != nil {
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
		if err := tx.Create(&usersdto.UserGroupChannel{GroupID: groupID, ChannelID: id}).Error; err != nil {
			return err
		}
	}
	return nil
}

func (store *Store) UpdateUserGroupCode(userID, code string) error {
	db := store.DB()
	return db.Model(&usersdto.User{}).Where("id = ?", userID).Updates(map[string]any{
		"user_group": code,
		"updated_at": time.Now().UTC().Format(time.RFC3339),
	}).Error
}

func EnsureDefaultUserGroup(db *gorm.DB) error {
	var existing usersdto.UserGroup
	err := db.Where("code = ?", usersdto.DefaultUserGroupCode).First(&existing).Error
	if err == nil {
		return nil
	}
	if err != gorm.ErrRecordNotFound {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	group := usersdto.UserGroup{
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
