package repository

import (
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"mfncanvas/internal/model"
)

func GetBillingOrder(id string) (*model.BillingOrder, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var item model.BillingOrder
	err = db.Where("id = ?", id).First(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}

func GetBillingOrderByIdempotency(key string) (*model.BillingOrder, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var item model.BillingOrder
	err = db.Where("idempotency_key = ?", key).First(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}

func MarkBillingOrderStatus(id, status string, extra map[string]any) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		order, err := LockBillingOrder(tx, id)
		if err != nil {
			return err
		}
		if extra == nil {
			extra = map[string]any{}
		}
		extra["status"] = status
		extra["updated_at"] = time.Now().UTC().Format(time.RFC3339)
		return updateBillingOrderState(tx, order, extra)
	})
}

func ListSettledBillingOrders(limit int) ([]model.BillingOrder, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 5000
	}
	var items []model.BillingOrder
	err = db.Where("status = ?", model.BillingStatusSettled).Order("settled_at DESC").Limit(limit).Find(&items).Error
	return items, err
}

func LockBillingOrder(tx *gorm.DB, id string) (*model.BillingOrder, error) {
	var item model.BillingOrder
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id).First(&item).Error; err != nil {
		return nil, err
	}
	return &item, nil
}
