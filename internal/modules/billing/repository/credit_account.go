package repository

import (
	"fmt"
	billingdto "mfncanvas/internal/modules/billing/dto"
	kernel "mfncanvas/internal/platform/kernel"
	"time"

	"gorm.io/gorm"
)

func (store *Store) GetOrCreateCreditAccount(userID string) (*billingdto.CreditAccount, error) {
	db := store.DB()
	var account *billingdto.CreditAccount
	err := db.Transaction(func(tx *gorm.DB) error {
		var txErr error
		account, txErr = lockCreditAccount(tx, userID)
		return txErr
	})
	if err != nil {
		return nil, err
	}
	return account, nil
}

func (store *Store) AddPoolAvailable(userID string, pool billingdto.CreditPool, micro int64) (*billingdto.CreditAccount, error) {
	return store.AddPoolAvailableWithLedger(userID, pool, micro, billingdto.CreditLedgerEntry{})
}

// AddPoolAvailableWithLedger 在同一事务内完成账户建账、余额增加与可选流水写入。
func (store *Store) AddPoolAvailableWithLedger(userID string, pool billingdto.CreditPool, micro int64, entry billingdto.CreditLedgerEntry) (*billingdto.CreditAccount, error) {
	db := store.DB()
	var account *billingdto.CreditAccount
	err := db.Transaction(func(tx *gorm.DB) error {
		var txErr error
		account, txErr = lockCreditAccount(tx, userID)
		if txErr != nil {
			return txErr
		}
		if micro != 0 {
			if err := applyPoolDelta(account, pool, micro, 0); err != nil {
				return fmt.Errorf("算力不足")
			}
			account.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
			account.Version++
			if err := tx.Save(account).Error; err != nil {
				return err
			}
		}
		if entry.ID == "" && entry.Type == "" {
			return nil
		}
		entry.UserID = account.UserID
		entry.AccountID = account.ID
		if entry.ID == "" {
			entry.ID = kernel.PrefixedID("credit")
		}
		if entry.CreatedAt == "" {
			entry.CreatedAt = kernel.Now()
		}
		if entry.Pool == "" {
			entry.Pool = string(pool)
		}
		if entry.AmountMicrocredits == 0 {
			entry.AmountMicrocredits = micro
		}
		billingdto.FillCreditLedger(&entry, account, micro, 0)
		return tx.Create(&entry).Error
	})
	if err != nil {
		return nil, err
	}
	return account, nil
}

func CreditAccountPublic(account *billingdto.CreditAccount) billingdto.CreditAccountPublic {
	if account == nil {
		return billingdto.CreditAccountPublic{}
	}
	return billingdto.CreditAccountPublic{
		AvailableMicrocredits:      account.AvailableMicrocredits,
		ReservedMicrocredits:       account.ReservedMicrocredits,
		ImageAvailableMicrocredits: account.ImageAvailableMicrocredits,
		ImageReservedMicrocredits:  account.ImageReservedMicrocredits,
		VideoAvailableMicrocredits: account.VideoAvailableMicrocredits,
		VideoReservedMicrocredits:  account.VideoReservedMicrocredits,
	}
}
