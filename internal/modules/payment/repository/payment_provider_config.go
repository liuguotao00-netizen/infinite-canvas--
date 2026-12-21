package repository

import (
	"errors"
	paymentdto "mfncanvas/internal/modules/payment/dto"
	kernel "mfncanvas/internal/platform/kernel"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func (store *Store) LatestPaymentProviderConfig(providerID string) (*paymentdto.PaymentProviderConfig, error) {
	db := store.DB()
	var err error
	var row paymentdto.PaymentProviderConfig
	err = db.Where("provider_id = ?", providerID).Order("version desc").First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (store *Store) GetPaymentProviderConfig(id string) (*paymentdto.PaymentProviderConfig, error) {
	db := store.DB()
	var err error
	var row paymentdto.PaymentProviderConfig
	err = db.Where("id = ?", id).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// CreatePaymentProviderConfig 写入新不可变版本（Version = max+1）。
func (store *Store) CreatePaymentProviderConfig(row *paymentdto.PaymentProviderConfig) error {
	db := store.DB()
	return db.Transaction(func(tx *gorm.DB) error {
		var latest struct{ Version int64 }
		if err := tx.Model(&paymentdto.PaymentProviderConfig{}).Select("COALESCE(MAX(version), 0) AS version").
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

func (store *Store) CreatePaymentReconciliationRun(run *paymentdto.PaymentReconciliationRun, items []paymentdto.PaymentReconciliationItem) error {
	db := store.DB()
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(run).Error; err != nil {
			return err
		}
		if len(items) == 0 {
			return nil
		}
		return tx.Create(&items).Error
	})
}

// CompletePaymentReconciliationRun 在同一事务内更新对账批次并写入明细；
// 任一步失败整体回滚，避免批次显示 completed 但明细缺失。
func (store *Store) CompletePaymentReconciliationRun(run *paymentdto.PaymentReconciliationRun, items []paymentdto.PaymentReconciliationItem) error {
	db := store.DB()
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(run).Error; err != nil {
			return err
		}
		if len(items) == 0 {
			return nil
		}
		return tx.Create(&items).Error
	})
}

func (store *Store) ListPaymentReconciliationRunsFiltered(q kernel.Query) ([]paymentdto.PaymentReconciliationRun, int64, error) {
	db := store.DB()
	var err error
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
	query := db.Model(&paymentdto.PaymentReconciliationRun{})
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
	var rows []paymentdto.PaymentReconciliationRun
	err = query.Order("created_at desc, id desc").Limit(pageSize).Offset((page - 1) * pageSize).Find(&rows).Error
	return rows, total, err
}

func (store *Store) GetPaymentReconciliationRun(id string) (*paymentdto.PaymentReconciliationRun, error) {
	db := store.DB()
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, nil
	}
	var row paymentdto.PaymentReconciliationRun
	if err := db.Where("id = ?", id).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &row, nil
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
	query := db.Model(&paymentdto.PaymentReconciliationItem{}).Where("run_id = ?", runID)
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
	var rows []paymentdto.PaymentReconciliationItem
	err := query.Order("created_at asc, id asc").Offset((page - 1) * pageSize).Limit(pageSize).Find(&rows).Error
	return rows, total, err
}
