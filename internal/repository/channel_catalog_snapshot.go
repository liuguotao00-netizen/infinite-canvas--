package repository

import (
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"mfncanvas/internal/model"

	"gorm.io/gorm"
)

func GetChannelCatalogSnapshot(channelID string) (*model.ChannelCatalogSnapshot, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var row model.ChannelCatalogSnapshot
	err = db.Where("channel_id = ?", strings.TrimSpace(channelID)).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func SaveChannelCatalogSnapshot(row *model.ChannelCatalogSnapshot) error {
	if row == nil || strings.TrimSpace(row.ChannelID) == "" {
		return errors.New("channel catalog snapshot requires channel id")
	}
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Save(row).Error
}

func UpdateModelChannelRetiredModels(channelID, retiredModelsJSON string) error {
	db, err := DB()
	if err != nil {
		return err
	}
	result := db.Model(&model.ModelChannel{}).Where("id = ?", strings.TrimSpace(channelID)).Updates(map[string]any{
		"retired_models_json": retiredModelsJSON,
		"updated_at":          time.Now(),
	})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// CreateMissingChannelModels 仅插入尚不存在的渠道模型行；已存在则跳过（不覆盖协议/价档）。
func CreateMissingChannelModels(items []model.ChannelModel) (int64, error) {
	if len(items) == 0 {
		return 0, nil
	}
	db, err := DB()
	if err != nil {
		return 0, err
	}
	var added int64
	err = db.Transaction(func(tx *gorm.DB) error {
		now := time.Now()
		for i := range items {
			item := items[i]
			channelID := strings.TrimSpace(item.ChannelID)
			modelKey := strings.TrimSpace(item.ModelKey)
			if channelID == "" || modelKey == "" {
				continue
			}
			var existing model.ChannelModel
			lookup := tx.Unscoped().Where("channel_id = ? AND model_key = ?", channelID, modelKey).First(&existing)
			if lookup.Error == nil {
				continue
			}
			if !errors.Is(lookup.Error, gorm.ErrRecordNotFound) {
				return lookup.Error
			}
			item.ChannelID = channelID
			item.ModelKey = modelKey
			if strings.TrimSpace(item.ID) == "" {
				item.ID = newChannelModelID()
			}
			if item.CreatedAt.IsZero() {
				item.CreatedAt = now
			}
			item.UpdatedAt = now
			item.DeletedAt = gorm.DeletedAt{}
			if err := tx.Create(&item).Error; err != nil {
				return err
			}
			added++
		}
		return nil
	})
	return added, err
}

func newChannelModelID() string {
	return uuid.NewString()
}
