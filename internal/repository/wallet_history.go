package repository

import (
	"errors"
	"strings"

	"mfncanvas/internal/model"
)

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
	PaymentProviderID    string
}

// AdminWalletHistory 全站钱包投影（管理端算力流水）。
func AdminWalletHistory(q model.Query) ([]model.CreditLedgerEntry, int64, error) {
	db, err := DB()
	if err != nil {
		return nil, 0, err
	}
	q.Normalize()
	entryType := strings.TrimSpace(q.Type)

	ledger := db.Model(&model.CreditLedgerEntry{}).
		Select(`credit_ledger_entries.id, credit_ledger_entries.type, credit_ledger_entries.amount_microcredits,
			COALESCE(credit_ledger_entries.model, '') AS model, COALESCE(credit_ledger_entries.scene, '') AS scene,
			COALESCE(credit_ledger_entries.note, '') AS note, credit_ledger_entries.created_at,
			credit_ledger_entries.user_id, COALESCE(users.username, '') AS user_display_name,
			'' AS billing_order_id, '' AS billing_status, 0 AS reserved_microcredits,
			0 AS charged_microcredits, 0 AS refunded_microcredits,
			COALESCE(payment_orders.provider_id, '') AS payment_provider_id`).
		Joins("LEFT JOIN users ON users.id = credit_ledger_entries.user_id").
		Joins("LEFT JOIN payment_orders ON payment_orders.id = credit_ledger_entries.payment_order_id AND payment_orders.user_id = credit_ledger_entries.user_id").
		Where("(credit_ledger_entries.billing_order_id = '' OR credit_ledger_entries.billing_order_id IS NULL) AND credit_ledger_entries.type <> ?",
			model.CreditLedgerReserve)

	orders := db.Model(&model.BillingOrder{}).
		Select(`billing_orders.id, ? AS type, 0 AS amount_microcredits,
			COALESCE(billing_orders.model_key, '') AS model, COALESCE(billing_orders.scene, '') AS scene,
			CASE WHEN billing_orders.status = ? THEN COALESCE((
				SELECT note FROM credit_ledger_entries
				WHERE billing_order_id = billing_orders.id AND type = ?
				ORDER BY created_at DESC, id DESC LIMIT 1
			), '') ELSE COALESCE(billing_orders.error_text, billing_orders.note, '') END AS note,
			billing_orders.created_at, billing_orders.user_id, COALESCE(users.username, '') AS user_display_name,
			billing_orders.id AS billing_order_id, billing_orders.status AS billing_status,
			billing_orders.reserved_amount_microcredits AS reserved_microcredits,
			billing_orders.actual_amount_microcredits AS charged_microcredits,
			billing_orders.refunded_amount_microcredits AS refunded_microcredits, '' AS payment_provider_id`,
			model.CreditLedgerBilling, model.BillingStatusSettled, model.CreditLedgerConsume).
		Joins("LEFT JOIN users ON users.id = billing_orders.user_id")

	switch entryType {
	case "income":
		ledger = ledger.Where("(credit_ledger_entries.type IN ? OR (credit_ledger_entries.type = ? AND credit_ledger_entries.amount_microcredits > 0))",
			[]model.CreditLedgerType{
				model.CreditLedgerRedeem, model.CreditLedgerPaymentTopup, model.CreditLedgerMembershipBonus,
				model.CreditLedgerAdminGrant, model.CreditLedgerAdminAdjust, model.CreditLedgerSignupBonus,
				model.CreditLedgerCheckinBonus,
			}, model.CreditLedgerTeamTransfer)
		orders = orders.Where("1 = 0")
	case "expenses":
		ledger = ledger.Where("(credit_ledger_entries.type IN ? OR (credit_ledger_entries.type = ? AND credit_ledger_entries.amount_microcredits < 0))",
			[]model.CreditLedgerType{model.CreditLedgerConsume, model.CreditLedgerRefund}, model.CreditLedgerTeamTransfer)
	}
	if keyword := strings.TrimSpace(q.Keyword); keyword != "" {
		like := "%" + keyword + "%"
		lower := "%" + strings.ToLower(keyword) + "%"
		ledger = ledger.Where(
			"credit_ledger_entries.user_id LIKE ? OR LOWER(users.username) LIKE ? OR credit_ledger_entries.note LIKE ? OR LOWER(credit_ledger_entries.type) LIKE ?",
			like, lower, like, lower,
		)
		orders = orders.Where(
			"billing_orders.id LIKE ? OR billing_orders.user_id LIKE ? OR LOWER(billing_orders.model_key) LIKE ? OR LOWER(users.username) LIKE ?",
			like, like, lower, lower,
		)
	}
	if q.Date != "" {
		ledger = ledger.Where("SUBSTR(credit_ledger_entries.created_at, 1, 10) = ?", q.Date)
		orders = orders.Where("SUBSTR(billing_orders.created_at, 1, 10) = ?", q.Date)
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
	return walletRowsToEntries(rows, ""), total, nil
}

func walletRowsToEntries(rows []walletHistoryRow, accountID string) []model.CreditLedgerEntry {
	out := make([]model.CreditLedgerEntry, 0, len(rows))
	for _, row := range rows {
		userID := row.UserID
		if userID == "" {
			userID = personalUserIDFromAccount(accountID)
		}
		entryAccount := accountID
		if entryAccount == "" && userID != "" {
			entryAccount = model.PersonalAccountID(userID)
		}
		entry := model.CreditLedgerEntry{
			ID: row.ID, AccountID: entryAccount, UserID: userID, Type: model.CreditLedgerType(row.Type),
			AmountMicrocredits: row.AmountMicrocredits, Model: row.Model, Scene: row.Scene, Note: row.Note,
			CreatedAt: row.CreatedAt, BillingOrderID: row.BillingOrderID,
			BillingStatus: row.BillingStatus, ReservedMicrocredits: row.ReservedMicrocredits,
			ChargedMicrocredits: row.ChargedMicrocredits, RefundedMicrocredits: row.RefundedMicrocredits,
			UserDisplayName: row.UserDisplayName,
		}
		if row.Type == string(model.CreditLedgerBilling) {
			entry.Type = model.CreditLedgerBilling
		}
		hydrateLedgerDisplay(&entry)
		out = append(out, entry)
	}
	return out
}

// WalletHistory 影策式 UNION：无 billing_order_id 的流水 + 账单投影（隐藏 reserve 行）。
func WalletHistory(accountID string, q model.Query) ([]model.CreditLedgerEntry, int64, error) {
	accountID = strings.TrimSpace(accountID)
	if accountID == "" {
		return nil, 0, errors.New("wallet account required")
	}
	db, err := DB()
	if err != nil {
		return nil, 0, err
	}
	q.Normalize()
	entryType := strings.TrimSpace(q.Type)

	ledger := db.Model(&model.CreditLedgerEntry{}).
		Select(`credit_ledger_entries.id, credit_ledger_entries.type, credit_ledger_entries.amount_microcredits,
			COALESCE(credit_ledger_entries.model, '') AS model, COALESCE(credit_ledger_entries.scene, '') AS scene,
			COALESCE(credit_ledger_entries.note, '') AS note, credit_ledger_entries.created_at,
			'' AS billing_order_id, '' AS billing_status, 0 AS reserved_microcredits,
			0 AS charged_microcredits, 0 AS refunded_microcredits,
			COALESCE(payment_orders.provider_id, '') AS payment_provider_id`).
		Joins("LEFT JOIN payment_orders ON payment_orders.id = credit_ledger_entries.payment_order_id AND payment_orders.user_id = credit_ledger_entries.user_id").
		Where("credit_ledger_entries.account_id = ? AND (credit_ledger_entries.billing_order_id = '' OR credit_ledger_entries.billing_order_id IS NULL) AND credit_ledger_entries.type <> ?",
			accountID, model.CreditLedgerReserve)

	orders := db.Model(&model.BillingOrder{}).
		Select(`billing_orders.id, ? AS type, 0 AS amount_microcredits,
			COALESCE(billing_orders.model_key, '') AS model, COALESCE(billing_orders.scene, '') AS scene,
			CASE WHEN billing_orders.status = ? THEN COALESCE((
				SELECT note FROM credit_ledger_entries
				WHERE billing_order_id = billing_orders.id AND type = ?
				ORDER BY created_at DESC, id DESC LIMIT 1
			), '') ELSE COALESCE(billing_orders.error_text, billing_orders.note, '') END AS note,
			billing_orders.created_at, billing_orders.id AS billing_order_id, billing_orders.status AS billing_status,
			billing_orders.reserved_amount_microcredits AS reserved_microcredits,
			billing_orders.actual_amount_microcredits AS charged_microcredits,
			billing_orders.refunded_amount_microcredits AS refunded_microcredits, '' AS payment_provider_id`,
			model.CreditLedgerBilling, model.BillingStatusSettled, model.CreditLedgerConsume).
		Where("billing_orders.billing_account_id = ?", accountID)

	switch entryType {
	case "income":
		ledger = ledger.Where("(credit_ledger_entries.type IN ? OR (credit_ledger_entries.type = ? AND credit_ledger_entries.amount_microcredits > 0))",
			[]model.CreditLedgerType{
				model.CreditLedgerRedeem, model.CreditLedgerPaymentTopup, model.CreditLedgerMembershipBonus,
				model.CreditLedgerAdminGrant, model.CreditLedgerAdminAdjust, model.CreditLedgerSignupBonus,
				model.CreditLedgerCheckinBonus,
			}, model.CreditLedgerTeamTransfer)
		orders = orders.Where("1 = 0")
	case "expenses":
		ledger = ledger.Where("(credit_ledger_entries.type IN ? OR (credit_ledger_entries.type = ? AND credit_ledger_entries.amount_microcredits < 0))",
			[]model.CreditLedgerType{model.CreditLedgerConsume, model.CreditLedgerRefund}, model.CreditLedgerTeamTransfer)
	case "consume":
		ledger = ledger.Where("credit_ledger_entries.type = ?", model.CreditLedgerConsume)
		orders = orders.Where("billing_orders.status = ?", model.BillingStatusSettled)
	case "refund":
		ledger = ledger.Where("credit_ledger_entries.type = ?", model.CreditLedgerRefund)
		orders = orders.Where("billing_orders.status = ?", model.BillingStatusRefunded)
	}
	if keyword := strings.TrimSpace(q.Keyword); keyword != "" {
		like := "%" + keyword + "%"
		ledger = ledger.Where("credit_ledger_entries.note LIKE ? OR credit_ledger_entries.model LIKE ?", like, like)
		orders = orders.Where("billing_orders.model_key LIKE ? OR billing_orders.note LIKE ? OR billing_orders.error_text LIKE ?", like, like, like)
	}
	if q.Date != "" {
		ledger = ledger.Where("SUBSTR(credit_ledger_entries.created_at, 1, 10) = ?", q.Date)
		orders = orders.Where("SUBSTR(billing_orders.created_at, 1, 10) = ?", q.Date)
	}

	union := db.Table("(? UNION ALL ?) AS wallet_history", ledger, orders)
	var total int64
	if err := union.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	orderSQL := "created_at DESC, id DESC"
	if db.Dialector.Name() == "sqlite" {
		orderSQL = "created_at DESC, id DESC"
	}
	var rows []walletHistoryRow
	if err := union.Order(orderSQL).Offset(q.Offset()).Limit(q.PageSize).Find(&rows).Error; err != nil {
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