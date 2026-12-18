package repository

import (
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"mfncanvas/internal/model"
)

func GetOrCreateCreditAccount(userID string) (*model.CreditAccount, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var account model.CreditAccount
	err = db.Where("user_id = ? AND (kind = ? OR kind = '' OR kind IS NULL)", userID, model.CreditAccountPersonal).First(&account).Error
	if err == nil {
		return &account, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	account = model.CreditAccount{
		ID: model.PersonalAccountID(userID), UserID: userID, Kind: model.CreditAccountPersonal, CreatedAt: now, UpdatedAt: now,
	}
	if err := db.Create(&account).Error; err != nil {
		return nil, err
	}
	return &account, nil
}

func AddPoolAvailable(userID string, pool model.CreditPool, micro int64) (*model.CreditAccount, error) {
	if micro == 0 {
		return GetOrCreateCreditAccount(userID)
	}
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var account model.CreditAccount
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("user_id = ? AND (kind = ? OR kind = '' OR kind IS NULL)", userID, model.CreditAccountPersonal).First(&account).Error; err != nil {
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			now := time.Now().UTC().Format(time.RFC3339)
			account = model.CreditAccount{ID: model.PersonalAccountID(userID), UserID: userID, Kind: model.CreditAccountPersonal, CreatedAt: now, UpdatedAt: now}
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
		return tx.Save(&account).Error
	})
	if err != nil {
		return nil, err
	}
	return &account, nil
}

func CreditAccountPublic(account *model.CreditAccount) model.CreditAccountPublic {
	if account == nil {
		return model.CreditAccountPublic{}
	}
	return model.CreditAccountPublic{
		AvailableMicrocredits:      account.AvailableMicrocredits,
		ReservedMicrocredits:       account.ReservedMicrocredits,
		ImageAvailableMicrocredits: account.ImageAvailableMicrocredits,
		ImageReservedMicrocredits:  account.ImageReservedMicrocredits,
		VideoAvailableMicrocredits: account.VideoAvailableMicrocredits,
		VideoReservedMicrocredits:  account.VideoReservedMicrocredits,
	}
}
