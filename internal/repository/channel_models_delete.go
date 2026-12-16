package repository

import (
	"errors"
	"strings"
	"time"

	"mfncanvas/internal/model"

	"gorm.io/gorm"
)

var ErrChannelModelInUse = errors.New("channel model in use")

const maxAdminChannelModelBatchDeleteCount = 100

// NormalizeAdminChannelModelDeleteIDs deduplicates delete targets for admin bulk delete.
func NormalizeAdminChannelModelDeleteIDs(values []string) ([]string, error) {
	result := make([]string, 0, len(values))
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		id := strings.TrimSpace(value)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		result = append(result, id)
	}
	if len(result) == 0 {
		return nil, errors.New("empty selection")
	}
	if len(result) > maxAdminChannelModelBatchDeleteCount {
		return nil, errors.New("too many ids")
	}
	return result, nil
}

// DeleteChannelModels removes channel models when they are not referenced by routes or active tasks.
func DeleteChannelModels(channelID string, ids []string, now time.Time) (int64, error) {
	ids = uniqueStrings(ids)
	if len(ids) == 0 {
		return 0, gorm.ErrRecordNotFound
	}
	channelID = strings.TrimSpace(channelID)
	db, err := DB()
	if err != nil {
		return 0, err
	}
	var deleted int64
	err = db.Transaction(func(tx *gorm.DB) error {
		var existing int64
		if err := tx.Model(&model.ChannelModel{}).
			Where("channel_id = ? AND id IN ?", channelID, ids).
			Count(&existing).Error; err != nil {
			return err
		}
		if existing != int64(len(ids)) {
			return gorm.ErrRecordNotFound
		}
		var routeRefs int64
		if err := tx.Table("logical_model_routes AS route").
			Joins("JOIN logical_models AS logical_model ON logical_model.active_revision_id = route.logical_model_revision_id").
			Where("route.channel_model_id IN ?", ids).
			Count(&routeRefs).Error; err != nil {
			return err
		}
		if routeRefs > 0 {
			return ErrChannelModelInUse
		}
		var taskRefs int64
		if err := tx.Model(&model.Task{}).
			Where("channel_model_id IN ? AND status IN ?", ids, []model.TaskStatus{model.TaskStatusQueued, model.TaskStatusRunning}).
			Count(&taskRefs).Error; err != nil {
			return err
		}
		if taskRefs > 0 {
			return ErrChannelModelInUse
		}
		if err := tx.Unscoped().Where("channel_model_id IN ?", ids).Delete(&model.ChannelModelPriceTier{}).Error; err != nil {
			return err
		}
		result := tx.Where("id IN ? AND channel_id = ?", ids, channelID).Delete(&model.ChannelModel{})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != int64(len(ids)) {
			return gorm.ErrRecordNotFound
		}
		deleted = result.RowsAffected
		return nil
	})
	return deleted, err
}