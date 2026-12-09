package repository

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"mfncanvas/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type PoolReservation struct {
	ID                 string `json:"id" gorm:"primaryKey"`
	UserID             string `json:"userId" gorm:"index;size:64"`
	PreferredPool      string `json:"preferredPool" gorm:"size:16"`
	AmountMicrocredits int64  `json:"amountMicrocredits"`
	FromPreferredMicro int64  `json:"fromPreferredMicro"`
	FromGeneralMicro   int64  `json:"fromGeneralMicro"`
	Status             string `json:"status" gorm:"size:16;index"` // reserved|settled|released
	CreatedAt          string `json:"createdAt" gorm:"size:64"`
	UpdatedAt          string `json:"updatedAt" gorm:"size:64"`
}

func loadConsumableLotsByPool(tx *gorm.DB, userID string, pool model.CreditPool) ([]model.CreditLot, error) {
	var lots []model.CreditLot
	q := tx.Where("user_id = ? AND remaining_microcredits > 0", userID)
	if pool == model.CreditPoolGeneral || pool == "" {
		q = q.Where("(pool = ? OR pool = '' OR pool IS NULL)", model.CreditPoolGeneral)
	} else {
		q = q.Where("pool = ?", pool)
	}
	if err := q.Find(&lots).Error; err != nil {
		return nil, err
	}
	// 兼容旧 float remaining
	if len(lots) == 0 {
		fallback := tx.Where("user_id = ? AND remaining > 0", userID)
		if pool == model.CreditPoolGeneral || pool == "" {
			fallback = fallback.Where("(pool = ? OR pool = '' OR pool IS NULL)", model.CreditPoolGeneral)
		} else {
			fallback = fallback.Where("pool = ?", pool)
		}
		if err := fallback.Find(&lots).Error; err != nil {
			return nil, err
		}
		for i := range lots {
			if lots[i].RemainingMicrocredits <= 0 && lots[i].Remaining > 0 {
				lots[i].RemainingMicrocredits = model.CreditsToMicro(lots[i].Remaining)
			}
		}
	}
	sortLotsForConsume(lots)
	return lots, nil
}

func deductLotsMicro(tx *gorm.DB, userID string, pool model.CreditPool, need int64, now string) error {
	if need <= 0 {
		return nil
	}
	lots, err := loadConsumableLotsByPool(tx, userID, pool)
	if err != nil {
		return err
	}
	left := need
	for _, lot := range lots {
		if left <= 0 {
			break
		}
		if lotExpired(lot.ExpireAt, now) {
			continue
		}
		avail := lot.RemainingMicrocredits
		if avail <= 0 && lot.Remaining > 0 {
			avail = model.CreditsToMicro(lot.Remaining)
		}
		if avail <= 0 {
			continue
		}
		take := avail
		if take > left {
			take = left
		}
		newMicro := avail - take
		newRemaining := model.MicroToCredits(newMicro)
		res := tx.Model(&model.CreditLot{}).Where("id = ?", lot.ID).Updates(map[string]any{
			"remaining_microcredits": newMicro,
			"remaining":              newRemaining,
			"pool":                   string(pool),
		})
		if res.Error != nil {
			return res.Error
		}
		left -= take
	}
	if left > 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func lockCreditAccount(tx *gorm.DB, userID string) (*model.CreditAccount, error) {
	var account model.CreditAccount
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("user_id = ?", userID).First(&account).Error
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
	if err := tx.Create(&account).Error; err != nil {
		return nil, err
	}
	return &account, nil
}

func applyPoolDelta(account *model.CreditAccount, pool model.CreditPool, availableDelta, reservedDelta int64) error {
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
		if account.AvailableMicrocredits < 0 || account.ReservedMicrocredits < 0 {
			return fmt.Errorf("general pool insufficient")
		}
	}
	return nil
}

// ReservePoolCredits 从 preferred→general 预留；返回 reservationID。
func ReservePoolCredits(userID string, preferred model.CreditPool, micro int64) (string, error) {
	if micro <= 0 {
		return "", nil
	}
	if preferred == "" {
		preferred = model.CreditPoolGeneral
	}
	db, err := DB()
	if err != nil {
		return "", err
	}
	var reservationID string
	now := time.Now().UTC().Format(time.RFC3339)
	err = db.Transaction(func(tx *gorm.DB) error {
		if _, err := ExpireUserLotsLazy(tx, userID, now); err != nil {
			return err
		}
		account, err := lockCreditAccount(tx, userID)
		if err != nil {
			return err
		}
		fromPreferred, fromGeneral := int64(0), int64(0)
		need := micro
		if preferred != model.CreditPoolGeneral {
			avail := account.ImageAvailableMicrocredits
			if preferred == model.CreditPoolVideo {
				avail = account.VideoAvailableMicrocredits
			}
			fromPreferred = need
			if fromPreferred > avail {
				fromPreferred = avail
			}
			need -= fromPreferred
		}
		fromGeneral = need
		if fromGeneral > account.AvailableMicrocredits {
			return ErrInsufficientPoolCredits
		}
		if fromPreferred > 0 {
			if err := applyPoolDelta(account, preferred, -fromPreferred, fromPreferred); err != nil {
				return ErrInsufficientPoolCredits
			}
			if err := deductLotsMicro(tx, userID, preferred, fromPreferred, now); err != nil {
				return ErrInsufficientPoolCredits
			}
		}
		if fromGeneral > 0 {
			if err := applyPoolDelta(account, model.CreditPoolGeneral, -fromGeneral, fromGeneral); err != nil {
				return ErrInsufficientPoolCredits
			}
			if err := deductLotsMicro(tx, userID, model.CreditPoolGeneral, fromGeneral, now); err != nil {
				return ErrInsufficientPoolCredits
			}
		}
		account.UpdatedAt = now
		account.Version++
		if err := tx.Save(account).Error; err != nil {
			return err
		}
		reservationID = "rsv-" + uuid.NewString()
		return tx.Create(&PoolReservation{
			ID: reservationID, UserID: userID, PreferredPool: string(preferred),
			AmountMicrocredits: micro, FromPreferredMicro: fromPreferred, FromGeneralMicro: fromGeneral,
			Status: "reserved", CreatedAt: now, UpdatedAt: now,
		}).Error
	})
	return reservationID, err
}

// SettlePoolReservation 按实际消费结算；actual < reserved 时退回差额。
func SettlePoolReservation(reservationID string, actualMicro int64) error {
	if reservationID == "" {
		return nil
	}
	db, err := DB()
	if err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	return db.Transaction(func(tx *gorm.DB) error {
		var rsv PoolReservation
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", reservationID).First(&rsv).Error; err != nil {
			return err
		}
		if rsv.Status != "reserved" {
			return nil
		}
		if actualMicro < 0 {
			actualMicro = 0
		}
		if actualMicro > rsv.AmountMicrocredits {
			actualMicro = rsv.AmountMicrocredits
		}
		refund := rsv.AmountMicrocredits - actualMicro
		account, err := lockCreditAccount(tx, rsv.UserID)
		if err != nil {
			return err
		}
		// 先从 reserved 扣实际：preferred 优先消耗 reserved
		remainActual := actualMicro
		fromPref := rsv.FromPreferredMicro
		fromGen := rsv.FromGeneralMicro
		usePref := fromPref
		if usePref > remainActual {
			usePref = remainActual
		}
		remainActual -= usePref
		useGen := fromGen
		if useGen > remainActual {
			useGen = remainActual
		}
		refundPref := fromPref - usePref
		refundGen := fromGen - useGen
		_ = refund
		preferred := model.CreditPool(rsv.PreferredPool)
		if usePref > 0 {
			if err := applyPoolDelta(account, preferred, 0, -usePref); err != nil {
				return err
			}
		}
		if useGen > 0 {
			if err := applyPoolDelta(account, model.CreditPoolGeneral, 0, -useGen); err != nil {
				return err
			}
		}
		if refundPref > 0 {
			if err := applyPoolDelta(account, preferred, refundPref, -refundPref); err != nil {
				return err
			}
			_, _ = GrantCreditLot(tx, model.CreditLot{
				UserID: rsv.UserID, Pool: string(preferred), Source: model.CreditLotSourceAIRefund,
				Amount: model.MicroToCredits(refundPref), Remaining: model.MicroToCredits(refundPref),
				AmountMicrocredits: refundPref, RemainingMicrocredits: refundPref, CreatedAt: now,
			}, now)
		}
		if refundGen > 0 {
			if err := applyPoolDelta(account, model.CreditPoolGeneral, refundGen, -refundGen); err != nil {
				return err
			}
			_, _ = GrantCreditLot(tx, model.CreditLot{
				UserID: rsv.UserID, Pool: string(model.CreditPoolGeneral), Source: model.CreditLotSourceAIRefund,
				Amount: model.MicroToCredits(refundGen), Remaining: model.MicroToCredits(refundGen),
				AmountMicrocredits: refundGen, RemainingMicrocredits: refundGen, CreatedAt: now,
			}, now)
		}
		account.UpdatedAt = now
		account.Version++
		if err := tx.Save(account).Error; err != nil {
			return err
		}
		return tx.Model(&rsv).Updates(map[string]any{"status": "settled", "updated_at": now}).Error
	})
}

// ReleasePoolReservation 失败全额退回预留。
func ReleasePoolReservation(reservationID string) error {
	if reservationID == "" {
		return nil
	}
	db, err := DB()
	if err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	return db.Transaction(func(tx *gorm.DB) error {
		var rsv PoolReservation
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", reservationID).First(&rsv).Error; err != nil {
			return err
		}
		if rsv.Status != "reserved" {
			return nil
		}
		account, err := lockCreditAccount(tx, rsv.UserID)
		if err != nil {
			return err
		}
		preferred := model.CreditPool(rsv.PreferredPool)
		if rsv.FromPreferredMicro > 0 {
			if err := applyPoolDelta(account, preferred, rsv.FromPreferredMicro, -rsv.FromPreferredMicro); err != nil {
				return err
			}
			_, _ = GrantCreditLot(tx, model.CreditLot{
				UserID: rsv.UserID, Pool: string(preferred), Source: model.CreditLotSourceAIRefund,
				Amount: model.MicroToCredits(rsv.FromPreferredMicro), Remaining: model.MicroToCredits(rsv.FromPreferredMicro),
				AmountMicrocredits: rsv.FromPreferredMicro, RemainingMicrocredits: rsv.FromPreferredMicro, CreatedAt: now,
			}, now)
		}
		if rsv.FromGeneralMicro > 0 {
			if err := applyPoolDelta(account, model.CreditPoolGeneral, rsv.FromGeneralMicro, -rsv.FromGeneralMicro); err != nil {
				return err
			}
			_, _ = GrantCreditLot(tx, model.CreditLot{
				UserID: rsv.UserID, Pool: string(model.CreditPoolGeneral), Source: model.CreditLotSourceAIRefund,
				Amount: model.MicroToCredits(rsv.FromGeneralMicro), Remaining: model.MicroToCredits(rsv.FromGeneralMicro),
				AmountMicrocredits: rsv.FromGeneralMicro, RemainingMicrocredits: rsv.FromGeneralMicro, CreatedAt: now,
			}, now)
		}
		account.UpdatedAt = now
		account.Version++
		if err := tx.Save(account).Error; err != nil {
			return err
		}
		return tx.Model(&rsv).Updates(map[string]any{"status": "released", "updated_at": now}).Error
	})
}

// ConsumePoolCreditsAtomic 即时扣减（reserve+settle 合一），带 lot FIFO。
func ConsumePoolCreditsAtomic(userID string, preferred model.CreditPool, micro int64) (*model.CreditAccount, error) {
	rsvID, err := ReservePoolCredits(userID, preferred, micro)
	if err != nil {
		return nil, err
	}
	if err := SettlePoolReservation(rsvID, micro); err != nil {
		_ = ReleasePoolReservation(rsvID)
		return nil, err
	}
	return GetOrCreateCreditAccount(userID)
}

func SyncUserCreditsDisplayFromAccount(userID string, account *model.CreditAccount) error {
	if account == nil {
		return nil
	}
	total := account.AvailableMicrocredits + account.ImageAvailableMicrocredits + account.VideoAvailableMicrocredits
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Model(&model.User{}).Where("id = ?", userID).Updates(map[string]any{
		"credits":    model.MicroToCredits(total),
		"updated_at": time.Now().UTC().Format(time.RFC3339),
	}).Error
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
