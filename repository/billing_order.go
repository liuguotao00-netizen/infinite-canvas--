package repository

import (
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"mfncanvas/model"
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

func CreateBillingOrder(order *model.BillingOrder) error {
	db, err := DB()
	if err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	if order.ID == "" {
		order.ID = "bo-" + uuid.NewString()
	}
	if strings.TrimSpace(order.IdempotencyKey) == "" {
		order.IdempotencyKey = order.ID
	}
	order.CreatedAt = now
	order.UpdatedAt = now
	if order.Status == "" {
		order.Status = model.BillingStatusReserved
	}
	return db.Create(order).Error
}

func UpdateBillingOrder(order *model.BillingOrder) error {
	db, err := DB()
	if err != nil {
		return err
	}
	order.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	return db.Save(order).Error
}

func MarkBillingOrderStatus(id, status string, extra map[string]any) error {
	db, err := DB()
	if err != nil {
		return err
	}
	if extra == nil {
		extra = map[string]any{}
	}
	extra["status"] = status
	extra["updated_at"] = time.Now().UTC().Format(time.RFC3339)
	return db.Model(&model.BillingOrder{}).Where("id = ?", id).Updates(extra).Error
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
