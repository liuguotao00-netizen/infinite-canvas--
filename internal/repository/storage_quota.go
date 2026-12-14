package repository

import (
	"time"

	"mfncanvas/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func SumActiveStorageGrantBytes(userID string, now time.Time) (int64, *time.Time, error) {
	db, err := DB()
	if err != nil {
		return 0, nil, err
	}
	nowStr := now.UTC().Format(time.RFC3339)
	var grants []model.UserStorageGrant
	if err := db.Where("user_id = ? AND revoked_at = '' AND starts_at <= ?", userID, nowStr).Find(&grants).Error; err != nil {
		return 0, nil, err
	}
	var total int64
	var nextExpiry *time.Time
	for _, g := range grants {
		if g.ExpiresAt != "" {
			exp, err := time.Parse(time.RFC3339, g.ExpiresAt)
			if err != nil || !exp.After(now) {
				continue
			}
			if nextExpiry == nil || exp.Before(*nextExpiry) {
				t := exp
				nextExpiry = &t
			}
		}
		total += g.Bytes
	}
	return total, nextExpiry, nil
}

func GetUserStorageState(userID string) (*model.UserStorageState, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var state model.UserStorageState
	err = db.Where("user_id = ?", userID).First(&state).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &state, nil
}

func MarkUserStorageOverLimit(userID string, since time.Time) error {
	db, err := DB()
	if err != nil {
		return err
	}
	nowStr := since.UTC().Format(time.RFC3339)
	var state model.UserStorageState
	err = db.Where("user_id = ?", userID).First(&state).Error
	if err == gorm.ErrRecordNotFound {
		return db.Create(&model.UserStorageState{UserID: userID, OverLimitSince: nowStr, UpdatedAt: nowStr}).Error
	}
	if err != nil {
		return err
	}
	if state.OverLimitSince != "" {
		return nil
	}
	return db.Model(&state).Updates(map[string]any{"over_limit_since": nowStr, "updated_at": nowStr}).Error
}

func ClearUserStorageOverLimit(userID string, now time.Time) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Model(&model.UserStorageState{}).Where("user_id = ? AND over_limit_since <> ''", userID).
		Updates(map[string]any{"over_limit_since": "", "updated_at": now.UTC().Format(time.RFC3339)}).Error
}

func CreateUserStorageGrant(grant *model.UserStorageGrant) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Create(grant).Error
}

func RevokeUserStorageGrant(grantID, actorID, reason string, at time.Time) (*model.UserStorageGrant, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var grant model.UserStorageGrant
	if err := db.Where("id = ?", grantID).First(&grant).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, ErrStorageGrantNotFound
		}
		return nil, err
	}
	if grant.RevokedAt != "" {
		return &grant, nil
	}
	atStr := at.UTC().Format(time.RFC3339)
	if err := db.Model(&grant).Updates(map[string]any{
		"revoked_at":    atStr,
		"revoked_by":    actorID,
		"revoke_reason": reason,
	}).Error; err != nil {
		return nil, err
	}
	grant.RevokedAt = atStr
	grant.RevokedBy = actorID
	grant.RevokeReason = reason
	return &grant, nil
}

func ListUserStorageGrants(userID string, limit int) ([]model.UserStorageGrant, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 100
	}
	var items []model.UserStorageGrant
	err = db.Where("user_id = ?", userID).Order("created_at desc").Limit(limit).Find(&items).Error
	return items, err
}

func GetUserStorageGrant(id string) (*model.UserStorageGrant, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var grant model.UserStorageGrant
	if err := db.Where("id = ?", id).First(&grant).Error; err != nil {
		return nil, err
	}
	return &grant, nil
}

func ReserveDailyUploadBytes(userID string, day string, incoming, limit int64) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var usage model.UserDailyUploadUsage
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("user_id = ? AND day = ?", userID, day).First(&usage).Error
		if err == gorm.ErrRecordNotFound {
			usage = model.UserDailyUploadUsage{UserID: userID, Day: day, Bytes: 0}
		} else if err != nil {
			return err
		}
		if limit > 0 && usage.Bytes+incoming > limit {
			return ErrDailyUploadLimitExceeded
		}
		usage.Bytes += incoming
		usage.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
		return tx.Save(&usage).Error
	})
}

func GetDailyUploadBytes(userID, day string) (int64, error) {
	db, err := DB()
	if err != nil {
		return 0, err
	}
	var usage model.UserDailyUploadUsage
	err = db.Where("user_id = ? AND day = ?", userID, day).First(&usage).Error
	if err == gorm.ErrRecordNotFound {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return usage.Bytes, nil
}
