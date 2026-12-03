package repository

import (
	"strings"

	"mfncanvas/model"
	"gorm.io/gorm"
)

func ListCreditPackages(q model.Query, enabledOnly bool) ([]model.CreditPackage, int64, error) {
	db, err := DB()
	if err != nil {
		return nil, 0, err
	}
	q.Normalize()
	tx := db.Model(&model.CreditPackage{})
	if enabledOnly {
		tx = tx.Where("enabled = ?", true)
	}
	if keyword := strings.TrimSpace(q.Keyword); keyword != "" {
		like := "%" + keyword + "%"
		tx = tx.Where("name LIKE ?", like)
	}
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var items []model.CreditPackage
	err = tx.Order("sort_order asc, created_at desc").Offset(q.Offset()).Limit(q.PageSize).Find(&items).Error
	return items, total, err
}

func GetCreditPackageByID(id string) (model.CreditPackage, bool, error) {
	db, err := DB()
	if err != nil {
		return model.CreditPackage{}, false, err
	}
	item := model.CreditPackage{}
	err = db.Where("id = ?", id).First(&item).Error
	if err == gorm.ErrRecordNotFound {
		return model.CreditPackage{}, false, nil
	}
	return item, err == nil, err
}

func SaveCreditPackage(item model.CreditPackage) (model.CreditPackage, error) {
	db, err := DB()
	if err != nil {
		return item, err
	}
	return item, db.Save(&item).Error
}