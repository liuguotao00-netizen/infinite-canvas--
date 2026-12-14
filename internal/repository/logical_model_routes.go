package repository

import (
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"mfncanvas/internal/model"

	"gorm.io/gorm"
)

// LoadLogicalModelGraph 按 modelKey 加载启用中的逻辑模型供应图。
func LoadLogicalModelGraphByKey(modelKey string) (*model.LogicalModelGraph, error) {
	item, err := GetLogicalModelByKey(strings.TrimSpace(modelKey))
	if err != nil || item == nil || !item.Enabled {
		return nil, err
	}
	return loadLogicalModelGraph(item)
}

// LoadLogicalModelGraphByID 按 ID 加载供应图。
func LoadLogicalModelGraphByID(id string) (*model.LogicalModelGraph, error) {
	item, err := GetLogicalModelByID(strings.TrimSpace(id))
	if err != nil || item == nil {
		return nil, err
	}
	return loadLogicalModelGraph(item)
}

func loadLogicalModelGraph(item *model.LogicalModel) (*model.LogicalModelGraph, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	revisionID := strings.TrimSpace(item.ActiveRevisionID)
	if revisionID == "" {
		return &model.LogicalModelGraph{Model: *item, ChannelModels: map[string]model.ChannelModel{}}, nil
	}
	var revision model.LogicalModelRevision
	if err := db.Where("id = ?", revisionID).First(&revision).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return &model.LogicalModelGraph{Model: *item, ChannelModels: map[string]model.ChannelModel{}}, nil
		}
		return nil, err
	}
	var routes []model.LogicalModelRoute
	if err := db.Where("logical_model_revision_id = ?", revision.ID).
		Order("priority DESC, weight DESC, created_at ASC").
		Find(&routes).Error; err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(routes))
	for _, route := range routes {
		ids = append(ids, route.ChannelModelID)
	}
	channelModels := map[string]model.ChannelModel{}
	if len(ids) > 0 {
		rows, err := ChannelModelsByIDs(ids)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			channelModels[row.ID] = row
		}
	}
	return &model.LogicalModelGraph{
		Model:         *item,
		Revision:      revision,
		Routes:        routes,
		ChannelModels: channelModels,
	}, nil
}

// ChannelModelsByIDs 按主键批量取 channel_models。
func ChannelModelsByIDs(ids []string) ([]model.ChannelModel, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	clean := make([]string, 0, len(ids))
	seen := map[string]bool{}
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		clean = append(clean, id)
	}
	if len(clean) == 0 {
		return nil, nil
	}
	var rows []model.ChannelModel
	if err := db.Where("id IN ?", clean).Find(&rows).Error; err != nil {
		return nil, err
	}
	for i := range rows {
		hydrateChannelModelCapability(&rows[i])
	}
	return rows, nil
}

func deleteLogicalModelRoutesByChannelModelIDTx(tx *gorm.DB, channelModelID string) error {
	channelModelID = strings.TrimSpace(channelModelID)
	if channelModelID == "" || tx == nil {
		return nil
	}
	return tx.Where("channel_model_id = ?", channelModelID).Delete(&model.LogicalModelRoute{}).Error
}

// ListLogicalModelRoutes 列出某 revision 下的供应线路。
func ListLogicalModelRoutes(revisionID string) ([]model.LogicalModelRoute, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var routes []model.LogicalModelRoute
	err = db.Where("logical_model_revision_id = ?", strings.TrimSpace(revisionID)).
		Order("priority DESC, weight DESC, created_at ASC").Find(&routes).Error
	return routes, err
}

// ReplaceLogicalModelRoutes 为逻辑模型创建新 revision 并替换供应线路（影策 save 语义）。
// capabilitySpecJSON / defaultOptionsJSON 写入 revision；空 defaults 归一为 "{}"。
func ReplaceLogicalModelRoutes(logicalModelID string, routes []model.LogicalModelRoute, createdBy, capabilitySpecJSON, defaultOptionsJSON string) (*model.LogicalModel, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	logicalModelID = strings.TrimSpace(logicalModelID)
	if logicalModelID == "" {
		return nil, errors.New("缺少逻辑模型 ID")
	}
	if strings.TrimSpace(capabilitySpecJSON) == "" {
		return nil, errors.New("缺少前台能力合同")
	}
	if strings.TrimSpace(defaultOptionsJSON) == "" {
		defaultOptionsJSON = "{}"
	}
	now := time.Now()
	var item model.LogicalModel
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("id = ?", logicalModelID).First(&item).Error; err != nil {
			return err
		}
		item.RevisionSequence++
		revision := model.LogicalModelRevision{
			ID:                 "lrev-" + uuid.NewString(),
			LogicalModelID:     item.ID,
			Version:            item.RevisionSequence,
			CapabilitySpecJSON: capabilitySpecJSON,
			DefaultOptionsJSON: defaultOptionsJSON,
			CreatedBy:          strings.TrimSpace(createdBy),
			CreatedAt:          now,
		}
		if err := tx.Create(&revision).Error; err != nil {
			return err
		}
		seen := map[string]bool{}
		for i, route := range routes {
			cmID := strings.TrimSpace(route.ChannelModelID)
			if cmID == "" || seen[cmID] {
				continue
			}
			seen[cmID] = true
			weight := route.Weight
			if weight <= 0 {
				weight = 1
			}
			row := model.LogicalModelRoute{
				ID:                     "lroute-" + uuid.NewString(),
				LogicalModelRevisionID: revision.ID,
				ChannelModelID:         cmID,
				Enabled:                route.Enabled,
				Priority:               route.Priority,
				Weight:                 weight,
				CreatedAt:              now,
				UpdatedAt:              now,
			}
			if i == 0 && !route.Enabled && len(routes) == 1 {
				row.Enabled = true
			}
			if err := tx.Create(&row).Error; err != nil {
				return err
			}
		}
		item.ActiveRevisionID = revision.ID
		item.UpdatedAt = now.UTC().Format(time.RFC3339)
		return tx.Omit("PriceTiers", "Routes").Save(&item).Error
	})
	if err != nil {
		return nil, err
	}
	return GetLogicalModelByID(item.ID)
}

