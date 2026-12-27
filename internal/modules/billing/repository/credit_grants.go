package repository

import (
	"errors"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingmodel "mfncanvas/internal/modules/billing/model"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (store *Store) GrantCreditsOnce(userID string, typ billingdto.CreditLedgerType, micro int64, referenceKey, note string) (*billingdto.CreditAccount, bool, error) {
	if micro <= 0 || referenceKey == "" {
		account, err := store.GetOrCreateCreditAccount(userID)
		return account, false, err
	}
	db := store.DB()
	var err error
	var account *billingdto.CreditAccount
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

func GrantCreditsOnceTx(tx *gorm.DB, userID string, typ billingdto.CreditLedgerType, micro int64, referenceKey, note, paymentOrderID string) (*billingdto.CreditAccount, bool, error) {
	if micro <= 0 || referenceKey == "" {
		account, err := lockCreditAccount(tx, userID)
		return account, false, err
	}
	var account billingdto.CreditAccount
	now := time.Now().UTC().Format(time.RFC3339)
	key := referenceKey
	entry := billingdto.CreditLedgerEntry{
		ID: newGrantID(), UserID: userID, Type: typ, AmountMicrocredits: micro,
		Pool: string(billingdto.CreditPoolGeneral), ReferenceKey: &key, Note: note, CreatedAt: now,
		PaymentOrderID: paymentOrderID,
	}
	entryRow := billingmodel.CreditLedgerEntry(entry)
	created := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "reference_key"}}, DoNothing: true}).Create(&entryRow)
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
	if err := applyPoolDelta(&account, billingdto.CreditPoolGeneral, micro, 0); err != nil {
		return nil, false, err
	}
	account.UpdatedAt = now
	account.Version++
	accountRow := billingmodel.CreditAccount(account)
	if err := tx.Save(&accountRow).Error; err != nil {
		return nil, false, err
	}
	billingdto.FillCreditLedger(&entry, &account, micro, 0)
	if err := tx.Model(&billingmodel.CreditLedgerEntry{}).Where("id = ?", entry.ID).Updates(map[string]any{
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

func (store *Store) CreditReferenceExists(referenceKey string) (bool, error) {
	db := store.DB()
	var err error
	var n int64
	err = db.Model(&billingmodel.CreditLedgerEntry{}).Where("reference_key = ?", referenceKey).Count(&n).Error
	return n > 0, err
}

func newGrantID() string {
	return "credit-" + uuid.NewString()
}

func (store *Store) ListBillingOrders(failedIDs, directory *gorm.DB, status, keyword string, page, pageSize int) ([]billingdto.BillingOrder, map[string]string, int64, error) {
	db := store.DB()
	var err error
	if directory == nil {
		return nil, nil, 0, errors.New("账单列表缺少用户目录投影")
	}
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}
	keyword = strings.TrimSpace(keyword)
	staleRunning := time.Now().UTC().Add(-40 * time.Minute).Format(time.RFC3339)
	applyFilters := func(joinDirectory bool) *gorm.DB {
		q := db.Model(&billingmodel.BillingOrder{})
		if joinDirectory {
			q = q.Joins("LEFT JOIN (?) AS directory ON directory.id = billing_orders.user_id", directory.Session(&gorm.Session{}))
		}
		switch status {
		case "", "all":
		case "review":
			// 先收窄至未终态集合以命中 idx_billing_orders_status，再用 LEFT JOIN 替代 OR 内嵌 IN 子查询，
			// 避免 PostgreSQL 无法半连接展平而退化为逐行 SubPlan。
			q = q.Where("billing_orders.status IN ?", []string{
				billingdto.BillingStatusUncertain,
				billingdto.BillingStatusRunning,
				billingdto.BillingStatusReserved,
			})
			if failedIDs != nil {
				q = q.Joins(
					"LEFT JOIN (?) AS failed_tasks ON billing_orders.status = ? AND billing_orders.task_id <> '' AND failed_tasks.id = billing_orders.task_id",
					failedIDs.Session(&gorm.Session{}),
					billingdto.BillingStatusReserved,
				).Where(
					`billing_orders.status = ? OR (billing_orders.status = ? AND billing_orders.updated_at < ?) OR (billing_orders.status = ? AND billing_orders.task_id <> '' AND failed_tasks.id IS NOT NULL)`,
					billingdto.BillingStatusUncertain,
					billingdto.BillingStatusRunning,
					staleRunning,
					billingdto.BillingStatusReserved,
				)
			} else {
				q = q.Where(
					`billing_orders.status = ? OR (billing_orders.status = ? AND billing_orders.updated_at < ?)`,
					billingdto.BillingStatusUncertain,
					billingdto.BillingStatusRunning,
					staleRunning,
				)
			}
		default:
			q = q.Where("billing_orders.status = ?", status)
		}
		if keyword != "" {
			like := "%" + keyword + "%"
			lower := "%" + strings.ToLower(keyword) + "%"
			q = q.Where(
				"billing_orders.id LIKE ? OR billing_orders.user_id LIKE ? OR LOWER(billing_orders.model_key) LIKE ? OR LOWER(billing_orders.scene) LIKE ? OR LOWER(billing_orders.provider_request_id) LIKE ? OR LOWER(directory.username) LIKE ?",
				like, like, lower, lower, lower, lower,
			)
		}
		return q
	}
	var total int64
	if err := applyFilters(keyword != "").Count(&total).Error; err != nil {
		return nil, nil, 0, err
	}
	type billingOrderListRow struct {
		billingmodel.BillingOrder
		UserAccount string `gorm:"column:user_account"`
	}
	var rows []billingOrderListRow
	err = applyFilters(true).Select("billing_orders.*, directory.username AS user_account").
		Order("billing_orders.created_at desc, billing_orders.id desc").
		Offset((page - 1) * pageSize).
		Limit(pageSize).
		Find(&rows).Error
	if err != nil {
		return nil, nil, 0, err
	}
	items := make([]billingdto.BillingOrder, 0, len(rows))
	usernames := make(map[string]string, len(rows))
	for _, row := range rows {
		items = append(items, toBillingOrderDTO(row.BillingOrder))
		if row.UserAccount != "" {
			usernames[row.BillingOrder.UserID] = row.UserAccount
		}
	}
	return items, usernames, total, err
}
