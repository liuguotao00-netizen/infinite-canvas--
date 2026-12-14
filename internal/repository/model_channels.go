package repository

import (
	"errors"
	"strings"
	"time"

	"mfncanvas/internal/model"

	"gorm.io/gorm"
)

// ListModelChannels 返回全部系统渠道（含停用，不含软删）。
func ListModelChannels() ([]model.ModelChannel, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var items []model.ModelChannel
	if err := db.Order("sort_order ASC, created_at ASC").Find(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

// ListEnabledModelChannels 返回启用中的系统渠道。
func ListEnabledModelChannels() ([]model.ModelChannel, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var items []model.ModelChannel
	if err := db.Where("enabled = ?", true).Order("sort_order ASC, created_at ASC").Find(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

// GetModelChannel 按 ID 取渠道（不含软删）。
func GetModelChannel(id string) (model.ModelChannel, bool, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return model.ModelChannel{}, false, nil
	}
	db, err := DB()
	if err != nil {
		return model.ModelChannel{}, false, err
	}
	var item model.ModelChannel
	if err := db.Where("id = ?", id).First(&item).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return model.ModelChannel{}, false, nil
		}
		return model.ModelChannel{}, false, err
	}
	return item, true, nil
}

// CountModelChannels 渠道行数。
func CountModelChannels() (int64, error) {
	db, err := DB()
	if err != nil {
		return 0, err
	}
	var n int64
	if err := db.Model(&model.ModelChannel{}).Count(&n).Error; err != nil {
		return 0, err
	}
	return n, nil
}

// ReplaceModelChannels 全量替换系统渠道（硬切管理端保存语义）。
func ReplaceModelChannels(channels []model.ModelChannel) error {
	db, err := DB()
	if err != nil {
		return err
	}
	now := time.Now()
	return db.Transaction(func(tx *gorm.DB) error {
		var previousIDs []string
		if err := tx.Model(&model.ModelChannel{}).Pluck("id", &previousIDs).Error; err != nil {
			return err
		}
		keepIDs := make(map[string]struct{}, len(channels))
		for i := range channels {
			if id := strings.TrimSpace(channels[i].ID); id != "" {
				keepIDs[id] = struct{}{}
			}
		}
		if err := tx.Unscoped().Where("1 = 1").Delete(&model.ModelChannel{}).Error; err != nil {
			return err
		}
		for _, id := range previousIDs {
			id = strings.TrimSpace(id)
			if id == "" {
				continue
			}
			if _, kept := keepIDs[id]; kept {
				continue
			}
			if err := softDeleteChannelModelsNotInTx(tx, id, nil); err != nil {
				return err
			}
			if err := tx.Where("channel_id = ?", id).Delete(&model.ChannelCatalogSnapshot{}).Error; err != nil {
				return err
			}
		}
		for i := range channels {
			ch := channels[i]
			if strings.TrimSpace(ch.ID) == "" {
				continue
			}
			if ch.Models == nil {
				ch.Models = []string{}
			}
			ch.SortOrder = i
			ch.UpdatedAt = now
			if ch.CreatedAt.IsZero() {
				ch.CreatedAt = now
			}
			ch.DeletedAt = gorm.DeletedAt{}
			if err := tx.Create(&ch).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// UpsertModelChannel 单条写入。
func UpsertModelChannel(channel model.ModelChannel) error {
	db, err := DB()
	if err != nil {
		return err
	}
	now := time.Now()
	channel.UpdatedAt = now
	if channel.CreatedAt.IsZero() {
		channel.CreatedAt = now
	}
	if channel.Models == nil {
		channel.Models = []string{}
	}
	return db.Save(&channel).Error
}

// DeleteModelChannel 软删渠道。
func DeleteModelChannel(id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil
	}
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("id = ?", id).Delete(&model.ModelChannel{}).Error; err != nil {
			return err
		}
		if err := softDeleteChannelModelsNotInTx(tx, id, nil); err != nil {
			return err
		}
		return tx.Where("channel_id = ?", id).Delete(&model.ChannelCatalogSnapshot{}).Error
	})
}

