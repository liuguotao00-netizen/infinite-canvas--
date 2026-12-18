package repository

import (
	"strings"

	"mfncanvas/internal/model"

	"gorm.io/gorm"
)

// CreateResource 新建资源行。
func CreateResource(resource *model.Resource) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Create(resource).Error
}

// GetResourceByUploadKey 按用户+幂等键取资源（影策 UploadKey）。
func GetResourceByUploadKey(userID, uploadKey string) (model.Resource, error) {
	db, err := DB()
	if err != nil {
		return model.Resource{}, err
	}
	var resource model.Resource
	err = db.First(&resource, "user_id = ? AND upload_key = ?", userID, uploadKey).Error
	return resource, err
}

// DeleteResourceRow 硬删资源行（失败重传前清幂等键占用）。
func DeleteResourceRow(id string) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Delete(&model.Resource{}, "id = ?", id).Error
}

// SumResourceBytesByUser 按用户汇总就绪资源字节数（配额真相源）。
func SumResourceBytesByUser(userID string) (int64, error) {
	db, err := DB()
	if err != nil {
		return 0, err
	}
	var total int64
	query := db.Model(&model.Resource{}).Where("status = ?", model.ResourceStatusReady)
	if userID != "" {
		query = query.Where("user_id = ?", userID)
	}
	err = query.Select("COALESCE(SUM(size), 0)").Scan(&total).Error
	return total, err
}

// ListResourcesForUser 分页列出用户就绪资源（配额/库存仍只计 ready）。
func ListResourcesForUser(userID string, offset, limit int) ([]model.Resource, int64, error) {
	return ListResources(model.Query{UserID: userID, Status: string(model.ResourceStatusReady), Page: 1, PageSize: limit}, offset)
}

// ListResources 管理端分页列出资源。status 为空时包含全部状态；配额汇总仍只计 ready。
func ListResources(query model.Query, offsetOverride ...int) ([]model.Resource, int64, error) {
	query.Normalize()
	db, err := DB()
	if err != nil {
		return nil, 0, err
	}
	tx := db.Model(&model.Resource{})
	if status := strings.ToLower(strings.TrimSpace(query.Status)); status != "" {
		tx = tx.Where("status = ?", status)
	}
	if len(query.UserIDs) > 0 {
		tx = tx.Where("user_id IN ?", query.UserIDs)
	} else if query.UserID != "" {
		tx = tx.Where("user_id = ?", query.UserID)
	}
	if query.Keyword != "" {
		like := "%" + query.Keyword + "%"
		tx = tx.Where("object_key LIKE ? OR id LIKE ? OR mime_type LIKE ?", like, like, like)
	}
	if query.Type != "" {
		tx = tx.Where("kind = ?", query.Type)
	}
	if query.Provider != "" {
		tx = tx.Where("provider = ?", query.Provider)
	}
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	offset := query.Offset()
	if len(offsetOverride) > 0 {
		offset = offsetOverride[0]
	}
	var rows []model.Resource
	err = tx.Order("created_at DESC").Offset(offset).Limit(query.PageSize).Find(&rows).Error
	return rows, total, err
}

// resourceProviderSQL 把空 provider 与本地别名折叠成 local，便于物理字节去重。
const resourceProviderSQL = "CASE WHEN COALESCE(provider, '') IN ('', 'local', 'local-disk') THEN 'local' ELSE provider END"

// ResourceStorageSummary 全量逻辑占用，以及 ready 资源按对象身份去重后的物理占用。
type ResourceStorageSummary struct {
	ResourceCount int64 `json:"resourceCount" gorm:"column:resource_count"`
	ReadyCount    int64 `json:"readyCount" gorm:"column:ready_count"`
	LogicalBytes  int64 `json:"logicalBytes" gorm:"column:logical_bytes"`
	PhysicalBytes int64 `json:"physicalBytes" gorm:"column:physical_bytes"`
	LocalBytes    int64 `json:"localBytes" gorm:"column:local_bytes"`
	RemoteBytes   int64 `json:"remoteBytes" gorm:"column:remote_bytes"`
	ObjectCount   int64 `json:"objectCount" gorm:"column:object_count"`
	Bytes         int64 `json:"bytes" gorm:"column:bytes"`
}

// ResourceKindStat 按 kind 聚合。logicalBytes 含全部状态，physicalBytes 仅 ready 去重。
type ResourceKindStat struct {
	Kind          string `json:"kind" gorm:"column:kind"`
	Key           string `json:"key" gorm:"column:key"`
	Count         int64  `json:"count" gorm:"column:count"`
	LogicalBytes  int64  `json:"logicalBytes" gorm:"column:logical_bytes"`
	PhysicalBytes int64  `json:"physicalBytes" gorm:"column:physical_bytes"`
	Bytes         int64  `json:"bytes" gorm:"column:bytes"`
}

// ResourceProviderStat 按 provider 聚合。
type ResourceProviderStat struct {
	Provider      string `json:"provider" gorm:"column:provider"`
	Key           string `json:"key" gorm:"column:key"`
	Count         int64  `json:"count" gorm:"column:count"`
	LogicalBytes  int64  `json:"logicalBytes" gorm:"column:logical_bytes"`
	PhysicalBytes int64  `json:"physicalBytes" gorm:"column:physical_bytes"`
	Bytes         int64  `json:"bytes" gorm:"column:bytes"`
}

// ResourceStorageSummaryStats 返回管理端存储总览。
func ResourceStorageSummaryStats() (ResourceStorageSummary, error) {
	db, err := DB()
	if err != nil {
		return ResourceStorageSummary{}, err
	}
	var summary ResourceStorageSummary
	err = db.Model(&model.Resource{}).Select(`
		COUNT(*) AS resource_count,
		COALESCE(SUM(CASE WHEN status = 'ready' THEN 1 ELSE 0 END), 0) AS ready_count,
		COALESCE(SUM(size), 0) AS logical_bytes
	`).Scan(&summary).Error
	if err != nil {
		return summary, err
	}
	physical, err := resourcePhysicalBytes(db, "")
	if err != nil {
		return summary, err
	}
	local, err := resourcePhysicalBytes(db, resourceProviderSQL+" = 'local'")
	if err != nil {
		return summary, err
	}
	summary.PhysicalBytes = physical
	summary.LocalBytes = local
	summary.RemoteBytes = physical - local
	summary.ObjectCount = summary.ResourceCount
	summary.Bytes = summary.LogicalBytes
	return summary, nil
}

// ResourceKindStats 按 kind 聚合全部资源，并附带 ready 物理字节。
func ResourceKindStats() ([]ResourceKindStat, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var stats []ResourceKindStat
	err = db.Model(&model.Resource{}).
		Select("kind, kind AS key, COUNT(*) AS count, COALESCE(SUM(size), 0) AS logical_bytes, COALESCE(SUM(size), 0) AS bytes").
		Group("kind").
		Order("logical_bytes desc, kind asc").
		Scan(&stats).Error
	if err != nil {
		return nil, err
	}
	physical, err := resourcePhysicalStats(db, "kind")
	if err != nil {
		return nil, err
	}
	if stats == nil {
		stats = []ResourceKindStat{}
	}
	for index := range stats {
		if stats[index].Kind == "" {
			stats[index].Kind = "unknown"
			stats[index].Key = "unknown"
		}
		stats[index].PhysicalBytes = physical[stats[index].Kind]
		if stats[index].Kind == "unknown" {
			stats[index].PhysicalBytes += physical[""]
		}
	}
	return stats, nil
}

// ResourceProviderStats 按归一化 provider 聚合全部资源，并附带 ready 物理字节。
func ResourceProviderStats() ([]ResourceProviderStat, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var stats []ResourceProviderStat
	err = db.Model(&model.Resource{}).
		Select(resourceProviderSQL + " AS provider, " + resourceProviderSQL + " AS key, COUNT(*) AS count, COALESCE(SUM(size), 0) AS logical_bytes, COALESCE(SUM(size), 0) AS bytes").
		Group(resourceProviderSQL).
		Order("logical_bytes desc, provider asc").
		Scan(&stats).Error
	if err != nil {
		return nil, err
	}
	physical, err := resourcePhysicalStats(db, resourceProviderSQL)
	if err != nil {
		return nil, err
	}
	if stats == nil {
		stats = []ResourceProviderStat{}
	}
	for index := range stats {
		if stats[index].Provider == "" {
			stats[index].Provider = "local"
			stats[index].Key = "local"
		}
		stats[index].PhysicalBytes = physical[stats[index].Provider]
	}
	return stats, nil
}

func resourcePhysicalBytes(db *gorm.DB, where string) (int64, error) {
	inner := `
		SELECT MAX(size) AS size
		FROM resources
		WHERE status = ?`
	args := []any{model.ResourceStatusReady}
	if where != "" {
		inner += " AND " + where
	}
	inner += `
		GROUP BY ` + resourceProviderSQL + `, endpoint, bucket, object_key`
	var total struct {
		Bytes int64 `gorm:"column:bytes"`
	}
	err := db.Raw(`SELECT COALESCE(SUM(size), 0) AS bytes FROM (`+inner+`) AS physical_resources`, args...).Scan(&total).Error
	return total.Bytes, err
}

func resourcePhysicalStats(db *gorm.DB, dimensionSQL string) (map[string]int64, error) {
	query := `
		SELECT dimension, COALESCE(SUM(size), 0) AS bytes FROM (
			SELECT ` + dimensionSQL + ` AS dimension, MAX(size) AS size
			FROM resources
			WHERE status = ?
			GROUP BY ` + dimensionSQL + `, ` + resourceProviderSQL + `, endpoint, bucket, object_key
		) AS physical_resources
		GROUP BY dimension`
	var rows []struct {
		Dimension string `gorm:"column:dimension"`
		Bytes     int64  `gorm:"column:bytes"`
	}
	err := db.Raw(query, model.ResourceStatusReady).Scan(&rows).Error
	result := map[string]int64{}
	for _, row := range rows {
		result[row.Dimension] = row.Bytes
	}
	return result, err
}

// SaveResource 保存资源行。
func SaveResource(resource *model.Resource) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Save(resource).Error
}

// GetResource 按 ID 取资源。
func GetResource(id string) (model.Resource, error) {
	db, err := DB()
	if err != nil {
		return model.Resource{}, err
	}
	var resource model.Resource
	err = db.First(&resource, "id = ?", id).Error
	return resource, err
}

func ResourcesForUserIDs(userID string, ids []string) ([]model.Resource, error) {
	return ResourcesForUserIDsTx(nil, userID, ids)
}

func ResourcesForUserIDsTx(tx *gorm.DB, userID string, ids []string) ([]model.Resource, error) {
	cleaned := make([]string, 0, len(ids))
	seen := map[string]struct{}{}
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		cleaned = append(cleaned, id)
	}
	if len(cleaned) == 0 {
		return nil, nil
	}
	if tx == nil {
		db, err := DB()
		if err != nil {
			return nil, err
		}
		tx = db
	}
	var items []model.Resource
	err := tx.Where("user_id = ? AND id IN ?", userID, cleaned).Find(&items).Error
	return items, err
}

// GetResourceForUser 按用户取资源。
func GetResourceForUser(userID, id string) (model.Resource, error) {
	db, err := DB()
	if err != nil {
		return model.Resource{}, err
	}
	var resource model.Resource
	err = db.First(&resource, "id = ? AND user_id = ?", id, userID).Error
	return resource, err
}
