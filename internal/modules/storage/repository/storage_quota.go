package repository

import (
	storagedto "mfncanvas/internal/modules/storage/dto"
	storagemodel "mfncanvas/internal/modules/storage/model"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (store *Store) SumActiveStorageGrantBytes(userID string, now time.Time) (int64, *time.Time, error) {
	db := store.DB()
	nowStr := now.UTC().Format(time.RFC3339)
	var grants []storagemodel.UserStorageGrant
	// 单用户有效扩容授权为管理赠送/购买记录，限制上限避免异常数据无限增长。
	if err := db.Where("user_id = ? AND revoked_at = '' AND starts_at <= ?", userID, nowStr).Limit(500).Find(&grants).Error; err != nil {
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

// LockUserStorageStateTx 确保用户存储状态行存在并在事务内以 FOR UPDATE 锁定。
func (store *Store) LockUserStorageStateTx(tx *gorm.DB, userID, now string) error {
	if tx == nil {
		tx = store.DB()
	}
	state := storagemodel.UserStorageState{UserID: userID, UpdatedAt: now}
	if err := tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "user_id"}},
		DoNothing: true,
	}).Create(&state).Error; err != nil {
		return err
	}
	var locked storagemodel.UserStorageState
	return tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("user_id = ?", userID).First(&locked).Error
}

func (store *Store) GetUserStorageState(userID string) (*storagemodel.UserStorageState, error) {
	db := store.DB()
	var err error
	var state storagemodel.UserStorageState
	err = db.Where("user_id = ?", userID).First(&state).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &state, nil
}

// MarkUserStorageOverLimit 原子登记用户超额起点：使用 ON CONFLICT DO NOTHING 杜绝并发裸插触发 23505 污染 PG 事务，
// 已存在但 over_limit_since 为空的行再做条件补写，绝不覆盖更早的宽限起点。
func (store *Store) MarkUserStorageOverLimit(userID string, since time.Time) error {
	db := store.DB()
	nowStr := since.UTC().Format(time.RFC3339)
	res := db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "user_id"}},
		DoNothing: true,
	}).Create(&storagemodel.UserStorageState{
		UserID:         userID,
		OverLimitSince: nowStr,
		UpdatedAt:      nowStr,
	})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected > 0 {
		return nil
	}
	return db.Model(&storagemodel.UserStorageState{}).
		Where("user_id = ? AND over_limit_since = ''", userID).
		Updates(map[string]any{"over_limit_since": nowStr, "updated_at": nowStr}).Error
}

func (store *Store) ClearUserStorageOverLimit(userID string, now time.Time) error {
	db := store.DB()
	return db.Model(&storagemodel.UserStorageState{}).Where("user_id = ? AND over_limit_since <> ''", userID).
		Updates(map[string]any{"over_limit_since": "", "updated_at": now.UTC().Format(time.RFC3339)}).Error
}

func (store *Store) CreateUserStorageGrant(grant *storagedto.UserStorageGrant) error {
	db := store.DB()
	row := storagemodel.UserStorageGrant(*grant)
	return db.Create(&row).Error
}

func (store *Store) RevokeUserStorageGrant(grantID, actorID, reason string, at time.Time) (*storagedto.UserStorageGrant, error) {
	db := store.DB()
	var row storagemodel.UserStorageGrant
	if err := db.Where("id = ?", grantID).First(&row).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, ErrStorageGrantNotFound
		}
		return nil, err
	}
	if row.RevokedAt != "" {
		grant := storagedto.UserStorageGrant(row)
		return &grant, nil
	}
	atStr := at.UTC().Format(time.RFC3339)
	if err := db.Model(&row).Updates(map[string]any{
		"revoked_at":    atStr,
		"revoked_by":    actorID,
		"revoke_reason": reason,
	}).Error; err != nil {
		return nil, err
	}
	row.RevokedAt = atStr
	row.RevokedBy = actorID
	row.RevokeReason = reason
	grant := storagedto.UserStorageGrant(row)
	return &grant, nil
}

func (store *Store) ListUserStorageGrants(userID string, limit int) ([]storagedto.UserStorageGrant, error) {
	db := store.DB()
	var err error
	if limit <= 0 {
		limit = 100
	}
	var rows []storagemodel.UserStorageGrant
	err = db.Where("user_id = ?", userID).Order("created_at desc").Limit(limit).Find(&rows).Error
	items := make([]storagedto.UserStorageGrant, len(rows))
	for i := range rows {
		items[i] = storagedto.UserStorageGrant(rows[i])
	}
	return items, err
}

func reserveDailyUploadBytesTx(tx *gorm.DB, userID string, day string, incoming, limit int64) error {
	var usage storagemodel.UserDailyUploadUsage
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("user_id = ? AND day = ?", userID, day).First(&usage).Error
	if err == gorm.ErrRecordNotFound {
		usage = storagemodel.UserDailyUploadUsage{UserID: userID, Day: day, Bytes: 0}
	} else if err != nil {
		return err
	}
	if limit > 0 && usage.Bytes+incoming > limit {
		return ErrDailyUploadLimitExceeded
	}
	usage.Bytes += incoming
	usage.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	return tx.Save(&usage).Error
}

// SumActiveReservedBytesTx 汇总用户有效 active 上传预留字节数，用于总配额并发准入。
func (store *Store) SumActiveReservedBytesTx(tx *gorm.DB, userID string, now time.Time) (int64, error) {
	if tx == nil {
		tx = store.DB()
	}
	var total int64
	err := tx.Model(&storagemodel.UploadReservation{}).
		Where("user_id = ? AND status = ? AND consumed_at = '' AND expires_at > ?", userID, storagedto.UploadReservationStatusActive, now.UTC().Format(time.RFC3339)).
		Select("COALESCE(SUM(reserved_bytes), 0)").
		Scan(&total).Error
	return total, err
}

// CountActiveUploadReservationsTx 统计用户有效分片会话数。
func (store *Store) CountActiveUploadReservationsTx(tx *gorm.DB, userID string, now time.Time) (int64, error) {
	if tx == nil {
		tx = store.DB()
	}
	var count int64
	err := tx.Model(&storagemodel.UploadReservation{}).
		Where("user_id = ? AND status = ? AND consumed_at = '' AND expires_at > ?", userID, storagedto.UploadReservationStatusActive, now.UTC().Format(time.RFC3339)).
		Count(&count).Error
	return count, err
}

// ReserveDailyUploadBytesTx 在调用方事务内占用日上传额度。
func ReserveDailyUploadBytesTx(tx *gorm.DB, userID, day string, incoming, limit int64) error {
	return reserveDailyUploadBytesTx(tx, userID, day, incoming, limit)
}

// ReserveDailyUploadWithinQuota 在同一事务内完成日上传预留与总配额复核，任一步失败整体回滚。
// 总配额同时计入 used + active 上传预留，避免并发请求超卖。
func (store *Store) ReserveDailyUploadWithinQuota(userID, day string, incoming, dailyLimit, totalLimit int64) error {
	now := time.Now().UTC()
	return store.DB().Transaction(func(tx *gorm.DB) error {
		if err := NewStore(tx).LockUserStorageStateTx(tx, userID, now.Format(time.RFC3339)); err != nil {
			return err
		}
		if dailyLimit > 0 {
			if err := reserveDailyUploadBytesTx(tx, userID, day, incoming, dailyLimit); err != nil {
				return err
			}
		}
		used, err := NewStore(tx).SumStorageBytesByUser(userID)
		if err != nil {
			return err
		}
		reserved, err := NewStore(tx).SumActiveReservedBytesTx(tx, userID, now)
		if err != nil {
			return err
		}
		if totalLimit > 0 && used+reserved+incoming > totalLimit {
			return ErrStorageQuotaExceeded
		}
		return nil
	})
}

func (store *Store) GetDailyUploadBytes(userID, day string) (int64, error) {
	db := store.DB()
	var err error
	var usage storagemodel.UserDailyUploadUsage
	err = db.Where("user_id = ? AND day = ?", userID, day).First(&usage).Error
	if err == gorm.ErrRecordNotFound {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return usage.Bytes, nil
}
