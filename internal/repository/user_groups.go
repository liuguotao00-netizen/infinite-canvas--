package repository

import (
	"errors"
	"time"

	"mfncanvas/internal/model"
	"gorm.io/gorm"
)

func ListUserGroups() ([]model.UserGroup, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var items []model.UserGroup
	err = db.Order("sort_order asc, created_at asc").Find(&items).Error
	return items, err
}

func GetUserGroupByID(id string) (*model.UserGroup, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var group model.UserGroup
	if err := db.Where("id = ?", id).First(&group).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errors.New("用户组不存在")
		}
		return nil, err
	}
	return &group, nil
}

func GetUserGroupByCode(code string) (*model.UserGroup, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var group model.UserGroup
	if err := db.Where("code = ?", code).First(&group).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &group, nil
}

func CreateUserGroup(group *model.UserGroup, channelIDs []string) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(group).Error; err != nil {
			return err
		}
		return replaceUserGroupChannels(tx, group.ID, channelIDs)
	})
}

func UpdateUserGroup(group *model.UserGroup, channelIDs []string) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(group).Error; err != nil {
			return err
		}
		return replaceUserGroupChannels(tx, group.ID, channelIDs)
	})
}

func DeleteUserGroup(id string) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("group_id = ?", id).Delete(&model.UserGroupChannel{}).Error; err != nil {
			return err
		}
		return tx.Where("id = ?", id).Delete(&model.UserGroup{}).Error
	})
}

func ListUserGroupChannelIDs(groupID string) ([]string, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var rows []model.UserGroupChannel
	if err := db.Where("group_id = ?", groupID).Find(&rows).Error; err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ChannelID)
	}
	return ids, nil
}

func CountUsersInGroup(code string) (int64, error) {
	db, err := DB()
	if err != nil {
		return 0, err
	}
	var count int64
	q := db.Model(&model.User{})
	if code == model.DefaultUserGroupCode {
		err = q.Where("user_group = ? OR user_group = '' OR user_group IS NULL", code).Count(&count).Error
	} else {
		err = q.Where("user_group = ?", code).Count(&count).Error
	}
	return count, err
}

func replaceUserGroupChannels(tx *gorm.DB, groupID string, channelIDs []string) error {
	if err := tx.Where("group_id = ?", groupID).Delete(&model.UserGroupChannel{}).Error; err != nil {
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
		if err := tx.Create(&model.UserGroupChannel{GroupID: groupID, ChannelID: id}).Error; err != nil {
			return err
		}
	}
	return nil
}

func UpdateUserGroupCode(userID, code string) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Model(&model.User{}).Where("id = ?", userID).Updates(map[string]any{
		"user_group": code,
		"updated_at": time.Now().UTC().Format(time.RFC3339),
	}).Error
}

func UpdateUserMembershipUntil(userID, until string) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Model(&model.User{}).Where("id = ?", userID).Updates(map[string]any{
		"membership_until": until,
		"updated_at":       time.Now().UTC().Format(time.RFC3339),
	}).Error
}

func ensureDefaultUserGroup(db *gorm.DB) error {
	var existing model.UserGroup
	err := db.Where("code = ?", model.DefaultUserGroupCode).First(&existing).Error
	if err == nil {
		return nil
	}
	if err != gorm.ErrRecordNotFound {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	group := model.UserGroup{
		ID:               "ug-default",
		Code:             model.DefaultUserGroupCode,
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
