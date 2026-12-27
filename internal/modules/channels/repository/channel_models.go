package repository

import (
	"errors"
	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsmodel "mfncanvas/internal/modules/channels/model"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// ChannelModelListFilter 管理端列表筛选（channel_models 表字段）。
type ChannelModelListFilter struct {
	ChannelID  string
	Capability string
	Enabled    *bool
}

func (store *Store) ListAllChannelModels() ([]channelsdto.ChannelModel, error) {
	return store.ListChannelModels(ChannelModelListFilter{})
}

func (store *Store) ListChannelModels(filter ChannelModelListFilter) ([]channelsdto.ChannelModel, error) {
	db := store.DB()
	var err error
	tx := db.Model(&channelsmodel.ChannelModel{})
	if channelID := strings.TrimSpace(filter.ChannelID); channelID != "" {
		tx = tx.Where("channel_id = ?", channelID)
	}
	if capability := strings.ToLower(strings.TrimSpace(filter.Capability)); capability != "" {
		tx = tx.Where("LOWER(capability) = ?", capability)
	}
	if filter.Enabled != nil {
		tx = tx.Where("enabled = ?", *filter.Enabled)
	}
	var rows []channelsmodel.ChannelModel
	err = tx.Order("channel_id ASC, model_key ASC").Limit(5000).Find(&rows).Error
	return toChannelModelDTOs(rows), err
}

func (store *Store) ListChannelModelsByChannelID(channelID string) ([]channelsdto.ChannelModel, error) {
	db := store.DB()
	var err error
	var rows []channelsmodel.ChannelModel
	err = db.Where("channel_id = ?", strings.TrimSpace(channelID)).Order("model_key ASC").Limit(2000).Find(&rows).Error
	return toChannelModelDTOs(rows), err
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
	var items []channelsmodel.ChannelModel
	if err := tx.Where("channel_id = ?", channelID).Limit(2000).Find(&items).Error; err != nil {
		return err
	}
	for _, item := range items {
		if _, ok := keep[item.ModelKey]; ok {
			continue
		}
		if err := tx.Where("channel_model_id = ?", item.ID).Delete(&channelsmodel.ChannelModelPriceTier{}).Error; err != nil {
			return err
		}
		if err := tx.Delete(&item).Error; err != nil {
			return err
		}
	}
	return nil
}

func (store *Store) ChannelPriceConfigured(channelID, modelKey string) (bool, error) {
	db := store.DB()
	var err error
	var cm channelsmodel.ChannelModel
	err = db.Where("channel_id = ? AND model_key = ?", strings.TrimSpace(channelID), strings.TrimSpace(modelKey)).First(&cm).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if cm.PriceConfigured {
		return true, nil
	}
	var count int64
	err = db.Model(&channelsmodel.ChannelModelPriceTier{}).
		Where("channel_model_id = ? AND enabled = ? AND price_configured = ?", cm.ID, true, true).
		Count(&count).Error
	return count > 0, err
}

// ListPriceConfiguredChannelModelIDs 批量查询拥有已启用且已配置售价档的渠道模型 ID 集合，消除列表 N+1。
func (store *Store) ListPriceConfiguredChannelModelIDs(modelIDs []string) (map[string]bool, error) {
	result := make(map[string]bool)
	if len(modelIDs) == 0 {
		return result, nil
	}
	var configuredIDs []string
	if err := store.DB().Model(&channelsmodel.ChannelModelPriceTier{}).
		Where("channel_model_id IN ? AND enabled = ? AND price_configured = ?", modelIDs, true, true).
		Distinct("channel_model_id").
		Pluck("channel_model_id", &configuredIDs).Error; err != nil {
		return nil, err
	}
	for _, id := range configuredIDs {
		result[id] = true
	}
	return result, nil
}

func (store *Store) GetChannelModelByID(id string) (channelsdto.ChannelModel, bool, error) {
	db := store.DB()
	var err error
	var row channelsmodel.ChannelModel
	err = db.Where("id = ?", strings.TrimSpace(id)).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return channelsdto.ChannelModel{}, false, nil
	}
	if err != nil {
		return channelsdto.ChannelModel{}, false, err
	}
	item := toChannelModelDTO(row)
	hydrateChannelModelCapability(&item)
	return item, true, nil
}

func hydrateChannelModelCapability(item *channelsdto.ChannelModel) {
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

func (store *Store) SetChannelModelEnabled(id string, enabled bool) (channelsdto.ChannelModel, bool, error) {
	db := store.DB()
	id = strings.TrimSpace(id)
	result := db.Model(&channelsmodel.ChannelModel{}).Where("id = ?", id).Updates(map[string]any{
		"enabled":    enabled,
		"updated_at": time.Now(),
	})
	if result.Error != nil {
		return channelsdto.ChannelModel{}, false, result.Error
	}
	if result.RowsAffected == 0 {
		return channelsdto.ChannelModel{}, false, nil
	}
	return store.GetChannelModelByID(id)
}

func (store *Store) GetChannelModel(channelID, modelKey string) (channelsdto.ChannelModel, bool, error) {
	db := store.DB()
	var err error
	var row channelsmodel.ChannelModel
	err = db.Where("channel_id = ? AND model_key = ?", strings.TrimSpace(channelID), strings.TrimSpace(modelKey)).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return channelsdto.ChannelModel{}, false, nil
	}
	if err != nil {
		return channelsdto.ChannelModel{}, false, err
	}
	item := toChannelModelDTO(row)
	hydrateChannelModelCapability(&item)
	return item, true, nil
}

func (store *Store) UpsertChannelModel(item channelsdto.ChannelModel) error {
	db := store.DB()
	var existing channelsmodel.ChannelModel
	var err error = gorm.ErrRecordNotFound
	if id := strings.TrimSpace(item.ID); id != "" {
		err = db.Where("id = ?", id).First(&existing).Error
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = db.Where("channel_id = ? AND model_key = ?", strings.TrimSpace(item.ChannelID), strings.TrimSpace(item.ModelKey)).First(&existing).Error
	}
	found := err == nil
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	now := time.Now()
	row := toChannelModelModel(item)
	row.UpdatedAt = now
	if !found {
		if strings.TrimSpace(row.ID) == "" {
			row.ID = uuid.NewString()
		} else {
			var historicalCount int64
			if countErr := db.Unscoped().Model(&channelsmodel.ChannelModel{}).Where("id = ?", strings.TrimSpace(row.ID)).Count(&historicalCount).Error; countErr != nil {
				return countErr
			}
			if historicalCount > 0 {
				row.ID = uuid.NewString()
			}
		}
		row.CreatedAt = now
		row.DeletedAt = gorm.DeletedAt{}
		return db.Create(&row).Error
	}
	row.ID = existing.ID
	row.CreatedAt = existing.CreatedAt
	updates := map[string]any{
		"provider_model_key": row.ProviderModelKey,
		"display_name":       row.DisplayName,
		"capability":         row.Capability,
		"protocol":           row.Protocol,
		"protocol_release":   row.ProtocolRelease,
		"enabled":            row.Enabled,
		"price_configured":   row.PriceConfigured,
		"price_currency":     row.PriceCurrency,
		"billing_mode":       row.BillingMode,
		"price_version":      row.PriceVersion,
		"capability_version": row.CapabilityVersion,
		"updated_at":         row.UpdatedAt,
	}
	return db.Model(&channelsmodel.ChannelModel{}).Where("id = ?", row.ID).Updates(updates).Error
}

func (store *Store) BatchUpdateChannelModelProtocol(modelID string, priceVersion, capabilityVersion int64, protocol, protocolRelease string, expectedUpdatedAt time.Time) (bool, error) {
	db := store.DB()
	modelID = strings.TrimSpace(modelID)
	updates := map[string]any{
		"protocol":           strings.TrimSpace(protocol),
		"protocol_release":   strings.TrimSpace(protocolRelease),
		"price_version":      priceVersion,
		"capability_version": capabilityVersion,
		"updated_at":         time.Now(),
	}
	result := db.Model(&channelsmodel.ChannelModel{}).
		Where("id = ? AND updated_at = ?", modelID, expectedUpdatedAt).
		Updates(updates)
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected > 0, nil
}

// RecordChannelProtocolSelection 记录渠道模型协议绑定（按 channel_id 作用域）。
func (store *Store) RecordChannelProtocolSelection(channelID, actorID string, item *channelsdto.ChannelModel) error {
	if item == nil {
		return nil
	}
	channelID = strings.TrimSpace(channelID)
	if channelID == "" || strings.TrimSpace(item.Protocol) == "" {
		return nil
	}
	db := store.DB()
	key := strings.TrimSpace(item.ProviderModelKey)
	if key == "" {
		key = strings.TrimSpace(item.ModelKey)
	}
	return db.Create(&channelsmodel.ChannelProtocolSelection{
		ChannelID:        channelID,
		ProviderModelKey: key,
		Capability:       strings.TrimSpace(item.Capability),
		Protocol:         strings.TrimSpace(item.Protocol),
		ChannelModelID:   item.ID,
		ActorID:          strings.TrimSpace(actorID),
		SelectedAt:       time.Now().UTC(),
	}).Error
}

func (store *Store) ChannelProtocolHistory(channelID, key, capability string) ([]string, error) {
	db := store.DB()
	var err error
	channelID = strings.TrimSpace(channelID)
	key = strings.TrimSpace(key)
	capability = strings.TrimSpace(capability)
	var protocols []string
	err = db.Model(&channelsmodel.ChannelModel{}).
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

func (store *Store) LatestChannelProtocolSelection(channelID, key, capability string) (*channelsmodel.ChannelProtocolSelection, error) {
	db := store.DB()
	var err error
	var row channelsmodel.ChannelProtocolSelection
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
