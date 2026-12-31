package repository

import (
	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsmodel "mfncanvas/internal/modules/channels/model"

	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// LogicalModelGraph 一次前台模型的 revision、线路与渠道模型。
type LogicalModelGraph struct {
	Model         channelsdto.LogicalModel
	Revision      *channelsdto.LogicalModelRevision
	Routes        []channelsdto.LogicalModelRoute
	ChannelModels []channelsdto.ChannelModel
}

var (
	ErrLogicalModelInUse       = errors.New("该模型正在被使用，无法删除或停用")
	ErrLogicalModelUnavailable = errors.New("所选模型已停用或不可用，请重新选择")
)

func (store *Store) ListLogicalModels(includeDisabled bool) ([]channelsdto.LogicalModel, error) {
	db := store.DB()
	var rows []channelsmodel.LogicalModel
	query := db.Where("archived_at IS NULL").Order("sort_order asc, created_at asc")
	if !includeDisabled {
		query = query.Where("enabled = ?", true)
	}
	err := query.Limit(1000).Find(&rows).Error
	return toLogicalModelDTOs(rows), err
}

func GetLogicalModelRevisionByID(store *gorm.DB, id string) (*channelsdto.LogicalModelRevision, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, nil
	}
	var row channelsmodel.LogicalModelRevision
	if err := store.First(&row, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	revision := channelsdto.LogicalModelRevision(row)
	return &revision, nil
}

func (store *Store) GetLogicalModel(id string) (*channelsdto.LogicalModel, error) {
	db := store.DB()
	var row channelsmodel.LogicalModel
	if err := db.First(&row, "id = ?", id).Error; err != nil {
		return nil, err
	}
	item := channelsdto.LogicalModel(row)
	return &item, nil
}

func (store *Store) ChannelModelsByIDs(ids []string) ([]channelsdto.ChannelModel, error) {
	db := store.DB()
	var rows []channelsmodel.ChannelModel
	if len(ids) == 0 {
		return nil, nil
	}
	// ids 来自界内路由查询结果。
	// 批量 ID 查询限制 1000 条，避免无界扫描。
	if err := db.Where("id IN ?", uniqueStrings(ids)).Limit(1000).Find(&rows).Error; err != nil {
		return nil, err
	}
	items := toChannelModelDTOs(rows)
	for i := range items {
		if err := store.AttachChannelModelPriceTiers(&items[i]); err != nil {
			return nil, err
		}
	}
	return items, nil
}

// SystemChannelsByIDs 批量读取系统渠道并附带未解密密钥池元数据（单次额外 SQL，零明文解密），
// 供管理端逻辑模型诊断准确识别“密钥已全部停用/自动停用的枯竭渠道”。
func (store *Store) SystemChannelsByIDs(ids []string, includeDisabled bool) ([]channelsdto.ModelChannel, error) {
	db := store.DB()
	var rows []channelsmodel.ModelChannel
	if len(ids) == 0 {
		return nil, nil
	}
	query := db.Where("id IN ?", uniqueStrings(ids))
	if !includeDisabled {
		query = query.Where("enabled = ?", true)
	}
	if err := query.Limit(1000).Find(&rows).Error; err != nil {
		return nil, err
	}
	items := toModelChannelDTOs(rows)
	if len(items) == 0 {
		return items, nil
	}
	foundIDs := make([]string, len(items))
	for i := range items {
		foundIDs[i] = items[i].ID
	}
	keysByChannel, err := store.ListChannelAPIKeysByChannelIDs(foundIDs, false)
	if err != nil {
		return nil, err
	}
	for i := range items {
		AttachChannelKeyMetaToDTO(&items[i], keysByChannel[items[i].ID])
	}
	return items, nil
}

func (store *Store) LoadLogicalModelGraph(id string, includeDisabled bool) (*LogicalModelGraph, error) {
	item, err := store.GetLogicalModel(id)
	if err != nil {
		return nil, err
	}
	if !includeDisabled && !item.Enabled {
		return nil, gorm.ErrRecordNotFound
	}
	graphs, err := store.LogicalModelGraphs([]channelsdto.LogicalModel{*item}, includeDisabled)
	if err != nil {
		return nil, err
	}
	return graphs[item.ID], nil
}

func (store *Store) LogicalModelGraphs(items []channelsdto.LogicalModel, includeDisabled bool) (map[string]*LogicalModelGraph, error) {
	graphs := make(map[string]*LogicalModelGraph, len(items))
	if len(items) == 0 {
		return graphs, nil
	}
	db := store.DB()
	var err error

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

	var revisions []channelsmodel.LogicalModelRevision
	// revisionIDs 来自界内逻辑模型集合。
	// 批量版本 ID 查询限制 1000 条。
	if err := db.Where("id IN ?", uniqueStrings(revisionIDs)).Limit(1000).Find(&revisions).Error; err != nil {
		return nil, err
	}
	revisionByID := make(map[string]channelsdto.LogicalModelRevision, len(revisions))
	for _, revision := range revisions {
		revisionByID[revision.ID] = channelsdto.LogicalModelRevision(revision)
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

	var routes []channelsmodel.LogicalModelRoute
	if len(routeRevisionIDs) > 0 {
		query := db.Where("logical_model_revision_id IN ?", uniqueStrings(routeRevisionIDs)).Order("priority desc, created_at asc")
		if !includeDisabled {
			query = query.Where("enabled = ? AND weight > ?", true, 0)
		}
		if err := query.Limit(2000).Find(&routes).Error; err != nil {
			return nil, err
		}
	}
	routesByRevision := make(map[string][]channelsdto.LogicalModelRoute, len(routeRevisionIDs))
	channelModelIDs := make([]string, 0, len(routes))
	for _, route := range routes {
		routesByRevision[route.LogicalModelRevisionID] = append(routesByRevision[route.LogicalModelRevisionID], channelsdto.LogicalModelRoute(route))
		channelModelIDs = append(channelModelIDs, route.ChannelModelID)
	}

	channelModels, err := store.ChannelModelsByIDs(uniqueStrings(channelModelIDs))
	if err != nil {
		return nil, err
	}
	channelModelByID := make(map[string]channelsdto.ChannelModel, len(channelModels))
	for _, channelModel := range channelModels {
		channelModelByID[channelModel.ID] = channelModel
	}

	for _, item := range items {
		graph := graphs[item.ID]
		if graph.Revision == nil {
			continue
		}
		graph.Routes = routesByRevision[graph.Revision.ID]
		graph.ChannelModels = make([]channelsdto.ChannelModel, 0, len(graph.Routes))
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

func (store *Store) SaveLogicalModelBundle(item *channelsdto.LogicalModel, revision *channelsdto.LogicalModelRevision, routes []channelsdto.LogicalModelRoute, creating bool) error {
	db := store.DB()
	var err error
	imagePricing, err := json.Marshal(item.ImagePricing)
	if err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if creating {
			row := channelsmodel.LogicalModel(*item)
			if err := tx.Create(&row).Error; err != nil {
				return err
			}
		} else {
			result := tx.Model(&channelsmodel.LogicalModel{}).Where("id = ?", item.ID).Updates(map[string]any{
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
				"reference_video_billing":        item.ReferenceVideoBilling,
				"reference_video_unit_price_microcredits":         item.ReferenceVideoUnitPriceMicrocredits,
				"reference_video_output_token_price_microcredits": item.ReferenceVideoOutputTokenPriceMicrocredits,
				"image_pricing": string(imagePricing),
				"updated_at":    item.UpdatedAt,
			})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return gorm.ErrRecordNotFound
			}
		}

		result := tx.Model(&channelsmodel.LogicalModel{}).
			Where("id = ?", item.ID).
			UpdateColumn("revision_sequence", gorm.Expr("revision_sequence + ?", 1))
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return gorm.ErrRecordNotFound
		}
		var sequence struct{ RevisionSequence int }
		if err := tx.Model(&channelsmodel.LogicalModel{}).
			Select("revision_sequence").
			Where("id = ?", item.ID).
			Take(&sequence).Error; err != nil {
			return err
		}
		revision.Version = sequence.RevisionSequence
		revRow := channelsmodel.LogicalModelRevision(*revision)
		if err := tx.Create(&revRow).Error; err != nil {
			return err
		}
		for index := range routes {
			routes[index].LogicalModelRevisionID = revision.ID
			if routes[index].ID == "" {
				routes[index].ID = uuid.NewString()
			}
			routeRow := channelsmodel.LogicalModelRoute(routes[index])
			if err := tx.Create(&routeRow).Error; err != nil {
				return err
			}
		}
		if err := tx.Model(&channelsmodel.LogicalModel{}).Where("id = ?", item.ID).Updates(map[string]any{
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

func (store *Store) ArchiveLogicalModel(usage func(*gorm.DB, string) (int64, error), id string, actorUserID string, now time.Time) error {
	_ = actorUserID
	db := store.DB()
	return db.Transaction(func(tx *gorm.DB) error {
		var item channelsmodel.LogicalModel
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND archived_at IS NULL", id).First(&item).Error; err != nil {
			return err
		}
		activeTasks, err := usage(tx, id)
		if err != nil {
			return err
		}
		if activeTasks > 0 {
			return ErrLogicalModelInUse
		}
		archived := tx.Model(&channelsmodel.LogicalModel{}).
			Where("id = ? AND archived_at IS NULL", id).
			Updates(map[string]any{"enabled": false, "archived_at": now, "updated_at": now})
		if archived.Error != nil {
			return archived.Error
		}
		if archived.RowsAffected != 1 {
			return gorm.ErrRecordNotFound
		}
		return nil
	})
}
