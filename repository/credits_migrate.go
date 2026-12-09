package repository

import (
	"fmt"
	"time"

	"github.com/google/uuid"
	"mfncanvas/model"
	"gorm.io/gorm"
)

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

// migrateLegacyCreditsToMicroPools 将旧 User.Credits / float lot 迁入 CreditAccount general 池（幂等）。
func migrateLegacyCreditsToMicroPools(db *gorm.DB) error {
	var users []model.User
	if err := db.Find(&users).Error; err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	for _, user := range users {
		var account model.CreditAccount
		err := db.Where("user_id = ?", user.ID).First(&account).Error
		if err == nil {
			continue
		}
		if err != gorm.ErrRecordNotFound {
			return err
		}
		micro := model.CreditsToMicro(user.Credits)
		account = model.CreditAccount{
			ID:                    "ca-" + uuid.NewString(),
			UserID:                user.ID,
			AvailableMicrocredits: micro,
			CreatedAt:             now,
			UpdatedAt:             now,
		}
		if err := db.Create(&account).Error; err != nil {
			return fmt.Errorf("create credit account for %s: %w", user.ID, err)
		}
		// 将旧 lot 的 float 余额同步为 micro（若尚未写入）
		var lots []model.CreditLot
		if err := db.Where("user_id = ? AND remaining_microcredits = 0 AND remaining > 0", user.ID).Find(&lots).Error; err != nil {
			return err
		}
		for _, lot := range lots {
			updates := map[string]any{
				"pool":                    model.CreditPoolGeneral,
				"amount_microcredits":     model.CreditsToMicro(lot.Amount),
				"remaining_microcredits":  model.CreditsToMicro(lot.Remaining),
			}
			if err := db.Model(&model.CreditLot{}).Where("id = ?", lot.ID).Updates(updates).Error; err != nil {
				return err
			}
		}
	}
	return nil
}
