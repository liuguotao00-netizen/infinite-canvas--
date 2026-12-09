package repository

import (
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"mfncanvas/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func GetOrCreateCreditAccount(userID string) (*model.CreditAccount, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var account model.CreditAccount
	err = db.Where("user_id = ?", userID).First(&account).Error
	if err == nil {
		return &account, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	account = model.CreditAccount{
		ID: "ca-" + uuid.NewString(), UserID: userID, CreatedAt: now, UpdatedAt: now,
	}
	if err := db.Create(&account).Error; err != nil {
		return nil, err
	}
	return &account, nil
}

func AddPoolAvailable(userID string, pool model.CreditPool, micro int64, lot model.CreditLot) (*model.CreditAccount, error) {
	if micro == 0 {
		return GetOrCreateCreditAccount(userID)
	}
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var account model.CreditAccount
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("user_id = ?", userID).First(&account).Error; err != nil {
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			now := time.Now().UTC().Format(time.RFC3339)
			account = model.CreditAccount{ID: "ca-" + uuid.NewString(), UserID: userID, CreatedAt: now, UpdatedAt: now}
			if err := tx.Create(&account).Error; err != nil {
				return err
			}
		}
		switch pool {
		case model.CreditPoolImage:
			account.ImageAvailableMicrocredits += micro
		case model.CreditPoolVideo:
			account.VideoAvailableMicrocredits += micro
		default:
			account.AvailableMicrocredits += micro
			pool = model.CreditPoolGeneral
		}
		if account.AvailableMicrocredits < 0 || account.ImageAvailableMicrocredits < 0 || account.VideoAvailableMicrocredits < 0 {
			return fmt.Errorf("算力不足")
		}
		account.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
		account.Version++
		if err := tx.Save(&account).Error; err != nil {
			return err
		}
		if lot.ID != "" || lot.AmountMicrocredits > 0 || lot.RemainingMicrocredits > 0 {
			if lot.ID == "" {
				lot.ID = "lot-" + uuid.NewString()
			}
			lot.UserID = userID
			lot.Pool = string(pool)
			if lot.CreatedAt == "" {
				lot.CreatedAt = account.UpdatedAt
			}
			if err := tx.Create(&lot).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &account, nil
}

func CreditAccountPublic(account *model.CreditAccount) map[string]any {
	if account == nil {
		return map[string]any{}
	}
	return map[string]any{
		"availableMicrocredits":      account.AvailableMicrocredits,
		"reservedMicrocredits":       account.ReservedMicrocredits,
		"imageAvailableMicrocredits": account.ImageAvailableMicrocredits,
		"imageReservedMicrocredits":  account.ImageReservedMicrocredits,
		"videoAvailableMicrocredits": account.VideoAvailableMicrocredits,
		"videoReservedMicrocredits":  account.VideoReservedMicrocredits,
	}
}
