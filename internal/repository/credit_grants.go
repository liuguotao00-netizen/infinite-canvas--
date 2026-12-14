package repository

import (
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"mfncanvas/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func GrantCreditsOnce(userID string, typ model.CreditLedgerType, micro int64, referenceKey, note string) (*model.CreditAccount, bool, error) {
	if micro <= 0 || referenceKey == "" {
		account, err := GetOrCreateCreditAccount(userID)
		return account, false, err
	}
	db, err := DB()
	if err != nil {
		return nil, false, err
	}
	var account *model.CreditAccount
	granted := false
	err = db.Transaction(func(tx *gorm.DB) error {
		var txErr error
		account, granted, txErr = GrantCreditsOnceTx(tx, userID, typ, micro, referenceKey, note, "")
		return txErr
	})
	if err != nil {
		return nil, false, err
	}
	return account, granted, nil
}

func GrantCreditsOnceTx(tx *gorm.DB, userID string, typ model.CreditLedgerType, micro int64, referenceKey, note, paymentOrderID string) (*model.CreditAccount, bool, error) {
	if micro <= 0 || referenceKey == "" {
		account, err := lockCreditAccount(tx, userID)
		return account, false, err
	}
	var account model.CreditAccount
	now := time.Now().UTC().Format(time.RFC3339)
	key := referenceKey
	entry := model.CreditLedgerEntry{
		ID: newGrantID(), UserID: userID, Type: typ, AmountMicrocredits: micro,
		Pool: string(model.CreditPoolGeneral), ReferenceKey: &key, Note: note, CreatedAt: now,
		PaymentOrderID: paymentOrderID,
	}
	created := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "reference_key"}}, DoNothing: true}).Create(&entry)
	if created.Error != nil {
		return nil, false, created.Error
	}
	locked, err := lockCreditAccount(tx, userID)
	if err != nil {
		return nil, false, err
	}
	account = *locked
	if created.RowsAffected == 0 {
		return &account, false, nil
	}
	if err := applyPoolDelta(&account, model.CreditPoolGeneral, micro, 0); err != nil {
		return nil, false, err
	}
	account.UpdatedAt = now
	account.Version++
	if err := tx.Save(&account).Error; err != nil {
		return nil, false, err
	}
	model.FillCreditLedger(&entry, &account, micro, 0)
	if err := tx.Model(&model.CreditLedgerEntry{}).Where("id = ?", entry.ID).Updates(map[string]any{
		"account_id":                   entry.AccountID,
		"amount_microcredits":          entry.AmountMicrocredits,
		"note":                         entry.Note,
		"payment_order_id":             entry.PaymentOrderID,
		"available_delta_microcredits": entry.AvailableDeltaMicrocredits,
		"reserved_delta_microcredits":  entry.ReservedDeltaMicrocredits,
		"available_after_microcredits": entry.AvailableAfterMicrocredits,
		"reserved_after_microcredits":  entry.ReservedAfterMicrocredits,
	}).Error; err != nil {
		return nil, false, err
	}
	return &account, true, nil
}

func CreditReferenceExists(referenceKey string) (bool, error) {
	db, err := DB()
	if err != nil {
		return false, err
	}
	var n int64
	err = db.Model(&model.CreditLedgerEntry{}).Where("reference_key = ?", referenceKey).Count(&n).Error
	return n > 0, err
}

func newGrantID() string {
	return "credit-" + uuid.NewString()
}

func ListBillingOrders(status, keyword string, page, pageSize int) ([]model.BillingOrder, map[string]string, int64, error) {
	db, err := DB()
	if err != nil {
		return nil, nil, 0, err
	}
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}
	tx := db.Model(&model.BillingOrder{}).Joins("LEFT JOIN users ON users.id = billing_orders.user_id")
	switch status {
	case "", "all":
	case "review":
		staleRunning := time.Now().UTC().Add(-40 * time.Minute).Format(time.RFC3339)
		tx = tx.Where(
			`billing_orders.status = ? OR (billing_orders.status = ? AND billing_orders.updated_at < ?) OR (billing_orders.status = ? AND `+billingReviewReservedFailedSQL+`)`,
			model.BillingStatusUncertain,
			model.BillingStatusRunning,
			staleRunning,
			model.BillingStatusReserved,
			unifiedTaskFailedStatuses,
		)
	default:
		tx = tx.Where("billing_orders.status = ?", status)
	}
	keyword = strings.TrimSpace(keyword)
	if keyword != "" {
		like := "%" + keyword + "%"
		lower := "%" + strings.ToLower(keyword) + "%"
		tx = tx.Where(
			"billing_orders.id LIKE ? OR billing_orders.user_id LIKE ? OR LOWER(billing_orders.model_key) LIKE ? OR LOWER(billing_orders.scene) LIKE ? OR LOWER(billing_orders.provider_request_id) LIKE ? OR LOWER(users.username) LIKE ?",
			like, like, lower, lower, lower, lower,
		)
	}
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, nil, 0, err
	}
	type billingOrderListRow struct {
		model.BillingOrder
		UserAccount string `gorm:"column:user_account"`
	}
	var rows []billingOrderListRow
	err = tx.Select("billing_orders.*, users.username AS user_account").
		Order("billing_orders.created_at desc").
		Offset((page - 1) * pageSize).
		Limit(pageSize).
		Find(&rows).Error
	if err != nil {
		return nil, nil, 0, err
	}
	items := make([]model.BillingOrder, 0, len(rows))
	usernames := make(map[string]string, len(rows))
	for _, row := range rows {
		items = append(items, row.BillingOrder)
		if row.UserAccount != "" {
			usernames[row.BillingOrder.UserID] = row.UserAccount
		}
	}
	return items, usernames, total, err
}

func MarkStaleBillingUncertain(olderThan time.Time) error {
	db, err := DB()
	if err != nil {
		return err
	}
	cutoff := olderThan.UTC().Format(time.RFC3339)
	return db.Model(&model.BillingOrder{}).
		Where("status IN ? AND created_at < ?", []string{model.BillingStatusReserved, model.BillingStatusRunning}, cutoff).
		Updates(map[string]any{
			"status":     model.BillingStatusUncertain,
			"note":       "超时未结算，转入待核对",
			"updated_at": time.Now().UTC().Format(time.RFC3339),
		}).Error
}

var ErrBillingNotReviewable = errors.New("账单当前状态不能审核")
