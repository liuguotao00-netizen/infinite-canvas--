package repository

import (
	"errors"
	"time"

	"mfncanvas/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func CreateRedeemBatch(batch *model.RedeemBatch, codes []model.RedeemCode) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(batch).Error; err != nil {
			return err
		}
		for i := range codes {
			if err := tx.Create(&codes[i]).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func ListRedeemBatches(limit int) ([]model.RedeemBatch, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 100
	}
	var items []model.RedeemBatch
	if err := db.Order("created_at desc").Limit(limit).Find(&items).Error; err != nil {
		return nil, err
	}
	for i := range items {
		_ = fillRedeemBatchCounts(db, &items[i])
	}
	return items, nil
}

func fillRedeemBatchCounts(db *gorm.DB, batch *model.RedeemBatch) error {
	now := time.Now().UTC().Format(time.RFC3339)
	type row struct {
		Status string
		Count  int
	}
	var rows []row
	if err := db.Model(&model.RedeemCode{}).Select("status, count(*) as count").
		Where("batch_id = ?", batch.ID).Group("status").Scan(&rows).Error; err != nil {
		return err
	}
	for _, r := range rows {
		switch r.Status {
		case model.RedeemCodeUnused:
			batch.AvailableCount += r.Count
		case model.RedeemCodeRedeemed:
			batch.RedeemedCount += r.Count
		case model.RedeemCodeDisabled:
			batch.DisabledCount += r.Count
		}
	}
	var expired int64
	_ = db.Model(&model.RedeemCode{}).
		Where("batch_id = ? AND status = ? AND expires_at <> '' AND expires_at < ?", batch.ID, model.RedeemCodeUnused, now).
		Count(&expired)
	batch.ExpiredCount = int(expired)
	if batch.ExpiredCount > 0 && batch.AvailableCount >= batch.ExpiredCount {
		batch.AvailableCount -= batch.ExpiredCount
	}
	return nil
}

func GetRedeemBatchByID(id string) (*model.RedeemBatch, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var batch model.RedeemBatch
	if err := db.Where("id = ?", id).First(&batch).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &batch, nil
}

func GetRedeemCodeByHash(codeHash string) (*model.RedeemCode, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var code model.RedeemCode
	if err := db.Where("code_hash = ?", codeHash).First(&code).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &code, nil
}

func RedeemCodeAtomic(codeHash, userID, ip string, onePerUser bool, batchID string, now time.Time) (*model.RedeemCode, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var code model.RedeemCode
	err = db.Transaction(func(tx *gorm.DB) error {
		if onePerUser && batchID != "" {
			var prior int64
			if err := tx.Model(&model.RedeemCode{}).
				Where("batch_id = ? AND redeemed_by = ? AND status = ?", batchID, userID, model.RedeemCodeRedeemed).
				Count(&prior).Error; err != nil {
				return err
			}
			if prior > 0 {
				return ErrRedeemBatchOnce
			}
		}
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("code_hash = ?", codeHash).First(&code).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrRedeemInvalid
			}
			return err
		}
		if code.Status == model.RedeemCodeDisabled {
			return ErrRedeemInvalid
		}
		if code.Status == model.RedeemCodeRedeemed {
			return ErrRedeemUsed
		}
		if code.ExpiresAt != "" {
			exp, err := time.Parse(time.RFC3339, code.ExpiresAt)
			if err == nil && !exp.After(now) {
				return ErrRedeemExpired
			}
		}
		nowStr := now.UTC().Format(time.RFC3339)
		if err := tx.Model(&code).Updates(map[string]any{
			"status":      model.RedeemCodeRedeemed,
			"redeemed_by": userID,
			"redeemed_at": nowStr,
			"redeemed_ip": ip,
		}).Error; err != nil {
			return err
		}
		code.Status = model.RedeemCodeRedeemed
		code.RedeemedBy = userID
		code.RedeemedAt = nowStr
		code.RedeemedIP = ip
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &code, nil
}

func DisableRedeemBatch(batchID string) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Model(&model.RedeemCode{}).
		Where("batch_id = ? AND status = ?", batchID, model.RedeemCodeUnused).
		Update("status", model.RedeemCodeDisabled).Error
}
