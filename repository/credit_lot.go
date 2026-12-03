package repository

import (
	"errors"
	"math"
	"sort"
	"strings"
	"time"

	"mfncanvas/model"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func roundCredits(value float64) float64 {
	return math.Round(value*100) / 100
}

func newEntityID(prefix string) string {
	return prefix + "-" + uuid.NewString()
}

func lotExpired(expireAt, now string) bool {
	expireAt = strings.TrimSpace(expireAt)
	if expireAt == "" {
		return false
	}
	return expireAt < now
}

func sortLotsForConsume(lots []model.CreditLot) {
	sort.SliceStable(lots, func(i, j int) bool {
		ei := strings.TrimSpace(lots[i].ExpireAt)
		ej := strings.TrimSpace(lots[j].ExpireAt)
		if ei == "" && ej == "" {
			return lots[i].ID < lots[j].ID
		}
		if ei == "" {
			return false
		}
		if ej == "" {
			return true
		}
		if ei != ej {
			return ei < ej
		}
		return lots[i].ID < lots[j].ID
	})
}

func loadConsumableLots(tx *gorm.DB, userID string) ([]model.CreditLot, error) {
	var lots []model.CreditLot
	err := tx.Where("user_id = ? AND remaining > 0", userID).Find(&lots).Error
	if err != nil {
		return nil, err
	}
	sortLotsForConsume(lots)
	return lots, nil
}

func sumLotRemaining(lots []model.CreditLot, now string) float64 {
	total := 0.0
	for _, lot := range lots {
		if lotExpired(lot.ExpireAt, now) {
			continue
		}
		total += lot.Remaining
	}
	return roundCredits(total)
}

// ExpireUserLotsLazy 将已过期 Lot 清零并写入 credit_expire 流水。
func ExpireUserLotsLazy(tx *gorm.DB, userID, now string) (float64, error) {
	var lots []model.CreditLot
	if err := tx.Where("user_id = ? AND remaining > 0", userID).Find(&lots).Error; err != nil {
		return 0, err
	}
	expiredTotal := 0.0
	for _, lot := range lots {
		if !lotExpired(lot.ExpireAt, now) {
			continue
		}
		amount := roundCredits(lot.Remaining)
		if amount <= 0 {
			continue
		}
		if err := tx.Model(&model.CreditLot{}).Where("id = ? AND remaining = ?", lot.ID, lot.Remaining).Update("remaining", 0).Error; err != nil {
			return 0, err
		}
		expiredTotal = roundCredits(expiredTotal + amount)
		var remainingLots []model.CreditLot
		if err := tx.Where("user_id = ? AND remaining > 0", userID).Find(&remainingLots).Error; err != nil {
			return 0, err
		}
		balance := sumLotRemaining(remainingLots, now)
		log := model.CreditLog{
			ID:        newEntityID("credit"),
			UserID:    userID,
			Type:      model.CreditLogTypeCreditExpire,
			Amount:    -amount,
			Balance:   balance,
			RelatedID: lot.ID,
			Remark:    "算力到期清零",
			CreatedAt: now,
		}
		if err := tx.Create(&log).Error; err != nil {
			return 0, err
		}
	}
	return expiredTotal, nil
}

func deductLots(tx *gorm.DB, userID string, need float64, now string) error {
	need = roundCredits(need)
	if need <= 0 {
		return nil
	}
	lots, err := loadConsumableLots(tx, userID)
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
		take := lot.Remaining
		if take > left {
			take = left
		}
		take = roundCredits(take)
		if take <= 0 {
			continue
		}
		newRemaining := roundCredits(lot.Remaining - take)
		res := tx.Model(&model.CreditLot{}).Where("id = ? AND remaining = ?", lot.ID, lot.Remaining).Update("remaining", newRemaining)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return errors.New("credit lot concurrent update")
		}
		left = roundCredits(left - take)
	}
	if left > 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func syncUserCreditsFromLots(tx *gorm.DB, userID, now string) (float64, error) {
	var lots []model.CreditLot
	if err := tx.Where("user_id = ? AND remaining > 0", userID).Find(&lots).Error; err != nil {
		return 0, err
	}
	total := sumLotRemaining(lots, now)
	if err := tx.Model(&model.User{}).Where("id = ?", userID).Updates(map[string]any{
		"credits":    total,
		"updated_at": now,
	}).Error; err != nil {
		return 0, err
	}
	return total, nil
}

// GrantCreditLot 在事务内新增分桶并重算用户余额。
func GrantCreditLot(tx *gorm.DB, lot model.CreditLot, now string) (float64, error) {
	lot.Amount = roundCredits(lot.Amount)
	lot.Remaining = roundCredits(lot.Remaining)
	if lot.ID == "" {
		lot.ID = newEntityID("lot")
	}
	if lot.CreatedAt == "" {
		lot.CreatedAt = now
	}
	if err := tx.Create(&lot).Error; err != nil {
		return 0, err
	}
	return syncUserCreditsFromLots(tx, lot.UserID, now)
}

// SumUserExpiringWithin 统计 N 天内将过期的可用算力。
func SumUserExpiringWithin(userID, now string, within time.Duration) (float64, error) {
	db, err := DB()
	if err != nil {
		return 0, err
	}
	cutoff := time.Now().Add(within).Format(time.RFC3339)
	var lots []model.CreditLot
	if err := db.Where("user_id = ? AND remaining > 0", userID).Find(&lots).Error; err != nil {
		return 0, err
	}
	total := 0.0
	for _, lot := range lots {
		expireAt := strings.TrimSpace(lot.ExpireAt)
		if expireAt == "" || lotExpired(expireAt, now) {
			continue
		}
		if expireAt <= cutoff {
			total += lot.Remaining
		}
	}
	return roundCredits(total), nil
}

func migrateLegacyCreditLots(db *gorm.DB) error {
	var users []model.User
	if err := db.Where("credits > 0").Find(&users).Error; err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	for _, user := range users {
		var count int64
		if err := db.Model(&model.CreditLot{}).Where("user_id = ?", user.ID).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			continue
		}
		credits := roundCredits(user.Credits)
		if credits <= 0 {
			continue
		}
		err := db.Transaction(func(tx *gorm.DB) error {
			_, err := GrantCreditLot(tx, model.CreditLot{
				UserID:    user.ID,
				Source:    model.CreditLotSourceMigration,
				SourceID:  "legacy",
				Amount:    credits,
				Remaining: credits,
			}, now)
			return err
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// AdjustUserCreditsLots 将用户可用余额调整到目标值（先过期清理，再走分桶增减）。
func AdjustUserCreditsLots(userID string, target float64, now string) (model.User, error) {
	target = roundCredits(target)
	db, err := DB()
	if err != nil {
		return model.User{}, err
	}
	var user model.User
	err = db.Transaction(func(tx *gorm.DB) error {
		if _, err := ExpireUserLotsLazy(tx, userID, now); err != nil {
			return err
		}
		lots, err := loadConsumableLots(tx, userID)
		if err != nil {
			return err
		}
		balance := sumLotRemaining(lots, now)
		diff := roundCredits(target - balance)
		if diff > 0 {
			_, err = GrantCreditLot(tx, model.CreditLot{
				UserID:    userID,
				Source:    model.CreditLotSourceAdminAdjust,
				Amount:    diff,
				Remaining: diff,
			}, now)
			if err != nil {
				return err
			}
		} else if diff < 0 {
			if err := deductLots(tx, userID, -diff, now); err != nil {
				return err
			}
			if _, err := syncUserCreditsFromLots(tx, userID, now); err != nil {
				return err
			}
		}
		dbUser, ok, err := findUser(tx, "id = ?", userID)
		if err != nil {
			return err
		}
		if !ok {
			return gorm.ErrRecordNotFound
		}
		user = dbUser
		return nil
	})
	return user, err
}