package repository

import (
	channelsmodel "mfncanvas/internal/modules/channels/model"

	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrChannelModelInUse = errors.New("channel model in use")

// BlockingLogicalModel 描述阻塞渠道或渠道模型删除的活跃前台逻辑模型摘要。
type BlockingLogicalModel struct {
	ID   string `json:"id"`
	Code string `json:"code"`
	Name string `json:"name"`
}

// ChannelModelInUseError 携带阻塞删除的具体逻辑模型列表或在途任务数，便于上层返回 409 Conflict 详情。
type ChannelModelInUseError struct {
	BlockingLogicalModels []BlockingLogicalModel
	ActiveTaskCount       int64
}

func (e *ChannelModelInUseError) Error() string {
	return ErrChannelModelInUse.Error()
}

func (e *ChannelModelInUseError) Unwrap() error {
	return ErrChannelModelInUse
}

const maxAdminChannelModelBatchDeleteCount = 100

// checkChannelModelsInUseTx 在事务内统一校验渠道模型是否被活跃前台逻辑模型路由或在途任务占用，
// 两项阻塞信息一并采集返回，确保管理端一次即可看到完整的阻塞清单。
func checkChannelModelsInUseTx(tx *gorm.DB, ids []string, usage func(*gorm.DB, []string) (int64, error)) error {
	if len(ids) == 0 {
		return nil
	}
	var blocking []BlockingLogicalModel
	if err := tx.Table("logical_model_routes AS route").
		Select("DISTINCT logical_model.id, logical_model.code, logical_model.name").
		Joins("JOIN logical_models AS logical_model ON logical_model.active_revision_id = route.logical_model_revision_id").
		Where("route.channel_model_id IN ? AND logical_model.archived_at IS NULL", ids).
		Order("logical_model.code ASC").
		Scan(&blocking).Error; err != nil {
		return err
	}
	var taskRefs int64
	var err error
	if usage != nil {
		taskRefs, err = usage(tx, ids)
	} else {
		err = tx.Table("tasks").
			Where("channel_model_id IN ? AND status IN ?", ids, []string{"queued", "running"}).
			Count(&taskRefs).Error
	}
	if err != nil {
		return err
	}
	if len(blocking) > 0 || taskRefs > 0 {
		return &ChannelModelInUseError{
			BlockingLogicalModels: blocking,
			ActiveTaskCount:       taskRefs,
		}
	}
	return nil
}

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
func (store *Store) DeleteChannelModels(usage func(*gorm.DB, []string) (int64, error), channelID string, ids []string, now time.Time) (int64, error) {
	ids = uniqueStrings(ids)
	if len(ids) == 0 {
		return 0, gorm.ErrRecordNotFound
	}
	channelID = strings.TrimSpace(channelID)
	db := store.DB()
	var err error
	var deleted int64
	err = db.Transaction(func(tx *gorm.DB) error {
		var locked []channelsmodel.ChannelModel
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Select("id").
			Where("channel_id = ? AND id IN ?", channelID, ids).
			Find(&locked).Error; err != nil {
			return err
		}
		if len(locked) != len(ids) {
			return gorm.ErrRecordNotFound
		}
		if err := checkChannelModelsInUseTx(tx, ids, usage); err != nil {
			return err
		}
		if err := tx.Where("channel_model_id IN ?", ids).Delete(&channelsmodel.ChannelModelPriceTier{}).Error; err != nil {
			return err
		}
		result := tx.Where("id IN ? AND channel_id = ?", ids, channelID).Delete(&channelsmodel.ChannelModel{})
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
