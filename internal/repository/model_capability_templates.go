package repository

import (
	"strings"
	"time"

	"github.com/google/uuid"
	"mfncanvas/internal/model"

	"gorm.io/gorm"
)

const maxModelCapabilityTemplates = 64

func hydrateModelCapabilityTemplate(item *model.ModelCapabilityTemplate) {
	if item == nil {
		return
	}
	raw := strings.TrimSpace(item.CapabilityConfigJSON)
	if raw == "" {
		item.CapabilityConfig = nil
		return
	}
	item.CapabilityConfig = []byte(raw)
}

func ListModelCapabilityTemplates(capability string) ([]model.ModelCapabilityTemplate, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	q := db.Model(&model.ModelCapabilityTemplate{}).Order("updated_at DESC")
	if c := strings.TrimSpace(capability); c != "" {
		q = q.Where("capability = ?", c)
	}
	var items []model.ModelCapabilityTemplate
	if err := q.Find(&items).Error; err != nil {
		return nil, err
	}
	for i := range items {
		hydrateModelCapabilityTemplate(&items[i])
	}
	return items, nil
}

func CreateModelCapabilityTemplate(name, capability, createdBy string, config []byte) (model.ModelCapabilityTemplate, error) {
	db, err := DB()
	if err != nil {
		return model.ModelCapabilityTemplate{}, err
	}
	var count int64
	if err := db.Model(&model.ModelCapabilityTemplate{}).Count(&count).Error; err != nil {
		return model.ModelCapabilityTemplate{}, err
	}
	if count >= maxModelCapabilityTemplates {
		return model.ModelCapabilityTemplate{}, gorm.ErrInvalidData
	}
	now := time.Now()
	item := model.ModelCapabilityTemplate{
		ID:                   uuid.NewString(),
		Name:                 strings.TrimSpace(name),
		Capability:           strings.TrimSpace(capability),
		CapabilityConfigJSON: string(config),
		CreatedBy:            strings.TrimSpace(createdBy),
		CreatedAt:            now,
		UpdatedAt:            now,
	}
	if err := db.Create(&item).Error; err != nil {
		return model.ModelCapabilityTemplate{}, err
	}
	hydrateModelCapabilityTemplate(&item)
	return item, nil
}

func RenameModelCapabilityTemplate(id, name string) (model.ModelCapabilityTemplate, bool, error) {
	db, err := DB()
	if err != nil {
		return model.ModelCapabilityTemplate{}, false, err
	}
	id = strings.TrimSpace(id)
	result := db.Model(&model.ModelCapabilityTemplate{}).Where("id = ?", id).Updates(map[string]any{
		"name":       strings.TrimSpace(name),
		"updated_at": time.Now(),
	})
	if result.Error != nil {
		return model.ModelCapabilityTemplate{}, false, result.Error
	}
	if result.RowsAffected == 0 {
		return model.ModelCapabilityTemplate{}, false, nil
	}
	var item model.ModelCapabilityTemplate
	if err := db.Where("id = ?", id).First(&item).Error; err != nil {
		return model.ModelCapabilityTemplate{}, false, err
	}
	hydrateModelCapabilityTemplate(&item)
	return item, true, nil
}

func DeleteModelCapabilityTemplate(id string) (bool, error) {
	db, err := DB()
	if err != nil {
		return false, err
	}
	result := db.Where("id = ?", strings.TrimSpace(id)).Delete(&model.ModelCapabilityTemplate{})
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected > 0, nil
}
