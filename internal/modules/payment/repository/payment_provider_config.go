package repository

import (
	"errors"
	paymentdto "mfncanvas/internal/modules/payment/dto"
	paymentmodel "mfncanvas/internal/modules/payment/model"
	"mfncanvas/internal/platform/database"
	kernel "mfncanvas/internal/platform/kernel"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func (store *Store) LatestPaymentProviderConfig(providerID string) (*paymentmodel.PaymentProviderConfig, error) {
	db := store.DB()
	var row paymentmodel.PaymentProviderConfig
	err := db.Where("provider_id = ?", providerID).Order("version desc").First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (store *Store) GetPaymentProviderConfig(id string) (*paymentmodel.PaymentProviderConfig, error) {
	db := store.DB()
	var row paymentmodel.PaymentProviderConfig
	err := db.Where("id = ?", id).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// CreatePaymentProviderConfig 写入新不可变版本（Version = max+1）。
func (store *Store) CreatePaymentProviderConfig(row *paymentmodel.PaymentProviderConfig) error {
	db := store.DB()
	return db.Transaction(func(tx *gorm.DB) error {
		var latest struct{ Version int64 }
		if err := tx.Model(&paymentmodel.PaymentProviderConfig{}).Select("COALESCE(MAX(version), 0) AS version").
			Where("provider_id = ?", row.ProviderID).Scan(&latest).Error; err != nil {
			return err
		}
		row.Version = latest.Version + 1
		if row.ID == "" {
			row.ID = "ppc-" + uuid.NewString()
		}
		if row.CreatedAt == "" {
			row.CreatedAt = time.Now().UTC().Format(time.RFC3339)
		}
		if row.CloseAfterMinutes <= 0 {
			row.CloseAfterMinutes = 30
		}
		return tx.Create(row).Error
	})
}

// BeginPaymentReconciliation 原子开启一笔对账批次：
// 1. 先将超过超时阈值（staleBeforeRFC3339）的僵死 running 批次标记为 failed；
// 2. 若同 (provider_id, bill_date) 仍存在活跃 running 批次，或并发插入触发部分唯一索引冲突，返回 409 Conflict；
// 3. 保留所有历史对账批次与明细，绝不覆盖或删除旧审计记录。
func (store *Store) BeginPaymentReconciliation(run *paymentdto.PaymentReconciliationRun, staleBeforeRFC3339 string) error {
	if run == nil {
		return kernel.BadRequest("对账批次不能为空")
	}
	db := store.DB()
	return db.Transaction(func(tx *gorm.DB) error {
		nowStr := time.Now().UTC().Format(time.RFC3339)
		if strings.TrimSpace(staleBeforeRFC3339) != "" {
			if err := tx.Model(&paymentmodel.PaymentReconciliationRun{}).
				Where("provider_id = ? AND bill_date = ? AND status = ? AND started_at < ?",
					run.ProviderID, run.BillDate, "running", staleBeforeRFC3339).
				Updates(map[string]any{
					"status":       "failed",
					"error":        "对账执行超时，已由新批次接管",
					"completed_at": nowStr,
				}).Error; err != nil {
				return err
			}
		}
		var activeCount int64
		if err := tx.Model(&paymentmodel.PaymentReconciliationRun{}).
			Where("provider_id = ? AND bill_date = ? AND status = ?", run.ProviderID, run.BillDate, "running").
			Count(&activeCount).Error; err != nil {
			return err
		}
		if activeCount > 0 {
			return kernel.Conflict("该渠道当日对账正在执行，请稍后再试")
		}
		row := paymentmodel.PaymentReconciliationRun(*run)
		if err := tx.Create(&row).Error; err != nil {
			if isUniqueConstraintError(err) {
				return kernel.Conflict("该渠道当日对账正在执行，请稍后再试")
			}
			return err
		}
		return nil
	})
}

func isUniqueConstraintError(err error) bool {
	return database.IsUniqueViolation(err)
}

const paymentReconciliationItemBatchSize = 1000

func (store *Store) CreatePaymentReconciliationRun(run *paymentdto.PaymentReconciliationRun, items []paymentdto.PaymentReconciliationItem) error {
	db := store.DB()
	return db.Transaction(func(tx *gorm.DB) error {
		row := paymentmodel.PaymentReconciliationRun(*run)
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
		if len(items) == 0 {
			return nil
		}
		itemRows := paymentReconciliationItemsToModel(items)
		return tx.CreateInBatches(&itemRows, paymentReconciliationItemBatchSize).Error
	})
}

// CompletePaymentReconciliationRun 在批次仍为当前运行代次（status=running 且 started_at 匹配）时更新批次并写入明细；
// 任一步失败整体回滚。被接管（已标记 failed）或已被并发完成的旧执行者返回 409，绝不覆盖终态或写入陈旧明细。
func (store *Store) CompletePaymentReconciliationRun(run *paymentdto.PaymentReconciliationRun, items []paymentdto.PaymentReconciliationItem) error {
	if run == nil {
		return kernel.BadRequest("对账批次不能为空")
	}
	db := store.DB()
	return db.Transaction(func(tx *gorm.DB) error {
		updated := tx.Model(&paymentmodel.PaymentReconciliationRun{}).
			Where("id = ? AND status = ? AND started_at = ?", run.ID, "running", run.StartedAt).
			Updates(map[string]any{
				"status": run.Status, "scanned": run.Scanned, "paid": run.Paid, "closed": run.Closed,
				"failed": run.Failed, "match_items": run.MatchItems, "recovered_items": run.RecoveredItems,
				"error": run.Error, "completed_at": run.CompletedAt,
			})
		if updated.Error != nil {
			return updated.Error
		}
		if updated.RowsAffected != 1 {
			return kernel.Conflict("对账批次已被接管或结束，旧执行结果未写入")
		}
		if len(items) == 0 {
			return nil
		}
		itemRows := paymentReconciliationItemsToModel(items)
		return tx.CreateInBatches(&itemRows, paymentReconciliationItemBatchSize).Error
	})
}

func (store *Store) ListPaymentReconciliationRunsFiltered(q kernel.Query) ([]paymentdto.PaymentReconciliationRun, int64, error) {
	db := store.DB()
	page := q.Page
	if page <= 0 {
		page = 1
	}
	pageSize := q.PageSize
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}
	query := db.Model(&paymentmodel.PaymentReconciliationRun{})
	kind := strings.TrimSpace(q.Method)
	if kind == "" {
		kind = "trade_bill"
	}
	query = query.Where("kind = ?", kind)
	if provider := strings.TrimSpace(q.Provider); provider != "" {
		query = query.Where("provider_id = ?", provider)
	}
	if status := strings.TrimSpace(q.Status); status != "" {
		query = query.Where("status = ?", status)
	}
	if from := strings.TrimSpace(q.Date); from != "" {
		query = query.Where("bill_date >= ?", from)
	}
	if to := strings.TrimSpace(q.ToDate); to != "" {
		query = query.Where("bill_date <= ?", to)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []paymentmodel.PaymentReconciliationRun
	err := query.Order("created_at desc, id desc").Limit(pageSize).Offset((page - 1) * pageSize).Find(&rows).Error
	return paymentReconciliationRunsToDTO(rows), total, err
}

func (store *Store) GetPaymentReconciliationRun(id string) (*paymentdto.PaymentReconciliationRun, error) {
	db := store.DB()
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, nil
	}
	var row paymentmodel.PaymentReconciliationRun
	if err := db.Where("id = ?", id).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	out := paymentdto.PaymentReconciliationRun(row)
	return &out, nil
}

func (store *Store) ListPaymentReconciliationItemsFiltered(runID, result string, page, pageSize int) ([]paymentdto.PaymentReconciliationItem, int64, error) {
	db := store.DB()
	runID = strings.TrimSpace(runID)
	if runID == "" {
		return []paymentdto.PaymentReconciliationItem{}, 0, nil
	}
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}
	query := db.Model(&paymentmodel.PaymentReconciliationItem{}).Where("run_id = ?", runID)
	result = strings.TrimSpace(result)
	switch result {
	case "", "all":
	case "abnormal":
		query = query.Where("result NOT IN ?", []string{"matched", "recovered"})
	default:
		query = query.Where("result = ?", result)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []paymentmodel.PaymentReconciliationItem
	err := query.Order("created_at asc, id asc").Offset((page - 1) * pageSize).Limit(pageSize).Find(&rows).Error
	return paymentReconciliationItemsToDTO(rows), total, err
}

func paymentReconciliationRunsToDTO(rows []paymentmodel.PaymentReconciliationRun) []paymentdto.PaymentReconciliationRun {
	if rows == nil {
		return nil
	}
	out := make([]paymentdto.PaymentReconciliationRun, len(rows))
	for i, row := range rows {
		out[i] = paymentdto.PaymentReconciliationRun(row)
	}
	return out
}

func paymentReconciliationItemsToDTO(rows []paymentmodel.PaymentReconciliationItem) []paymentdto.PaymentReconciliationItem {
	if rows == nil {
		return nil
	}
	out := make([]paymentdto.PaymentReconciliationItem, len(rows))
	for i, row := range rows {
		out[i] = paymentdto.PaymentReconciliationItem(row)
	}
	return out
}

func paymentReconciliationItemsToModel(items []paymentdto.PaymentReconciliationItem) []paymentmodel.PaymentReconciliationItem {
	if items == nil {
		return nil
	}
	out := make([]paymentmodel.PaymentReconciliationItem, len(items))
	for i, item := range items {
		out[i] = paymentmodel.PaymentReconciliationItem(item)
	}
	return out
}
