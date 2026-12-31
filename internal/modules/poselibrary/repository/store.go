// Package repository 提供 poselibrary 模块的纯数据库访问层，所有查询严格透传 WithContext(ctx)。
package repository

import (
	"context"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"mfncanvas/internal/modules/poselibrary/dto"
	"mfncanvas/internal/modules/poselibrary/model"
)

// Store 封装 pose_library_sources 与 pose_library_items 两张表的持久化读写。
type Store struct {
	db *gorm.DB
}

func NewStore(db *gorm.DB) *Store {
	return &Store{db: db}
}

// WithTx 返回绑定指定事务连接的 Store，确保事务内严格复用 tx。
func (s *Store) WithTx(tx *gorm.DB) *Store {
	return &Store{db: tx}
}

// WithContext 返回绑定指定上下文的 Store，作为本仓储统一的 SQL 上下文绑定入口。
func (s *Store) WithContext(ctx context.Context) *Store {
	if s == nil || s.db == nil || ctx == nil {
		return s
	}
	return &Store{db: s.db.WithContext(ctx)}
}

// Filter 封装姿势库列表与 Facet 统计的通用过滤条件。
type Filter struct {
	VisibleOnly bool
	Keyword     string
	SourceKey   string
	System      string
	Category    string
	Angle       string
	Status      string
}

// StatusCountRow 用于按 (status, enabled) 汇总统计。
type StatusCountRow struct {
	Status  string
	Enabled bool
	Count   int64
}

// SystemSummaryRow 用于按 (source_key, system_name) 聚合体系统计。
type SystemSummaryRow struct {
	SourceKey string
	System    string
	Total     int64
	Ready     int64
	Pending   int64
	Failed    int64
	Enabled   int64
}

func escapeLike(value string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(value)
}

func applyItemFilter(q *gorm.DB, f Filter) *gorm.DB {
	if f.VisibleOnly {
		q = q.Where("enabled = ? AND status = ?", true, dto.StatusReady)
	}
	if f.SourceKey != "" {
		q = q.Where("source_key = ?", f.SourceKey)
	}
	if f.System != "" {
		q = q.Where("system_name = ?", f.System)
	}
	if f.Category != "" {
		q = q.Where("category = ?", f.Category)
	}
	if f.Angle != "" {
		q = q.Where("angle = ?", f.Angle)
	}
	if f.Status != "" {
		q = q.Where("status = ?", f.Status)
	}
	if kw := strings.TrimSpace(f.Keyword); kw != "" {
		like := "%" + escapeLike(kw) + "%"
		q = q.Where(
			"(name ILIKE ? ESCAPE '\\' OR code ILIKE ? ESCAPE '\\' OR system_name ILIKE ? ESCAPE '\\' OR category ILIKE ? ESCAPE '\\' OR angle ILIKE ? ESCAPE '\\' OR keywords ILIKE ? ESCAPE '\\' OR item_key ILIKE ? ESCAPE '\\')",
			like, like, like, like, like, like, like,
		)
	}
	return q
}

// UpsertSource 幂等写入或更新姿势来源记录（按 source_key 冲突更新）。
func (s *Store) UpsertSource(ctx context.Context, src *model.PoseLibrarySource) error {
	return s.WithContext(ctx).db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "source_key"}},
		DoUpdates: clause.Assignments(map[string]any{
			"name":        src.Name,
			"attribution": src.Attribution,
			"homepage":    src.Homepage,
			"base_url":    src.BaseURL,
			"updated_at":  src.UpdatedAt,
		}),
	}).Create(src).Error
}

// ListSources 返回全部已登记的姿势来源。
func (s *Store) ListSources(ctx context.Context) ([]model.PoseLibrarySource, error) {
	var sources []model.PoseLibrarySource
	err := s.db.WithContext(ctx).Order("created_at ASC, source_key ASC").Find(&sources).Error
	return sources, err
}

// GetItem 按主键读取单条姿势记录。
func (s *Store) GetItem(ctx context.Context, id string) (*model.PoseLibraryItem, error) {
	var item model.PoseLibraryItem
	if err := s.db.WithContext(ctx).Where("id = ?", id).First(&item).Error; err != nil {
		return nil, err
	}
	return &item, nil
}

// ItemsBySourceAndKeys 批量按 (source_key, item_key) 读取已有条目以实现幂等导入。
func (s *Store) ItemsBySourceAndKeys(ctx context.Context, sourceKey string, itemKeys []string) (map[string]model.PoseLibraryItem, error) {
	result := make(map[string]model.PoseLibraryItem, len(itemKeys))
	if len(itemKeys) == 0 {
		return result, nil
	}
	const chunkSize = 500
	for start := 0; start < len(itemKeys); start += chunkSize {
		end := min(start+chunkSize, len(itemKeys))
		var rows []model.PoseLibraryItem
		if err := s.db.WithContext(ctx).
			Where("source_key = ? AND item_key IN ?", sourceKey, itemKeys[start:end]).
			Find(&rows).Error; err != nil {
			return nil, err
		}
		for _, row := range rows {
			result[row.ItemKey] = row
		}
	}
	return result, nil
}

// MaxSortOrder 返回当前表中最大的 sort_order，空表返回 0。
func (s *Store) MaxSortOrder(ctx context.Context) (int, error) {
	var maxVal int
	err := s.db.WithContext(ctx).
		Model(&model.PoseLibraryItem{}).
		Select("COALESCE(MAX(sort_order), 0)").
		Scan(&maxVal).Error
	return maxVal, err
}

// SaveImport 在单一事务内 upsert 来源并批量写入新增与更新条目；支持调用方传入 afterWriteTx 钩子在同事务内写审计。
func (s *Store) SaveImport(ctx context.Context, source *model.PoseLibrarySource, created []model.PoseLibraryItem, updated []model.PoseLibraryItem, afterWriteTx ...func(tx *gorm.DB) error) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txStore := s.WithTx(tx)
		if err := txStore.UpsertSource(ctx, source); err != nil {
			return err
		}
		if len(created) > 0 {
			if err := tx.WithContext(ctx).CreateInBatches(created, 200).Error; err != nil {
				return err
			}
		}
		for _, item := range updated {
			if err := tx.WithContext(ctx).
				Model(&model.PoseLibraryItem{}).
				Where("id = ?", item.ID).
				Updates(map[string]any{
					"group_key":        item.GroupKey,
					"code":             item.Code,
					"system_name":      item.SystemName,
					"category":         item.Category,
					"name":             item.Name,
					"angle":            item.Angle,
					"keywords":         item.Keywords,
					"sort_order":       item.SortOrder,
					"source_image_url": item.SourceImageURL,
					"source_thumb_url": item.SourceThumbURL,
					"status":           item.Status,
					"error_message":    item.ErrorMessage,
					"updated_at":       item.UpdatedAt,
				}).Error; err != nil {
				return err
			}
		}
		for _, fn := range afterWriteTx {
			if fn != nil {
				if err := fn(tx); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// CreateItem 写入单条自建姿势记录。
func (s *Store) CreateItem(ctx context.Context, item *model.PoseLibraryItem) error {
	return s.db.WithContext(ctx).Create(item).Error
}

// UpdateItemFields 按主键更新指定列并返回影响行数。
func (s *Store) UpdateItemFields(ctx context.Context, id string, fields map[string]any) (int64, error) {
	res := s.db.WithContext(ctx).Model(&model.PoseLibraryItem{}).Where("id = ?", id).Updates(fields)
	return res.RowsAffected, res.Error
}

// DeleteItemsByIDs 物理删除指定 ID 的姿势条目。
func (s *Store) DeleteItemsByIDs(ctx context.Context, ids []string) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	res := s.db.WithContext(ctx).Where("id IN ?", ids).Delete(&model.PoseLibraryItem{})
	return res.RowsAffected, res.Error
}

// ListItemsByFilter 返回匹配过滤条件的全部条目（用于批量操作提取待删对象键）。
func (s *Store) ListItemsByFilter(ctx context.Context, f Filter) ([]model.PoseLibraryItem, error) {
	var items []model.PoseLibraryItem
	q := applyItemFilter(s.db.WithContext(ctx).Model(&model.PoseLibraryItem{}), f)
	err := q.Order("sort_order ASC, id ASC").Find(&items).Error
	return items, err
}

// SetItemsEnabled 批量启用或停用条目。
func (s *Store) SetItemsEnabled(ctx context.Context, ids []string, enabled bool, now time.Time) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	res := s.db.WithContext(ctx).
		Model(&model.PoseLibraryItem{}).
		Where("id IN ?", ids).
		Updates(map[string]any{"enabled": enabled, "updated_at": now})
	return res.RowsAffected, res.Error
}

// RequeueItems 将指定条目中有外链原图地址的记录重置为 pending，自建条目不受影响。
func (s *Store) RequeueItems(ctx context.Context, ids []string, now time.Time) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	res := s.db.WithContext(ctx).
		Model(&model.PoseLibraryItem{}).
		Where("id IN ? AND source_image_url <> ''", ids).
		Updates(map[string]any{"status": dto.StatusPending, "error_message": "", "updated_at": now})
	return res.RowsAffected, res.Error
}

// RequeueFailedItems 将全部同步失败且有远端原图地址的条目放回 pending 队列。
func (s *Store) RequeueFailedItems(ctx context.Context, now time.Time) (int64, error) {
	res := s.db.WithContext(ctx).
		Model(&model.PoseLibraryItem{}).
		Where("status = ? AND source_image_url <> ''", dto.StatusFailed).
		Updates(map[string]any{"status": dto.StatusPending, "error_message": "", "updated_at": now})
	return res.RowsAffected, res.Error
}

// ListItemsForSync 按排序顺序领取待同步条目。
func (s *Store) ListItemsForSync(ctx context.Context, limit int) ([]model.PoseLibraryItem, error) {
	var items []model.PoseLibraryItem
	err := s.db.WithContext(ctx).
		Where("status = ? AND source_image_url <> ''", dto.StatusPending).
		Order("sort_order ASC, id ASC").
		Limit(limit).
		Find(&items).Error
	return items, err
}

// AdminListItems 分页查询管理端姿势条目。
func (s *Store) AdminListItems(ctx context.Context, f Filter, limit, offset int) ([]model.PoseLibraryItem, int64, error) {
	q := applyItemFilter(s.db.WithContext(ctx).Model(&model.PoseLibraryItem{}), f)
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var items []model.PoseLibraryItem
	err := q.Order("sort_order ASC, created_at DESC, id ASC").Limit(limit).Offset(offset).Find(&items).Error
	return items, total, err
}

// StatusCounts 按 (status, enabled) 汇总全库统计。
func (s *Store) StatusCounts(ctx context.Context) ([]StatusCountRow, error) {
	var rows []StatusCountRow
	err := s.db.WithContext(ctx).
		Model(&model.PoseLibraryItem{}).
		Select("status, enabled, COUNT(*) AS count").
		Group("status, enabled").
		Scan(&rows).Error
	return rows, err
}

// SystemSummaries 按 (source_key, system_name) 聚合管理端体系统计。
func (s *Store) SystemSummaries(ctx context.Context) ([]SystemSummaryRow, error) {
	var rows []SystemSummaryRow
	err := s.db.WithContext(ctx).
		Model(&model.PoseLibraryItem{}).
		Select(`
			source_key,
			system_name AS system,
			COUNT(*) AS total,
			SUM(CASE WHEN status = 'ready' THEN 1 ELSE 0 END) AS ready,
			SUM(CASE WHEN status = 'pending' THEN 1 ELSE 0 END) AS pending,
			SUM(CASE WHEN status = 'failed' THEN 1 ELSE 0 END) AS failed,
			SUM(CASE WHEN enabled THEN 1 ELSE 0 END) AS enabled
		`).
		Group("source_key, system_name").
		Order("source_key ASC, MIN(sort_order) ASC, system_name ASC").
		Scan(&rows).Error
	return rows, err
}

// CatalogGroupPage 按姿势组（group_key）分页查询可见姿势组与总组数。
func (s *Store) CatalogGroupPage(ctx context.Context, f Filter, limit, offset int) ([]string, int64, error) {
	base := applyItemFilter(s.db.WithContext(ctx).Model(&model.PoseLibraryItem{}), f)
	var total int64
	if err := base.Distinct("group_key").Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if total == 0 {
		return []string{}, 0, nil
	}
	type groupRow struct {
		GroupKey string
	}
	var rows []groupRow
	err := applyItemFilter(s.db.WithContext(ctx).Model(&model.PoseLibraryItem{}), f).
		Select("group_key").
		Group("group_key").
		Order("MIN(sort_order) ASC, group_key ASC").
		Limit(limit).
		Offset(offset).
		Scan(&rows).Error
	if err != nil {
		return nil, 0, err
	}
	keys := make([]string, 0, len(rows))
	for _, row := range rows {
		keys = append(keys, row.GroupKey)
	}
	return keys, total, nil
}

// VisibleItemsByGroups 查询指定姿势组下的全部可见条目。
func (s *Store) VisibleItemsByGroups(ctx context.Context, groupKeys []string) ([]model.PoseLibraryItem, error) {
	if len(groupKeys) == 0 {
		return []model.PoseLibraryItem{}, nil
	}
	var items []model.PoseLibraryItem
	err := s.db.WithContext(ctx).
		Where("enabled = ? AND status = ? AND group_key IN ?", true, dto.StatusReady, groupKeys).
		Order("sort_order ASC, id ASC").
		Find(&items).Error
	return items, err
}

// GroupFacets 统计指定维度的不重复姿势组计数（dimension 仅支持 system/category/angle）。
func (s *Store) GroupFacets(ctx context.Context, dimension string, f Filter) ([]dto.FacetCount, error) {
	column := ""
	switch dimension {
	case "system":
		column = "system_name"
	case "category":
		column = "category"
	case "angle":
		column = "angle"
	default:
		return []dto.FacetCount{}, nil
	}
	var rows []dto.FacetCount
	err := applyItemFilter(s.db.WithContext(ctx).Model(&model.PoseLibraryItem{}), f).
		Select(column + " AS name, COUNT(DISTINCT group_key) AS count").
		Where(column + " <> ''").
		Group(column).
		Order("MIN(sort_order) ASC, " + column + " ASC").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	if rows == nil {
		return []dto.FacetCount{}, nil
	}
	return rows, nil
}
