package repository

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"mfncanvas/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// LogicalModelGraph 一次前台模型的 revision、线路与渠道模型。
type LogicalModelGraph struct {
	Model         model.LogicalModel
	Revision      *model.LogicalModelRevision
	Routes        []model.LogicalModelRoute
	ChannelModels []model.ChannelModel
}

var (
	ErrLogicalModelInUse       = errors.New("该模型正在被使用，无法删除或停用")
	ErrLogicalModelUnavailable = errors.New("所选模型已停用或不可用，请重新选择")
)

func ListLogicalModels(includeDisabled bool) ([]model.LogicalModel, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var items []model.LogicalModel
	query := db.Where("archived_at IS NULL").Order("sort_order asc, created_at asc")
	if !includeDisabled {
		query = query.Where("enabled = ?", true)
	}
	return items, query.Find(&items).Error
}

func GetLogicalModel(id string) (*model.LogicalModel, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var item model.LogicalModel
	if err := db.First(&item, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &item, nil
}

func GetLogicalModelRevision(id string) (*model.LogicalModelRevision, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var item model.LogicalModelRevision
	if err := db.First(&item, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &item, nil
}

func ListLogicalModelRoutes(revisionID string, includeDisabled bool) ([]model.LogicalModelRoute, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var items []model.LogicalModelRoute
	query := db.Where("logical_model_revision_id = ?", revisionID).Order("priority desc, created_at asc")
	if !includeDisabled {
		query = query.Where("enabled = ? AND weight > ?", true, 0)
	}
	return items, query.Find(&items).Error
}

func ChannelModelsByIDs(ids []string) ([]model.ChannelModel, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var items []model.ChannelModel
	if len(ids) == 0 {
		return items, nil
	}
	if err := db.Where("id IN ?", uniqueStrings(ids)).Find(&items).Error; err != nil {
		return nil, err
	}
	for i := range items {
		if err := AttachChannelModelPriceTiers(&items[i]); err != nil {
			return nil, err
		}
	}
	return items, nil
}

func SystemChannelsByIDs(ids []string, includeDisabled bool) ([]model.ModelChannel, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var items []model.ModelChannel
	if len(ids) == 0 {
		return items, nil
	}
	query := db.Where("id IN ?", uniqueStrings(ids))
	if !includeDisabled {
		query = query.Where("enabled = ?", true)
	}
	return items, query.Find(&items).Error
}

func LoadLogicalModelGraph(id string, includeDisabled bool) (*LogicalModelGraph, error) {
	item, err := GetLogicalModel(id)
	if err != nil {
		return nil, err
	}
	if !includeDisabled && !item.Enabled {
		return nil, gorm.ErrRecordNotFound
	}
	graphs, err := LogicalModelGraphs([]model.LogicalModel{*item}, includeDisabled)
	if err != nil {
		return nil, err
	}
	return graphs[item.ID], nil
}

func LogicalModelGraphs(items []model.LogicalModel, includeDisabled bool) (map[string]*LogicalModelGraph, error) {
	graphs := make(map[string]*LogicalModelGraph, len(items))
	if len(items) == 0 {
		return graphs, nil
	}
	db, err := DB()
	if err != nil {
		return nil, err
	}

	revisionIDs := make([]string, 0, len(items))
	for _, item := range items {
		graphs[item.ID] = &LogicalModelGraph{Model: item}
		if item.ActiveRevisionID != "" {
			revisionIDs = append(revisionIDs, item.ActiveRevisionID)
		}
	}
	if len(revisionIDs) == 0 {
		return graphs, nil
	}

	var revisions []model.LogicalModelRevision
	if err := db.Where("id IN ?", uniqueStrings(revisionIDs)).Find(&revisions).Error; err != nil {
		return nil, err
	}
	revisionByID := make(map[string]model.LogicalModelRevision, len(revisions))
	for _, revision := range revisions {
		revisionByID[revision.ID] = revision
	}

	routeRevisionIDs := make([]string, 0, len(revisions))
	for _, item := range items {
		graph := graphs[item.ID]
		revision, ok := revisionByID[item.ActiveRevisionID]
		if !ok {
			continue
		}
		r := revision
		graph.Revision = &r
		routeRevisionIDs = append(routeRevisionIDs, revision.ID)
	}

	var routes []model.LogicalModelRoute
	if len(routeRevisionIDs) > 0 {
		query := db.Where("logical_model_revision_id IN ?", uniqueStrings(routeRevisionIDs)).Order("priority desc, created_at asc")
		if !includeDisabled {
			query = query.Where("enabled = ? AND weight > ?", true, 0)
		}
		if err := query.Find(&routes).Error; err != nil {
			return nil, err
		}
	}
	routesByRevision := make(map[string][]model.LogicalModelRoute, len(routeRevisionIDs))
	channelModelIDs := make([]string, 0, len(routes))
	for _, route := range routes {
		routesByRevision[route.LogicalModelRevisionID] = append(routesByRevision[route.LogicalModelRevisionID], route)
		channelModelIDs = append(channelModelIDs, route.ChannelModelID)
	}

	channelModels, err := ChannelModelsByIDs(uniqueStrings(channelModelIDs))
	if err != nil {
		return nil, err
	}
	channelModelByID := make(map[string]model.ChannelModel, len(channelModels))
	for _, channelModel := range channelModels {
		channelModelByID[channelModel.ID] = channelModel
	}

	for _, item := range items {
		graph := graphs[item.ID]
		if graph.Revision == nil {
			continue
		}
		graph.Routes = routesByRevision[graph.Revision.ID]
		graph.ChannelModels = make([]model.ChannelModel, 0, len(graph.Routes))
		seen := make(map[string]bool, len(graph.Routes))
		for _, route := range graph.Routes {
			if channelModel, channelOK := channelModelByID[route.ChannelModelID]; channelOK && !seen[channelModel.ID] {
				seen[channelModel.ID] = true
				graph.ChannelModels = append(graph.ChannelModels, channelModel)
			}
		}
	}
	return graphs, nil
}

func uniqueStrings(values []string) []string {
	result := make([]string, 0, len(values))
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		result = append(result, value)
	}
	return result
}

func SaveLogicalModelBundle(item *model.LogicalModel, revision *model.LogicalModelRevision, routes []model.LogicalModelRoute, creating bool) error {
	db, err := DB()
	if err != nil {
		return err
	}
	imagePricing, err := json.Marshal(item.ImagePricing)
	if err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if creating {
			if err := tx.Create(item).Error; err != nil {
				return err
			}
		} else {
			result := tx.Model(&model.LogicalModel{}).Where("id = ?", item.ID).Updates(map[string]any{
				"code":                           item.Code,
				"name":                           item.Name,
				"icon":                           item.Icon,
				"description":                    item.Description,
				"capability":                     item.Capability,
				"enabled":                        item.Enabled,
				"sort_order":                     item.SortOrder,
				"source_channel_model_id":        item.SourceChannelModelID,
				"price_policy":                   item.PricePolicy,
				"billing_mode":                   item.BillingMode,
				"unit_price_microcredits":        item.UnitPriceMicrocredits,
				"input_price_microcredits":       item.InputPriceMicrocredits,
				"output_price_microcredits":      item.OutputPriceMicrocredits,
				"cached_price_microcredits":      item.CachedPriceMicrocredits,
				"cache_write_price_microcredits": item.CacheWritePriceMicrocredits,
				"image_pricing":                  string(imagePricing),
				"updated_at":                     item.UpdatedAt,
			})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return gorm.ErrRecordNotFound
			}
		}

		result := tx.Model(&model.LogicalModel{}).
			Where("id = ?", item.ID).
			UpdateColumn("revision_sequence", gorm.Expr("revision_sequence + ?", 1))
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return gorm.ErrRecordNotFound
		}
		var sequence struct{ RevisionSequence int }
		if err := tx.Model(&model.LogicalModel{}).
			Select("revision_sequence").
			Where("id = ?", item.ID).
			Take(&sequence).Error; err != nil {
			return err
		}
		revision.Version = sequence.RevisionSequence
		if err := tx.Create(revision).Error; err != nil {
			return err
		}
		for index := range routes {
			routes[index].LogicalModelRevisionID = revision.ID
			if routes[index].ID == "" {
				routes[index].ID = uuid.NewString()
			}
			if err := tx.Create(&routes[index]).Error; err != nil {
				return err
			}
		}
		if err := tx.Model(&model.LogicalModel{}).Where("id = ?", item.ID).Updates(map[string]any{
			"active_revision_id": revision.ID,
			"updated_at":         item.UpdatedAt,
		}).Error; err != nil {
			return err
		}
		item.ActiveRevisionID = revision.ID
		item.RevisionSequence = revision.Version
		return nil
	})
}

func ArchiveLogicalModel(id string, actorUserID string, now time.Time) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var item model.LogicalModel
		query := tx.Where("id = ? AND archived_at IS NULL", id)
		if isPostgres(tx) {
			query = query.Clauses(clause.Locking{Strength: "UPDATE"})
		}
		if err := query.First(&item).Error; err != nil {
			return err
		}
		var activeTasks int64
		if err := tx.Model(&model.Task{}).
			Where("logical_model_id = ? AND status IN ?", id, []model.TaskStatus{model.TaskStatusQueued, model.TaskStatusRunning}).
			Count(&activeTasks).Error; err != nil {
			return err
		}
		if activeTasks > 0 {
			return ErrLogicalModelInUse
		}
		archived := tx.Model(&model.LogicalModel{}).
			Where("id = ? AND archived_at IS NULL", id).
			Updates(map[string]any{"enabled": false, "archived_at": now, "updated_at": now})
		if archived.Error != nil {
			return archived.Error
		}
		if archived.RowsAffected != 1 {
			return gorm.ErrRecordNotFound
		}
		if strings.TrimSpace(actorUserID) != "" {
			audit := &model.AdminAuditEvent{
				ID: uuid.NewString(), ActorUserID: actorUserID, Action: "logical_model.archive",
				TargetType: "logical_model", TargetID: item.ID, Summary: "归档前台模型",
			}
			if err := tx.Create(audit).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
