package repository

import (
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingmodel "mfncanvas/internal/modules/billing/model"
)

func (store *Store) CreateRedeemBatch(batch *billingdto.RedeemBatch, codes []billingmodel.RedeemCode) error {
	db := store.DB()
	return db.Transaction(func(tx *gorm.DB) error {
		batchRow := billingmodel.RedeemBatch(*batch)
		if err := tx.Create(&batchRow).Error; err != nil {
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

func (store *Store) ListRedeemBatches(limit int) ([]billingdto.RedeemBatch, error) {
	db := store.DB()
	if limit <= 0 {
		limit = 100
	}
	var rows []billingmodel.RedeemBatch
	if err := db.Order("created_at desc").Limit(limit).Find(&rows).Error; err != nil {
		return nil, err
	}
	items := toRedeemBatchDTOs(rows)
	for i := range items {
		_ = fillRedeemBatchCounts(db, &items[i])
	}
	return items, nil
}

func fillRedeemBatchCounts(db *gorm.DB, batch *billingdto.RedeemBatch) error {
	now := time.Now().UTC().Format(time.RFC3339)
	type row struct {
		Status string
		Count  int
	}
	var rows []row
	if err := db.Model(&billingmodel.RedeemCode{}).Select("status, count(*) as count").
		Where("batch_id = ?", batch.ID).Group("status").Scan(&rows).Error; err != nil {
		return err
	}
	for _, r := range rows {
		switch r.Status {
		case billingdto.RedeemCodeUnused:
			batch.AvailableCount += r.Count
		case billingdto.RedeemCodeRedeemed:
			batch.RedeemedCount += r.Count
		case billingdto.RedeemCodeDisabled:
			batch.DisabledCount += r.Count
		}
	}
	var expired int64
	_ = db.Model(&billingmodel.RedeemCode{}).
		Where("batch_id = ? AND status = ? AND expires_at <> '' AND expires_at < ?", batch.ID, billingdto.RedeemCodeUnused, now).
		Count(&expired)
	batch.ExpiredCount = int(expired)
	if batch.ExpiredCount > 0 && batch.AvailableCount >= batch.ExpiredCount {
		batch.AvailableCount -= batch.ExpiredCount
	}
	return nil
}

func (store *Store) GetRedeemBatchByID(id string) (*billingdto.RedeemBatch, error) {
	db := store.DB()
	var row billingmodel.RedeemBatch
	if err := db.Where("id = ?", id).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	batch := billingdto.RedeemBatch(row)
	return &batch, nil
}

func (store *Store) GetRedeemCodeByHash(codeHash string) (*billingmodel.RedeemCode, error) {
	db := store.DB()
	var code billingmodel.RedeemCode
	if err := db.Where("code_hash = ?", codeHash).First(&code).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &code, nil
}

func (store *Store) RedeemCodeAtomic(codeHash, userID, ip string, onePerUser bool, batchID string, now time.Time, pool billingdto.CreditPool, entry billingdto.CreditLedgerEntry) (*billingmodel.RedeemCode, *billingdto.CreditAccount, error) {
	db := store.DB()
	var err error
	var code billingmodel.RedeemCode
	var account *billingdto.CreditAccount
	err = db.Transaction(func(tx *gorm.DB) error {
		// 先锁定用户个人算力账户行作为同用户串行互斥锁，再校验 OnePerUser 与锁定卡密行，
		// 彻底封堵同用户并发提交同批次多张卡密绕过限领，且锁顺序（credit_accounts -> redeem_codes）全局无环。
		account, err = lockCreditAccount(tx, userID)
		if err != nil {
			return err
		}
		if onePerUser && batchID != "" {
			var prior int64
			if err := tx.Model(&billingmodel.RedeemCode{}).
				Where("batch_id = ? AND redeemed_by = ? AND status = ?", batchID, userID, billingdto.RedeemCodeRedeemed).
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
		if code.Status == billingdto.RedeemCodeDisabled {
			return ErrRedeemInvalid
		}
		if code.Status == billingdto.RedeemCodeRedeemed {
			return ErrRedeemUsed
		}
		if expRaw := strings.TrimSpace(code.ExpiresAt); expRaw != "" {
			exp, err := time.Parse(time.RFC3339, expRaw)
			if err != nil {
				// 非空过期时间无法按 RFC3339 解析时必须 fail-closed 拒绝，禁止当成永不过期放行。
				return ErrRedeemInvalid
			}
			if !exp.After(now) {
				return ErrRedeemExpired
			}
		}
		nowStr := now.UTC().Format(time.RFC3339)
		if err := tx.Model(&code).Updates(map[string]any{
			"status":      billingdto.RedeemCodeRedeemed,
			"redeemed_by": userID,
			"redeemed_at": nowStr,
			"redeemed_ip": ip,
		}).Error; err != nil {
			return err
		}
		if err := applyPoolDelta(account, pool, code.AmountMicrocredits, 0); err != nil {
			return insufficientPoolCreditsError(pool)
		}
		account.UpdatedAt = nowStr
		account.Version++
		accountRow := billingmodel.CreditAccount(*account)
		if err := tx.Save(&accountRow).Error; err != nil {
			return err
		}
		entry.UserID = userID
		entry.AccountID = account.ID
		entry.Type = billingdto.CreditLedgerRedeem
		entry.AmountMicrocredits = code.AmountMicrocredits
		entry.Pool = string(NormalizePool(string(pool)))
		entry.RedeemCodeID = code.ID
		entry.Note = "兑换码兑换"
		entry.CreatedAt = nowStr
		if entry.ID == "" {
			entry.ID = newPoolLedgerID(account.Version, 0)
		}
		billingdto.FillCreditLedger(&entry, account, code.AmountMicrocredits, 0)
		entryRow := billingmodel.CreditLedgerEntry(entry)
		if err := tx.Create(&entryRow).Error; err != nil {
			return err
		}
		code.Status = billingdto.RedeemCodeRedeemed
		code.RedeemedBy = userID
		code.RedeemedAt = nowStr
		code.RedeemedIP = ip
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return &code, account, nil
}

func (store *Store) DisableRedeemBatch(batchID string) error {
	db := store.DB()
	return db.Model(&billingmodel.RedeemCode{}).
		Where("batch_id = ? AND status = ?", batchID, billingdto.RedeemCodeUnused).
		Update("status", billingdto.RedeemCodeDisabled).Error
}
