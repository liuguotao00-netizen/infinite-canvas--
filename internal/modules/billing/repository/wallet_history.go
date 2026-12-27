package repository

import (
	"errors"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingmodel "mfncanvas/internal/modules/billing/model"
	database "mfncanvas/internal/platform/database"

	kernel "mfncanvas/internal/platform/kernel"
	"strings"

	"gorm.io/gorm"
)

func filterWalletDate(query *gorm.DB, column, day string) *gorm.DB {
	start, nextDay, ok := database.DateStringRange(day)
	if !ok {
		return query.Where("1 = 0")
	}
	return query.Where(column+" >= ? AND "+column+" < ?", start, nextDay)
}

// hydrateSettledOrderNotes 对分页后的已结算账单批量回填最新 consume 流水备注，
// 替代原 SELECT 中的逐行关联子查询（每页最多 1 次索引查询）。
func hydrateSettledOrderNotes(db *gorm.DB, rows []walletHistoryRow) error {
	settledIDs := make([]string, 0, len(rows))
	seen := make(map[string]struct{}, len(rows))
	for i := range rows {
		if rows[i].BillingOrderID == "" || rows[i].BillingStatus != string(billingdto.BillingStatusSettled) {
			continue
		}
		if _, dup := seen[rows[i].BillingOrderID]; dup {
			continue
		}
		seen[rows[i].BillingOrderID] = struct{}{}
		settledIDs = append(settledIDs, rows[i].BillingOrderID)
	}
	if len(settledIDs) == 0 {
		return nil
	}
	type orderNoteRow struct {
		BillingOrderID string `gorm:"column:billing_order_id"`
		Note           string `gorm:"column:note"`
	}
	var notes []orderNoteRow
	if err := db.Raw(
		`SELECT DISTINCT ON (billing_order_id) billing_order_id, COALESCE(note, '') AS note
		FROM credit_ledger_entries
		WHERE billing_order_id IN ? AND type = ?
		ORDER BY billing_order_id, created_at DESC, id DESC`,
		settledIDs, billingdto.CreditLedgerConsume,
	).Scan(&notes).Error; err != nil {
		return err
	}
	noteByOrder := make(map[string]string, len(notes))
	for _, item := range notes {
		noteByOrder[item.BillingOrderID] = item.Note
	}
	for i := range rows {
		if rows[i].BillingOrderID != "" && rows[i].BillingStatus == string(billingdto.BillingStatusSettled) {
			rows[i].Note = noteByOrder[rows[i].BillingOrderID]
		}
	}
	return nil
}

type walletHistoryRow struct {
	ID                   string
	Type                 string
	AmountMicrocredits   int64
	Model                string
	Scene                string
	Note                 string
	CreatedAt            string
	UserID               string
	UserDisplayName      string
	BillingOrderID       string
	BillingStatus        string
	ReservedMicrocredits int64
	ChargedMicrocredits  int64
	RefundedMicrocredits int64
}

// AdminWalletHistory 全站钱包投影（管理端算力流水）。
func (store *Store) AdminWalletHistory(directory *gorm.DB, q kernel.Query) ([]billingdto.CreditLedgerEntry, int64, error) {
	db := store.DB()
	var err error
	if directory == nil {
		return nil, 0, errors.New("钱包流水缺少用户目录投影")
	}
	q.Normalize()
	entryType := strings.TrimSpace(q.Type)

	ledger := db.Model(&billingmodel.CreditLedgerEntry{}).
		Select(`credit_ledger_entries.id, credit_ledger_entries.type, credit_ledger_entries.amount_microcredits,
			COALESCE(credit_ledger_entries.model, '') AS model, COALESCE(credit_ledger_entries.scene, '') AS scene,
			COALESCE(credit_ledger_entries.note, '') AS note, credit_ledger_entries.created_at,
			credit_ledger_entries.user_id, COALESCE(directory.username, '') AS user_display_name,
			'' AS billing_order_id, '' AS billing_status, 0 AS reserved_microcredits,
			0 AS charged_microcredits, 0 AS refunded_microcredits`).
		Joins("LEFT JOIN (?) AS directory ON directory.id = credit_ledger_entries.user_id", directory).
		Where("(credit_ledger_entries.billing_order_id = '' OR credit_ledger_entries.billing_order_id IS NULL) AND credit_ledger_entries.type <> ?",
			billingdto.CreditLedgerReserve)

	orders := db.Model(&billingmodel.BillingOrder{}).
		Select(`billing_orders.id, ? AS type, 0 AS amount_microcredits,
			COALESCE(billing_orders.model_key, '') AS model, COALESCE(billing_orders.scene, '') AS scene,
			CASE WHEN billing_orders.status = ? THEN '' ELSE COALESCE(billing_orders.error_text, billing_orders.note, '') END AS note,
			billing_orders.created_at, billing_orders.user_id, COALESCE(directory.username, '') AS user_display_name,
			billing_orders.id AS billing_order_id, billing_orders.status AS billing_status,
			billing_orders.reserved_amount_microcredits AS reserved_microcredits,
			billing_orders.actual_amount_microcredits AS charged_microcredits,
			billing_orders.refunded_amount_microcredits AS refunded_microcredits`,
			billingdto.CreditLedgerBilling, billingdto.BillingStatusSettled).
		Joins("LEFT JOIN (?) AS directory ON directory.id = billing_orders.user_id", directory)

	switch entryType {
	case "income":
		ledger = ledger.Where("(credit_ledger_entries.type IN ? OR (credit_ledger_entries.type = ? AND credit_ledger_entries.amount_microcredits > 0))",
			[]billingdto.CreditLedgerType{
				billingdto.CreditLedgerRedeem, billingdto.CreditLedgerPaymentTopup, billingdto.CreditLedgerMembershipBonus,
				billingdto.CreditLedgerAdminGrant, billingdto.CreditLedgerAdminAdjust, billingdto.CreditLedgerSignupBonus,
				billingdto.CreditLedgerCheckinBonus,
			}, billingdto.CreditLedgerTeamTransfer)
		orders = orders.Where("1 = 0")
	case "expenses":
		ledger = ledger.Where("(credit_ledger_entries.type IN ? OR (credit_ledger_entries.type = ? AND credit_ledger_entries.amount_microcredits < 0))",
			[]billingdto.CreditLedgerType{billingdto.CreditLedgerConsume, billingdto.CreditLedgerRefund}, billingdto.CreditLedgerTeamTransfer)
	}
	if keyword := strings.TrimSpace(q.Keyword); keyword != "" {
		like := "%" + keyword + "%"
		lower := "%" + strings.ToLower(keyword) + "%"
		ledger = ledger.Where(
			"credit_ledger_entries.user_id LIKE ? OR LOWER(directory.username) LIKE ? OR credit_ledger_entries.note LIKE ? OR LOWER(credit_ledger_entries.type) LIKE ?",
			like, lower, like, lower,
		)
		orders = orders.Where(
			"billing_orders.id LIKE ? OR billing_orders.user_id LIKE ? OR LOWER(billing_orders.model_key) LIKE ? OR LOWER(directory.username) LIKE ?",
			like, like, lower, lower,
		)
	}
	if q.Date != "" {
		ledger = filterWalletDate(ledger, "credit_ledger_entries.created_at", q.Date)
		orders = filterWalletDate(orders, "billing_orders.created_at", q.Date)
	}

	union := db.Table("(? UNION ALL ?) AS wallet_history", ledger, orders)
	var total int64
	if err := union.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []walletHistoryRow
	err = union.Order("created_at DESC, id DESC").Offset(q.Offset()).Limit(q.PageSize).Find(&rows).Error
	if err != nil {
		return nil, 0, err
	}
	if err := hydrateSettledOrderNotes(db, rows); err != nil {
		return nil, 0, err
	}
	return walletRowsToEntries(rows, ""), total, nil
}

func walletRowsToEntries(rows []walletHistoryRow, accountID string) []billingdto.CreditLedgerEntry {
	out := make([]billingdto.CreditLedgerEntry, 0, len(rows))
	for _, row := range rows {
		userID := row.UserID
		if userID == "" {
			userID = personalUserIDFromAccount(accountID)
		}
		entryAccount := accountID
		if entryAccount == "" && userID != "" {
			entryAccount = billingdto.PersonalAccountID(userID)
		}
		entry := billingdto.CreditLedgerEntry{
			ID: row.ID, AccountID: entryAccount, UserID: userID, Type: billingdto.CreditLedgerType(row.Type),
			AmountMicrocredits: row.AmountMicrocredits, Model: row.Model, Scene: row.Scene, Note: row.Note,
			CreatedAt: row.CreatedAt, BillingOrderID: row.BillingOrderID,
			BillingStatus: row.BillingStatus, ReservedMicrocredits: row.ReservedMicrocredits,
			ChargedMicrocredits: row.ChargedMicrocredits, RefundedMicrocredits: row.RefundedMicrocredits,
			UserDisplayName: row.UserDisplayName,
		}
		if row.Type == string(billingdto.CreditLedgerBilling) {
			entry.Type = billingdto.CreditLedgerBilling
		}
		hydrateLedgerDisplay(&entry)
		out = append(out, entry)
	}
	return out
}

// WalletHistory 影策式 UNION：无 billing_order_id 的流水 + 账单投影（隐藏 reserve 行）。
func (store *Store) WalletHistory(accountID string, q kernel.Query) ([]billingdto.CreditLedgerEntry, int64, error) {
	accountID = strings.TrimSpace(accountID)
	if accountID == "" {
		return nil, 0, errors.New("wallet account required")
	}
	db := store.DB()
	q.Normalize()
	entryType := strings.TrimSpace(q.Type)

	ledger := db.Model(&billingmodel.CreditLedgerEntry{}).
		Select(`credit_ledger_entries.id, credit_ledger_entries.type, credit_ledger_entries.amount_microcredits,
			COALESCE(credit_ledger_entries.model, '') AS model, COALESCE(credit_ledger_entries.scene, '') AS scene,
			COALESCE(credit_ledger_entries.note, '') AS note, credit_ledger_entries.created_at,
			'' AS billing_order_id, '' AS billing_status, 0 AS reserved_microcredits,
			0 AS charged_microcredits, 0 AS refunded_microcredits`).
		Where("credit_ledger_entries.account_id = ? AND (credit_ledger_entries.billing_order_id = '' OR credit_ledger_entries.billing_order_id IS NULL) AND credit_ledger_entries.type <> ?",
			accountID, billingdto.CreditLedgerReserve)

	orders := db.Model(&billingmodel.BillingOrder{}).
		Select(`billing_orders.id, ? AS type, 0 AS amount_microcredits,
			COALESCE(billing_orders.model_key, '') AS model, COALESCE(billing_orders.scene, '') AS scene,
			CASE WHEN billing_orders.status = ? THEN '' ELSE COALESCE(billing_orders.error_text, billing_orders.note, '') END AS note,
			billing_orders.created_at, billing_orders.id AS billing_order_id, billing_orders.status AS billing_status,
			billing_orders.reserved_amount_microcredits AS reserved_microcredits,
			billing_orders.actual_amount_microcredits AS charged_microcredits,
			billing_orders.refunded_amount_microcredits AS refunded_microcredits`,
			billingdto.CreditLedgerBilling, billingdto.BillingStatusSettled).
		Where("billing_orders.billing_account_id = ?", accountID)

	switch entryType {
	case "income":
		ledger = ledger.Where("(credit_ledger_entries.type IN ? OR (credit_ledger_entries.type = ? AND credit_ledger_entries.amount_microcredits > 0))",
			[]billingdto.CreditLedgerType{
				billingdto.CreditLedgerRedeem, billingdto.CreditLedgerPaymentTopup, billingdto.CreditLedgerMembershipBonus,
				billingdto.CreditLedgerAdminGrant, billingdto.CreditLedgerAdminAdjust, billingdto.CreditLedgerSignupBonus,
				billingdto.CreditLedgerCheckinBonus,
			}, billingdto.CreditLedgerTeamTransfer)
		orders = orders.Where("1 = 0")
	case "expenses":
		ledger = ledger.Where("(credit_ledger_entries.type IN ? OR (credit_ledger_entries.type = ? AND credit_ledger_entries.amount_microcredits < 0))",
			[]billingdto.CreditLedgerType{billingdto.CreditLedgerConsume, billingdto.CreditLedgerRefund}, billingdto.CreditLedgerTeamTransfer)
	case "consume":
		ledger = ledger.Where("credit_ledger_entries.type = ?", billingdto.CreditLedgerConsume)
		orders = orders.Where("billing_orders.status = ?", billingdto.BillingStatusSettled)
	case "refund":
		ledger = ledger.Where("credit_ledger_entries.type = ?", billingdto.CreditLedgerRefund)
		orders = orders.Where("billing_orders.status = ?", billingdto.BillingStatusRefunded)
	}
	if keyword := strings.TrimSpace(q.Keyword); keyword != "" {
		like := "%" + keyword + "%"
		ledger = ledger.Where("credit_ledger_entries.note LIKE ? OR credit_ledger_entries.model LIKE ?", like, like)
		orders = orders.Where("billing_orders.model_key LIKE ? OR billing_orders.note LIKE ? OR billing_orders.error_text LIKE ?", like, like, like)
	}
	if q.Date != "" {
		ledger = filterWalletDate(ledger, "credit_ledger_entries.created_at", q.Date)
		orders = filterWalletDate(orders, "billing_orders.created_at", q.Date)
	}

	union := db.Table("(? UNION ALL ?) AS wallet_history", ledger, orders)
	var total int64
	if err := union.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	orderSQL := "created_at DESC, id DESC"
	var rows []walletHistoryRow
	if err := union.Order(orderSQL).Offset(q.Offset()).Limit(q.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	if err := hydrateSettledOrderNotes(db, rows); err != nil {
		return nil, 0, err
	}
	return walletRowsToEntries(rows, accountID), total, nil
}

func personalUserIDFromAccount(accountID string) string {
	const prefix = "personal:"
	if strings.HasPrefix(accountID, prefix) {
		return strings.TrimPrefix(accountID, prefix)
	}
	return ""
}
