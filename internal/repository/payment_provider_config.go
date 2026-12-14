package repository

import (
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"mfncanvas/internal/model"

	"gorm.io/gorm"
)

func LatestPaymentProviderConfig(providerID string) (*model.PaymentProviderConfig, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var row model.PaymentProviderConfig
	err = db.Where("provider_id = ?", providerID).Order("version desc").First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func GetPaymentProviderConfig(id string) (*model.PaymentProviderConfig, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var row model.PaymentProviderConfig
	err = db.Where("id = ?", id).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func ListPaymentProviderConfigs(providerID string, limit int) ([]model.PaymentProviderConfig, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	tx := db.Model(&model.PaymentProviderConfig{})
	if providerID != "" {
		tx = tx.Where("provider_id = ?", providerID)
	}
	var rows []model.PaymentProviderConfig
	err = tx.Order("provider_id asc, version desc").Limit(limit).Find(&rows).Error
	return rows, err
}

// CreatePaymentProviderConfig 写入新不可变版本（Version = max+1）。
func CreatePaymentProviderConfig(row *model.PaymentProviderConfig) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var latest struct{ Version int64 }
		if err := tx.Model(&model.PaymentProviderConfig{}).Select("COALESCE(MAX(version), 0) AS version").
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

func CreatePaymentReconciliationRun(run *model.PaymentReconciliationRun, items []model.PaymentReconciliationItem) error {
	db, err := DB()
	if err != nil {
		return err
	}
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

func ListPaymentReconciliationRunsFiltered(q model.Query) ([]model.PaymentReconciliationRun, int64, error) {
	db, err := DB()
	if err != nil {
		return nil, 0, err
	}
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
	query := db.Model(&model.PaymentReconciliationRun{})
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
	var rows []model.PaymentReconciliationRun
	err = query.Order("created_at desc, id desc").Limit(pageSize).Offset((page - 1) * pageSize).Find(&rows).Error
	return rows, total, err
}

func GetPaymentReconciliationRun(id string) (*model.PaymentReconciliationRun, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, nil
	}
	var row model.PaymentReconciliationRun
	if err := db.Where("id = ?", id).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &row, nil
}

func ListPaymentReconciliationItemsFiltered(runID, result string) ([]model.PaymentReconciliationItem, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	runID = strings.TrimSpace(runID)
	if runID == "" {
		return nil, nil
	}
	query := db.Where("run_id = ?", runID)
	result = strings.TrimSpace(result)
	switch result {
	case "", "all":
	case "abnormal":
		query = query.Where("result NOT IN ?", []string{"matched", "recovered"})
	default:
		query = query.Where("result = ?", result)
	}
	var rows []model.PaymentReconciliationItem
	err = query.Order("created_at asc").Find(&rows).Error
	return rows, err
}
