package repository

import (
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"mfncanvas/internal/model"

	"gorm.io/gorm"
)

// ChannelModelListFilter 管理端列表筛选（channel_models 表字段）。
type ChannelModelListFilter struct {
	ChannelID  string
	Capability string
	Enabled    *bool
}

func ListAllChannelModels() ([]model.ChannelModel, error) {
	return ListChannelModels(ChannelModelListFilter{})
}

func ListChannelModels(filter ChannelModelListFilter) ([]model.ChannelModel, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	tx := db.Model(&model.ChannelModel{})
	if channelID := strings.TrimSpace(filter.ChannelID); channelID != "" {
		tx = tx.Where("channel_id = ?", channelID)
	}
	if capability := strings.ToLower(strings.TrimSpace(filter.Capability)); capability != "" {
		tx = tx.Where("LOWER(capability) = ?", capability)
	}
	if filter.Enabled != nil {
		tx = tx.Where("enabled = ?", *filter.Enabled)
	}
	var items []model.ChannelModel
	err = tx.Order("channel_id ASC, model_key ASC").Find(&items).Error
	return items, err
}

func ListChannelModelsByChannelID(channelID string) ([]model.ChannelModel, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var items []model.ChannelModel
	err = db.Where("channel_id = ?", strings.TrimSpace(channelID)).Order("model_key ASC").Find(&items).Error
	return items, err
}

func SoftDeleteChannelModelsNotIn(channelID string, keepKeys []string) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return softDeleteChannelModelsNotInTx(db, channelID, keepKeys)
}

func softDeleteChannelModelsNotInTx(tx *gorm.DB, channelID string, keepKeys []string) error {
	if tx == nil {
		return errors.New("database unavailable")
	}
	channelID = strings.TrimSpace(channelID)
	if channelID == "" {
		return nil
	}
	keep := make(map[string]struct{}, len(keepKeys))
	for _, key := range keepKeys {
		key = strings.TrimSpace(key)
		if key != "" {
			keep[key] = struct{}{}
		}
	}
	var items []model.ChannelModel
	if err := tx.Where("channel_id = ?", channelID).Find(&items).Error; err != nil {
		return err
	}
	for _, item := range items {
		if _, ok := keep[item.ModelKey]; ok {
			continue
		}
		if err := tx.Unscoped().Where("channel_model_id = ?", item.ID).Delete(&model.ChannelModelPriceTier{}).Error; err != nil {
			return err
		}
		if err := tx.Delete(&item).Error; err != nil {
			return err
		}
	}
	return nil
}

func ChannelPriceConfigured(channelID, modelKey string) (bool, error) {
	db, err := DB()
	if err != nil {
		return false, err
	}
	var cm model.ChannelModel
	err = db.Where("channel_id = ? AND model_key = ?", strings.TrimSpace(channelID), strings.TrimSpace(modelKey)).First(&cm).Error
	if err != nil {
		return false, nil
	}
	if cm.PriceConfigured {
		return true, nil
	}
	var count int64
	err = db.Model(&model.ChannelModelPriceTier{}).
		Where("channel_model_id = ? AND enabled = ? AND price_configured = ?", cm.ID, true, true).
		Count(&count).Error
	return count > 0, err
}

func GetChannelModelByID(id string) (model.ChannelModel, bool, error) {
	db, err := DB()
	if err != nil {
		return model.ChannelModel{}, false, err
	}
	var item model.ChannelModel
	err = db.Where("id = ?", strings.TrimSpace(id)).First(&item).Error
	if err != nil {
		return model.ChannelModel{}, false, nil
	}
	hydrateChannelModelCapability(&item)
	return item, true, nil
}

func hydrateChannelModelCapability(item *model.ChannelModel) {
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

func SetChannelModelEnabled(id string, enabled bool) (model.ChannelModel, bool, error) {
	db, err := DB()
	if err != nil {
		return model.ChannelModel{}, false, err
	}
	id = strings.TrimSpace(id)
	result := db.Model(&model.ChannelModel{}).Where("id = ?", id).Updates(map[string]any{
		"enabled":    enabled,
		"updated_at": time.Now(),
	})
	if result.Error != nil {
		return model.ChannelModel{}, false, result.Error
	}
	if result.RowsAffected == 0 {
		return model.ChannelModel{}, false, nil
	}
	return GetChannelModelByID(id)
}

func GetChannelModel(channelID, modelKey string) (model.ChannelModel, bool, error) {
	db, err := DB()
	if err != nil {
		return model.ChannelModel{}, false, err
	}
	var item model.ChannelModel
	err = db.Where("channel_id = ? AND model_key = ?", strings.TrimSpace(channelID), strings.TrimSpace(modelKey)).First(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.ChannelModel{}, false, nil
	}
	if err != nil {
		return model.ChannelModel{}, false, err
	}
	hydrateChannelModelCapability(&item)
	return item, true, nil
}

func UpsertChannelModel(item model.ChannelModel) error {
	db, err := DB()
	if err != nil {
		return err
	}
	var existing model.ChannelModel
	err = db.Unscoped().Where("channel_id = ? AND model_key = ?", strings.TrimSpace(item.ChannelID), strings.TrimSpace(item.ModelKey)).First(&existing).Error
	found := err == nil
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	now := time.Now()
	item.UpdatedAt = now
	if !found {
		if strings.TrimSpace(item.ID) == "" {
			item.ID = uuid.NewString()
		}
		item.CreatedAt = now
		return db.Create(&item).Error
	}
	item.ID = existing.ID
	item.CreatedAt = existing.CreatedAt
	updates := map[string]any{
		"provider_model_key": item.ProviderModelKey,
		"display_name":       item.DisplayName,
		"capability":         item.Capability,
		"protocol":           item.Protocol,
		"protocol_release":   item.ProtocolRelease,
		"enabled":            item.Enabled,
		"price_configured":   item.PriceConfigured,
		"price_currency":     item.PriceCurrency,
		"billing_mode":       item.BillingMode,
		"price_version":      item.PriceVersion,
		"capability_version": item.CapabilityVersion,
		"updated_at":         item.UpdatedAt,
		"deleted_at":         nil,
	}
	return db.Unscoped().Model(&model.ChannelModel{}).Where("id = ?", item.ID).Updates(updates).Error
}

func BatchUpdateChannelModelProtocol(modelID string, priceVersion, capabilityVersion int64, protocol, protocolRelease string, expectedUpdatedAt time.Time) (bool, error) {
	db, err := DB()
	if err != nil {
		return false, err
	}
	modelID = strings.TrimSpace(modelID)
	updates := map[string]any{
		"protocol":           strings.TrimSpace(protocol),
		"protocol_release":   strings.TrimSpace(protocolRelease),
		"price_version":      priceVersion,
		"capability_version": capabilityVersion,
		"updated_at":         time.Now(),
	}
	result := db.Model(&model.ChannelModel{}).
		Where("id = ? AND updated_at = ?", modelID, expectedUpdatedAt).
		Updates(updates)
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected > 0, nil
}

// RecordChannelProtocolSelection 记录渠道模型协议绑定（按 channel_id 作用域）。
func RecordChannelProtocolSelection(channelID, actorID string, item *model.ChannelModel) error {
	if item == nil {
		return nil
	}
	channelID = strings.TrimSpace(channelID)
	if channelID == "" || strings.TrimSpace(item.Protocol) == "" {
		return nil
	}
	db, err := DB()
	if err != nil {
		return err
	}
	key := strings.TrimSpace(item.ProviderModelKey)
	if key == "" {
		key = strings.TrimSpace(item.ModelKey)
	}
	return db.Create(&model.ChannelProtocolSelection{
		ChannelID:        channelID,
		ProviderModelKey: key,
		Capability:       strings.TrimSpace(item.Capability),
		Protocol:         strings.TrimSpace(item.Protocol),
		ChannelModelID:   item.ID,
		ActorID:          strings.TrimSpace(actorID),
		SelectedAt:       time.Now().UTC(),
	}).Error
}

func ChannelProtocolHistory(channelID, key, capability string) ([]string, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	channelID = strings.TrimSpace(channelID)
	key = strings.TrimSpace(key)
	capability = strings.TrimSpace(capability)
	var protocols []string
	err = db.Model(&model.ChannelModel{}).
		Where("channel_id = ? AND capability = ? AND protocol <> '' AND deleted_at IS NULL", channelID, capability).
		Where("provider_model_key = ? OR model_key = ?", key, key).
		Distinct("protocol").
		Order("protocol ASC").
		Pluck("protocol", &protocols).Error
	if err != nil {
		return nil, err
	}
	return protocols, nil
}

func LatestChannelProtocolSelection(channelID, key, capability string) (*model.ChannelProtocolSelection, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var row model.ChannelProtocolSelection
	err = db.Where("channel_id = ? AND provider_model_key = ? AND capability = ?", strings.TrimSpace(channelID), strings.TrimSpace(key), strings.TrimSpace(capability)).
		Order("id DESC").First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}
