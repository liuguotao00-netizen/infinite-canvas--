package repository

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"mfncanvas/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// PoolHold 预扣快照，写在 billing_order 上，不再单独落表。
type PoolHold struct {
	UserID        string
	AccountID     string
	Preferred     model.CreditPool
	Amount        int64
	FromPreferred int64
	FromGeneral   int64
}

func lockCreditAccount(tx *gorm.DB, userID string) (*model.CreditAccount, error) {
	var account model.CreditAccount
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("user_id = ? AND (kind = ? OR kind = '' OR kind IS NULL)", userID, model.CreditAccountPersonal).First(&account).Error
	if err == nil {
		if account.Kind == "" {
			account.Kind = model.CreditAccountPersonal
		}
		return &account, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	account = model.CreditAccount{
		ID: model.PersonalAccountID(userID), UserID: userID, Kind: model.CreditAccountPersonal, CreatedAt: now, UpdatedAt: now,
	}
	if err := tx.Create(&account).Error; err != nil {
		return nil, err
	}
	return &account, nil
}

func applyPoolDelta(account *model.CreditAccount, pool model.CreditPool, availableDelta, reservedDelta int64) error {
	return applyPoolDeltaOpts(account, pool, availableDelta, reservedDelta, false)
}

func applyPoolDeltaOpts(account *model.CreditAccount, pool model.CreditPool, availableDelta, reservedDelta int64, allowGeneralOverdraft bool) error {
	switch pool {
	case model.CreditPoolImage:
		account.ImageAvailableMicrocredits += availableDelta
		account.ImageReservedMicrocredits += reservedDelta
		if account.ImageAvailableMicrocredits < 0 || account.ImageReservedMicrocredits < 0 {
			return fmt.Errorf("image pool insufficient")
		}
	case model.CreditPoolVideo:
		account.VideoAvailableMicrocredits += availableDelta
		account.VideoReservedMicrocredits += reservedDelta
		if account.VideoAvailableMicrocredits < 0 || account.VideoReservedMicrocredits < 0 {
			return fmt.Errorf("video pool insufficient")
		}
	default:
		account.AvailableMicrocredits += availableDelta
		account.ReservedMicrocredits += reservedDelta
		if account.ReservedMicrocredits < 0 {
			return fmt.Errorf("general pool insufficient")
		}
		if !allowGeneralOverdraft && account.AvailableMicrocredits < 0 {
			return fmt.Errorf("general pool insufficient")
		}
	}
	return nil
}

func reservePoolCreditsInTx(tx *gorm.DB, userID string, preferred model.CreditPool, micro int64) (PoolHold, *model.CreditAccount, error) {
	hold := PoolHold{UserID: userID, Preferred: preferred, Amount: micro}
	if preferred == "" {
		preferred = model.CreditPoolGeneral
		hold.Preferred = preferred
	}
	if micro <= 0 {
		account, err := lockCreditAccount(tx, userID)
		if err != nil {
			return hold, nil, err
		}
		hold.AccountID = account.ID
		return hold, account, nil
	}
	now := time.Now().UTC().Format(time.RFC3339)
	account, err := lockCreditAccount(tx, userID)
	if err != nil {
		return hold, nil, err
	}
	hold.AccountID = account.ID
	need := micro
	if preferred != model.CreditPoolGeneral {
		avail := account.ImageAvailableMicrocredits
		if preferred == model.CreditPoolVideo {
			avail = account.VideoAvailableMicrocredits
		}
		hold.FromPreferred = need
		if hold.FromPreferred > avail {
			hold.FromPreferred = avail
		}
		need -= hold.FromPreferred
	}
	hold.FromGeneral = need
	if hold.FromGeneral > account.AvailableMicrocredits {
		return hold, nil, ErrInsufficientPoolCredits
	}
	if hold.FromPreferred > 0 {
		if err := applyPoolDelta(account, preferred, -hold.FromPreferred, hold.FromPreferred); err != nil {
			return hold, nil, ErrInsufficientPoolCredits
		}
	}
	if hold.FromGeneral > 0 {
		if err := applyPoolDelta(account, model.CreditPoolGeneral, -hold.FromGeneral, hold.FromGeneral); err != nil {
			return hold, nil, ErrInsufficientPoolCredits
		}
	}
	account.UpdatedAt = now
	account.Version++
	if err := tx.Save(account).Error; err != nil {
		return hold, nil, err
	}
	return hold, account, nil
}

// ReservePoolCredits 从 preferred→general 预留，只改账户 available/reserved。
func ReservePoolCredits(userID string, preferred model.CreditPool, micro int64) (PoolHold, error) {
	if micro <= 0 {
		return PoolHold{UserID: userID, Preferred: preferred}, nil
	}
	db, err := DB()
	if err != nil {
		return PoolHold{}, err
	}
	var hold PoolHold
	err = db.Transaction(func(tx *gorm.DB) error {
		var account *model.CreditAccount
		var txErr error
		hold, account, txErr = reservePoolCreditsInTx(tx, userID, preferred, micro)
		_ = account
		return txErr
	})
	return hold, err
}

func settlePoolHoldInTx(tx *gorm.DB, hold PoolHold, actualMicro int64, allowGeneralOverdraft bool) (*model.CreditAccount, error) {
	if hold.FromPreferred == 0 && hold.FromGeneral == 0 {
		account, err := lockHoldAccount(tx, hold)
		return account, err
	}
	if actualMicro < 0 {
		actualMicro = 0
	}
	now := time.Now().UTC().Format(time.RFC3339)
	account, err := lockHoldAccount(tx, hold)
	if err != nil {
		return nil, err
	}
	remainActual := actualMicro
	usePref := hold.FromPreferred
	if usePref > remainActual {
		usePref = remainActual
	}
	remainActual -= usePref
	useGen := hold.FromGeneral
	if useGen > remainActual {
		useGen = remainActual
	}
	remainActual -= useGen
	supplement := remainActual
	refundPref := hold.FromPreferred - usePref
	refundGen := hold.FromGeneral - useGen
	preferred := hold.Preferred
	if preferred == "" {
		preferred = model.CreditPoolGeneral
	}
	if usePref > 0 {
		if err := applyPoolDelta(account, preferred, 0, -usePref); err != nil {
			return nil, err
		}
	}
	if useGen > 0 {
		if err := applyPoolDelta(account, model.CreditPoolGeneral, 0, -useGen); err != nil {
			return nil, err
		}
	}
	if refundPref > 0 {
		if err := applyPoolDelta(account, preferred, refundPref, -refundPref); err != nil {
			return nil, err
		}
	}
	if refundGen > 0 {
		if err := applyPoolDelta(account, model.CreditPoolGeneral, refundGen, -refundGen); err != nil {
			return nil, err
		}
	}
	if supplement > 0 {
		if !allowGeneralOverdraft && supplement > account.AvailableMicrocredits {
			return nil, ErrInsufficientPoolCredits
		}
		if err := applyPoolDeltaOpts(account, model.CreditPoolGeneral, -supplement, 0, allowGeneralOverdraft); err != nil {
			return nil, err
		}
	}
	account.UpdatedAt = now
	account.Version++
	if err := tx.Save(account).Error; err != nil {
		return nil, err
	}
	return account, nil
}

func SettlePoolHold(hold PoolHold, actualMicro int64) error {
	return SettlePoolHoldOpts(hold, actualMicro, false)
}

func SettlePoolHoldOpts(hold PoolHold, actualMicro int64, allowGeneralOverdraft bool) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		_, err := settlePoolHoldInTx(tx, hold, actualMicro, allowGeneralOverdraft)
		return err
	})
}

func ReleasePoolHold(hold PoolHold) error {
	if hold.FromPreferred == 0 && hold.FromGeneral == 0 {
		return nil
	}
	db, err := DB()
	if err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	return db.Transaction(func(tx *gorm.DB) error {
		account, err := lockHoldAccount(tx, hold)
		if err != nil {
			return err
		}
		preferred := hold.Preferred
		if preferred == "" {
			preferred = model.CreditPoolGeneral
		}
		if hold.FromPreferred > 0 {
			if err := applyPoolDelta(account, preferred, hold.FromPreferred, -hold.FromPreferred); err != nil {
				return err
			}
		}
		if hold.FromGeneral > 0 {
			if err := applyPoolDelta(account, model.CreditPoolGeneral, hold.FromGeneral, -hold.FromGeneral); err != nil {
				return err
			}
		}
		account.UpdatedAt = now
		account.Version++
		return tx.Save(account).Error
	})
}

func ConsumePoolCreditsAtomic(userID string, preferred model.CreditPool, micro int64) (*model.CreditAccount, error) {
	account, err := ConsumePoolCreditsWithLedger(userID, preferred, micro, model.CreditLedgerEntry{})
	if err != nil {
		return nil, err
	}
	return account, nil
}

// ConsumePoolCreditsWithLedger 预留→结算与 consume 账本同一事务。
func ConsumePoolCreditsWithLedger(userID string, preferred model.CreditPool, micro int64, entry model.CreditLedgerEntry) (*model.CreditAccount, error) {
	if micro <= 0 {
		return GetOrCreateCreditAccount(userID)
	}
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var account *model.CreditAccount
	err = db.Transaction(func(tx *gorm.DB) error {
		hold, _, txErr := reservePoolCreditsInTx(tx, userID, preferred, micro)
		if txErr != nil {
			return txErr
		}
		account, txErr = settlePoolHoldInTx(tx, hold, micro, false)
		if txErr != nil {
			return txErr
		}
		entry.UserID = userID
		if entry.AccountID == "" {
			entry.AccountID = hold.AccountID
		}
		if entry.Type == "" {
			entry.Type = model.CreditLedgerConsume
		}
		if entry.AmountMicrocredits == 0 {
			entry.AmountMicrocredits = -micro
		}
		model.FillCreditLedger(&entry, account, -micro, 0)
		if entry.ID == "" {
			entry.ID = "credit-" + uuid.NewString()
		}
		if entry.CreatedAt == "" {
			entry.CreatedAt = time.Now().UTC().Format(time.RFC3339)
		}
		return tx.Create(&entry).Error
	})
	return account, err
}

func AccountAvailableCredits(account *model.CreditAccount) float64 {
	if account == nil {
		return 0
	}
	total := account.AvailableMicrocredits + account.ImageAvailableMicrocredits + account.VideoAvailableMicrocredits
	return model.MicroToCredits(total)
}

func NormalizePool(pool string) model.CreditPool {
	switch strings.ToLower(strings.TrimSpace(pool)) {
	case string(model.CreditPoolImage):
		return model.CreditPoolImage
	case string(model.CreditPoolVideo):
		return model.CreditPoolVideo
	default:
		return model.CreditPoolGeneral
	}
}

func ReserveAccountGeneral(accountID string, micro int64) (PoolHold, error) {
	hold := PoolHold{AccountID: accountID, Preferred: model.CreditPoolGeneral, Amount: micro, FromGeneral: micro}
	if micro <= 0 {
		return hold, nil
	}
	db, err := DB()
	if err != nil {
		return hold, err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	err = db.Transaction(func(tx *gorm.DB) error {
		account, err := lockAccountByID(tx, accountID)
		if err != nil {
			return err
		}
		if err := applyPoolDelta(account, model.CreditPoolGeneral, -micro, micro); err != nil {
			return ErrInsufficientPoolCredits
		}
		account.UpdatedAt = now
		account.Version++
		return tx.Save(account).Error
	})
	return hold, err
}

func lockHoldAccount(tx *gorm.DB, hold PoolHold) (*model.CreditAccount, error) {
	if hold.AccountID != "" {
		return lockAccountByID(tx, hold.AccountID)
	}
	return lockCreditAccount(tx, hold.UserID)
}

func lockAccountByID(tx *gorm.DB, id string) (*model.CreditAccount, error) {
	var account model.CreditAccount
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&account, "id = ?", id).Error
	return &account, err
}

func chargeBillingAvailableInTx(tx *gorm.DB, order *model.BillingOrder, micro int64) (*model.CreditAccount, error) {
	if micro <= 0 {
		return lockHoldAccount(tx, HoldFromOrder(order))
	}
	now := time.Now().UTC().Format(time.RFC3339)
	account, err := lockHoldAccount(tx, HoldFromOrder(order))
	if err != nil {
		return nil, err
	}
	need := micro
	pool := NormalizePool(order.Pool)
	if pool != model.CreditPoolGeneral {
		avail := account.AvailableMicrocredits
		if pool == model.CreditPoolImage {
			avail = account.ImageAvailableMicrocredits
		} else if pool == model.CreditPoolVideo {
			avail = account.VideoAvailableMicrocredits
		}
		take := need
		if take > avail {
			take = avail
		}
		if take > 0 {
			if err := applyPoolDelta(account, pool, -take, 0); err != nil {
				return nil, err
			}
			need -= take
		}
	}
	if need > 0 {
		if err := applyPoolDeltaOpts(account, model.CreditPoolGeneral, -need, 0, true); err != nil {
			return nil, err
		}
	}
	account.UpdatedAt = now
	account.Version++
	if err := tx.Save(account).Error; err != nil {
		return nil, err
	}
	return account, nil
}

func HoldFromOrder(order *model.BillingOrder) PoolHold {
	if order == nil {
		return PoolHold{}
	}
	return PoolHold{
		UserID:        order.UserID,
		AccountID:     order.BillingAccountID,
		Preferred:     NormalizePool(order.Pool),
		Amount:        order.ReservedAmountMicrocredits,
		FromPreferred: order.FromPreferredMicro,
		FromGeneral:   order.FromGeneralMicro,
	}
}
