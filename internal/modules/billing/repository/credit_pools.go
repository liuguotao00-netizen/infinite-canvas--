package repository

import (
	"errors"
	"fmt"
	"math/big"
	billingdto "mfncanvas/internal/modules/billing/dto"
	"mfncanvas/internal/shared/billingrules"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// PoolHold 预扣快照，写在 billing_order 上，不再单独落表。
type PoolHold struct {
	UserID        string
	AccountID     string
	Preferred     billingdto.CreditPool
	Amount        int64
	FromPreferred int64
	FromGeneral   int64
}

// LockCreditAccountInTx 在指定事务内按用户锁定或创建个人算力账户，供同模块/团队骨架复用同一账户锁。
func LockCreditAccountInTx(tx *gorm.DB, userID string) (*billingdto.CreditAccount, error) {
	return lockCreditAccount(tx, userID)
}

func lockCreditAccount(tx *gorm.DB, userID string) (*billingdto.CreditAccount, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil, errors.New("积分账户缺少用户标识")
	}
	id := billingdto.PersonalAccountID(userID)
	var account billingdto.CreditAccount
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND user_id = ? AND kind = ?", id, userID, billingdto.CreditAccountPersonal).First(&account).Error
	if err == nil {
		return &account, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	account = billingdto.CreditAccount{
		ID: id, UserID: userID, Kind: billingdto.CreditAccountPersonal, CreatedAt: now, UpdatedAt: now,
	}
	if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&account).Error; err != nil {
		return nil, err
	}
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND user_id = ? AND kind = ?", id, userID, billingdto.CreditAccountPersonal).First(&account).Error; err != nil {
		return nil, fmt.Errorf("积分账户身份约束冲突: %w", err)
	}
	return &account, nil
}

func applyPoolDelta(account *billingdto.CreditAccount, pool billingdto.CreditPool, availableDelta, reservedDelta int64) error {
	return applyPoolDeltaOpts(account, pool, availableDelta, reservedDelta, false)
}

// applyCheckedDelta 对账户字段做受检加减，禁止静默溢出或产生负余额。
func applyCheckedDelta(field *int64, delta int64) error {
	next, err := billingrules.AddInt64(*field, delta)
	if err != nil {
		return err
	}
	*field = next
	return nil
}

func applyPoolDeltaOpts(account *billingdto.CreditAccount, pool billingdto.CreditPool, availableDelta, reservedDelta int64, allowGeneralOverdraft bool) error {
	if account == nil {
		return errors.New("积分账户不存在")
	}
	switch pool {
	case billingdto.CreditPoolImage:
		if err := applyCheckedDelta(&account.ImageAvailableMicrocredits, availableDelta); err != nil {
			return err
		}
		if err := applyCheckedDelta(&account.ImageReservedMicrocredits, reservedDelta); err != nil {
			return err
		}
		if account.ImageAvailableMicrocredits < 0 || account.ImageReservedMicrocredits < 0 {
			return fmt.Errorf("image pool insufficient")
		}
	case billingdto.CreditPoolVideo:
		if err := applyCheckedDelta(&account.VideoAvailableMicrocredits, availableDelta); err != nil {
			return err
		}
		if err := applyCheckedDelta(&account.VideoReservedMicrocredits, reservedDelta); err != nil {
			return err
		}
		if account.VideoAvailableMicrocredits < 0 || account.VideoReservedMicrocredits < 0 {
			return fmt.Errorf("video pool insufficient")
		}
	default:
		if err := applyCheckedDelta(&account.AvailableMicrocredits, availableDelta); err != nil {
			return err
		}
		if err := applyCheckedDelta(&account.ReservedMicrocredits, reservedDelta); err != nil {
			return err
		}
		if account.ReservedMicrocredits < 0 {
			return fmt.Errorf("general pool insufficient")
		}
		if !allowGeneralOverdraft && account.AvailableMicrocredits < 0 {
			return fmt.Errorf("general pool insufficient")
		}
	}
	return nil
}

func reservePoolCreditsInTx(tx *gorm.DB, userID string, preferred billingdto.CreditPool, micro int64) (PoolHold, *billingdto.CreditAccount, error) {
	hold := PoolHold{UserID: userID, Preferred: preferred, Amount: micro}
	if preferred == "" {
		preferred = billingdto.CreditPoolGeneral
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
	if preferred != billingdto.CreditPoolGeneral {
		avail := account.ImageAvailableMicrocredits
		if preferred == billingdto.CreditPoolVideo {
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
		return hold, nil, insufficientPoolCreditsError(preferred)
	}
	if hold.FromPreferred > 0 {
		if err := applyPoolDelta(account, preferred, -hold.FromPreferred, hold.FromPreferred); err != nil {
			return hold, nil, insufficientPoolCreditsError(preferred)
		}
	}
	if hold.FromGeneral > 0 {
		if err := applyPoolDelta(account, billingdto.CreditPoolGeneral, -hold.FromGeneral, hold.FromGeneral); err != nil {
			return hold, nil, insufficientPoolCreditsError(preferred)
		}
	}
	account.UpdatedAt = now
	account.Version++
	if err := tx.Save(account).Error; err != nil {
		return hold, nil, err
	}
	return hold, account, nil
}

func settlePoolHoldInTx(tx *gorm.DB, hold PoolHold, actualMicro int64, allowGeneralOverdraft bool) (*billingdto.CreditAccount, error) {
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
		preferred = billingdto.CreditPoolGeneral
	}
	if usePref > 0 {
		if err := applyPoolDelta(account, preferred, 0, -usePref); err != nil {
			return nil, err
		}
	}
	if useGen > 0 {
		if err := applyPoolDelta(account, billingdto.CreditPoolGeneral, 0, -useGen); err != nil {
			return nil, err
		}
	}
	if refundPref > 0 {
		if err := applyPoolDelta(account, preferred, refundPref, -refundPref); err != nil {
			return nil, err
		}
	}
	if refundGen > 0 {
		if err := applyPoolDelta(account, billingdto.CreditPoolGeneral, refundGen, -refundGen); err != nil {
			return nil, err
		}
	}
	if supplement > 0 {
		if !allowGeneralOverdraft && supplement > account.AvailableMicrocredits {
			return nil, insufficientPoolCreditsError(preferred)
		}
		if err := applyPoolDeltaOpts(account, billingdto.CreditPoolGeneral, -supplement, 0, allowGeneralOverdraft); err != nil {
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

// ConsumePoolCreditsWithLedger 预留→结算与 consume 账本同一事务。
func (store *Store) ConsumePoolCreditsWithLedger(userID string, preferred billingdto.CreditPool, micro int64, entry billingdto.CreditLedgerEntry) (*billingdto.CreditAccount, error) {
	if micro <= 0 {
		return store.GetOrCreateCreditAccount(userID)
	}
	db := store.DB()
	var err error
	var account *billingdto.CreditAccount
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
			entry.Type = billingdto.CreditLedgerConsume
		}
		if entry.AmountMicrocredits == 0 {
			entry.AmountMicrocredits = -micro
		}
		billingdto.FillCreditLedger(&entry, account, -micro, 0)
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

func AccountAvailableCredits(account *billingdto.CreditAccount) float64 {
	if account == nil {
		return 0
	}
	total := new(big.Int)
	for _, value := range []int64{account.AvailableMicrocredits, account.ImageAvailableMicrocredits, account.VideoAvailableMicrocredits} {
		total.Add(total, big.NewInt(value))
	}
	credits, _ := new(big.Float).Quo(new(big.Float).SetInt(total), big.NewFloat(float64(billingdto.CreditScale))).Float64()
	return credits
}

func NormalizePool(pool string) billingdto.CreditPool {
	switch strings.ToLower(strings.TrimSpace(pool)) {
	case string(billingdto.CreditPoolImage):
		return billingdto.CreditPoolImage
	case string(billingdto.CreditPoolVideo):
		return billingdto.CreditPoolVideo
	default:
		return billingdto.CreditPoolGeneral
	}
}

func lockHoldAccount(tx *gorm.DB, hold PoolHold) (*billingdto.CreditAccount, error) {
	if hold.AccountID != "" {
		return lockAccountByID(tx, hold.AccountID)
	}
	return lockCreditAccount(tx, hold.UserID)
}

func lockAccountByID(tx *gorm.DB, id string) (*billingdto.CreditAccount, error) {
	var account billingdto.CreditAccount
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&account, "id = ?", id).Error
	return &account, err
}

func chargeBillingAvailableInTx(tx *gorm.DB, order *billingdto.BillingOrder, micro int64) (*billingdto.CreditAccount, error) {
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
	if pool != billingdto.CreditPoolGeneral {
		avail := account.AvailableMicrocredits
		if pool == billingdto.CreditPoolImage {
			avail = account.ImageAvailableMicrocredits
		} else if pool == billingdto.CreditPoolVideo {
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
		if err := applyPoolDeltaOpts(account, billingdto.CreditPoolGeneral, -need, 0, true); err != nil {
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

func HoldFromOrder(order *billingdto.BillingOrder) PoolHold {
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
