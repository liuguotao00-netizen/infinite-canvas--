package repository

import (
	"errors"
	"fmt"
	billingdto "mfncanvas/internal/modules/billing/dto"
	billingmodel "mfncanvas/internal/modules/billing/model"
	"strings"
	"time"

	"gorm.io/gorm"
)

// GetPersonalCreditAccountsByUserIDs 批量只读查询一批用户的个人算力账户，消除管理端列表 N+1 查询。
func (store *Store) GetPersonalCreditAccountsByUserIDs(userIDs []string) (map[string]*billingdto.CreditAccount, error) {
	result := make(map[string]*billingdto.CreditAccount, len(userIDs))
	ids := make([]string, 0, len(userIDs))
	seen := make(map[string]struct{}, len(userIDs))
	for _, raw := range userIDs {
		uid := strings.TrimSpace(raw)
		if uid == "" {
			continue
		}
		if _, exists := seen[uid]; exists {
			continue
		}
		seen[uid] = struct{}{}
		ids = append(ids, billingdto.PersonalAccountID(uid))
	}
	if len(ids) == 0 {
		return result, nil
	}
	var rows []billingmodel.CreditAccount
	if err := store.DB().
		Where("id IN ? AND kind = ?", ids, billingdto.CreditAccountPersonal).
		Find(&rows).Error; err != nil {
		return nil, err
	}
	for index := range rows {
		account := billingdto.CreditAccount(rows[index])
		result[account.UserID] = &account
	}
	return result, nil
}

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
		now := time.Now().UTC().Format(time.RFC3339)
		if micro != 0 {
			if err := applyPoolDelta(account, pool, micro, 0); err != nil {
				return fmt.Errorf("算力不足")
			}
			account.UpdatedAt = now
			account.Version++
			accountRow := billingmodel.CreditAccount(*account)
			if err := tx.Save(&accountRow).Error; err != nil {
				return err
			}
		}
		if entry.ID == "" && entry.Type == "" {
			return nil
		}
		entry.UserID = account.UserID
		entry.AccountID = account.ID
		if entry.ID == "" {
			entry.ID = newPoolLedgerID(account.Version, 0)
		}
		if entry.CreatedAt == "" {
			entry.CreatedAt = now
		}
		entry.Pool = string(NormalizePool(string(pool)))
		if entry.AmountMicrocredits == 0 {
			entry.AmountMicrocredits = micro
		}
		billingdto.FillCreditLedger(&entry, account, micro, 0)
		entryRow := billingmodel.CreditLedgerEntry(entry)
		return tx.Create(&entryRow).Error
	})
	if err != nil {
		return nil, err
	}
	return account, nil
}

// GetLedgerEntryByReferenceKey 按唯一幂等引用键查询账本流水；不存在返回 (nil, nil)。
func (store *Store) GetLedgerEntryByReferenceKey(referenceKey string) (*billingdto.CreditLedgerEntry, error) {
	key := strings.TrimSpace(referenceKey)
	if key == "" {
		return nil, nil
	}
	var row billingmodel.CreditLedgerEntry
	if err := store.DB().Where("reference_key = ?", key).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	entry := billingdto.CreditLedgerEntry(row)
	return &entry, nil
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
