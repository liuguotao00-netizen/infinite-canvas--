package repository

import (
	channelsdto "mfncanvas/internal/modules/channels/dto"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

const maxModelCapabilityTemplates = 64

func hydrateModelCapabilityTemplate(item *channelsdto.ModelCapabilityTemplate) {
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

func (store *Store) ListModelCapabilityTemplates(capability string) ([]channelsdto.ModelCapabilityTemplate, error) {
	db := store.DB()
	q := db.Model(&channelsdto.ModelCapabilityTemplate{}).Order("updated_at DESC")
	if c := strings.TrimSpace(capability); c != "" {
		q = q.Where("capability = ?", c)
	}
	var items []channelsdto.ModelCapabilityTemplate
	if err := q.Limit(500).Find(&items).Error; err != nil {
		return nil, err
	}
	for i := range items {
		hydrateModelCapabilityTemplate(&items[i])
	}
	return items, nil
}

func (store *Store) CreateModelCapabilityTemplate(name, capability, createdBy string, config []byte) (channelsdto.ModelCapabilityTemplate, error) {
	db := store.DB()
	var count int64
	if err := db.Model(&channelsdto.ModelCapabilityTemplate{}).Count(&count).Error; err != nil {
		return channelsdto.ModelCapabilityTemplate{}, err
	}
	if count >= maxModelCapabilityTemplates {
		return channelsdto.ModelCapabilityTemplate{}, gorm.ErrInvalidData
	}
	now := time.Now()
	item := channelsdto.ModelCapabilityTemplate{
		ID:                   uuid.NewString(),
		Name:                 strings.TrimSpace(name),
		Capability:           strings.TrimSpace(capability),
		CapabilityConfigJSON: string(config),
		CreatedBy:            strings.TrimSpace(createdBy),
		CreatedAt:            now,
		UpdatedAt:            now,
	}
	if err := db.Create(&item).Error; err != nil {
		return channelsdto.ModelCapabilityTemplate{}, err
	}
	hydrateModelCapabilityTemplate(&item)
	return item, nil
}

func (store *Store) RenameModelCapabilityTemplate(id, name string) (channelsdto.ModelCapabilityTemplate, bool, error) {
	db := store.DB()
	id = strings.TrimSpace(id)
	result := db.Model(&channelsdto.ModelCapabilityTemplate{}).Where("id = ?", id).Updates(map[string]any{
		"name":       strings.TrimSpace(name),
		"updated_at": time.Now(),
	})
	if result.Error != nil {
		return channelsdto.ModelCapabilityTemplate{}, false, result.Error
	}
	if result.RowsAffected == 0 {
		return channelsdto.ModelCapabilityTemplate{}, false, nil
	}
	var item channelsdto.ModelCapabilityTemplate
	if err := db.Where("id = ?", id).First(&item).Error; err != nil {
		return channelsdto.ModelCapabilityTemplate{}, false, err
	}
	hydrateModelCapabilityTemplate(&item)
	return item, true, nil
}

func (store *Store) DeleteModelCapabilityTemplate(id string) (bool, error) {
	db := store.DB()
	result := db.Where("id = ?", strings.TrimSpace(id)).Delete(&channelsdto.ModelCapabilityTemplate{})
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected > 0, nil
}
