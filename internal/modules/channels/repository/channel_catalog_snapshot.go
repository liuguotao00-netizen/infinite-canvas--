package repository

import (
	"errors"
	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsmodel "mfncanvas/internal/modules/channels/model"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (store *Store) GetChannelCatalogSnapshot(channelID string) (*channelsmodel.ChannelCatalogSnapshot, error) {
	db := store.DB()
	var err error
	var row channelsmodel.ChannelCatalogSnapshot
	err = db.Where("channel_id = ?", strings.TrimSpace(channelID)).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (store *Store) SaveChannelCatalogSnapshot(row *channelsmodel.ChannelCatalogSnapshot) error {
	if row == nil || strings.TrimSpace(row.ChannelID) == "" {
		return errors.New("channel catalog snapshot requires channel id")
	}
	db := store.DB()
	return db.Save(row).Error
}

// CreateMissingChannelModels 仅插入当前无活跃记录的渠道模型行；活跃行已存在则跳过（不覆盖协议/价档），已软删模型允许重新导入。
// 依赖部分唯一索引 idx_channel_model_key_active (channel_id, model_key) WHERE deleted_at IS NULL 批量 ON CONFLICT DO NOTHING 插入，消除事务内 2N 循环查询。
func (store *Store) CreateMissingChannelModels(items []channelsdto.ChannelModel) (int64, error) {
	if len(items) == 0 {
		return 0, nil
	}
	now := time.Now()
	type modelIdentity struct {
		channelID string
		modelKey  string
	}
	seen := make(map[modelIdentity]struct{}, len(items))
	rows := make([]channelsmodel.ChannelModel, 0, len(items))
	for i := range items {
		item := toChannelModelModel(items[i])
		channelID := strings.TrimSpace(item.ChannelID)
		modelKey := strings.TrimSpace(item.ModelKey)
		if channelID == "" || modelKey == "" {
			continue
		}
		key := modelIdentity{channelID: channelID, modelKey: modelKey}
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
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
		rows = append(rows, item)
	}
	if len(rows) == 0 {
		return 0, nil
	}
	db := store.DB()
	var added int64
	err := db.Transaction(func(tx *gorm.DB) error {
		const batchSize = 100
		for start := 0; start < len(rows); start += batchSize {
			end := start + batchSize
			if end > len(rows) {
				end = len(rows)
			}
			batch := rows[start:end]
			res := tx.Clauses(clause.OnConflict{
				Columns:     []clause.Column{{Name: "channel_id"}, {Name: "model_key"}},
				TargetWhere: clause.Where{Exprs: []clause.Expression{clause.Expr{SQL: "deleted_at IS NULL"}}},
				DoNothing:   true,
			}).Create(&batch)
			if res.Error != nil {
				return res.Error
			}
			added += res.RowsAffected
		}
		return nil
	})
	return added, err
}

func newChannelModelID() string {
	return uuid.NewString()
}
