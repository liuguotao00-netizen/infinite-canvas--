package repository

import (
	storagedto "mfncanvas/internal/modules/storage/dto"
	storagemodel "mfncanvas/internal/modules/storage/model"
	"mfncanvas/internal/platform/database"
	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/workspace"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// CreateResource 新建资源行。
func (store *Store) CreateResource(resource *storagedto.Resource) error {
	db := store.DB()
	row := storagemodel.Resource(*resource)
	return db.Create(&row).Error
}

// CreateResourceOnConflictDoNothingTx 在调用方事务内幂等插入资源行，返回是否成功插入新行。
func (store *Store) CreateResourceOnConflictDoNothingTx(tx *gorm.DB, resource *storagedto.Resource) (bool, error) {
	db, err := store.queryDB(tx)
	if err != nil {
		return false, err
	}
	row := storagemodel.Resource(*resource)
	result := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&row)
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected > 0, nil
}

// GetResourceByUploadKey 按用户+幂等键取资源。
func (store *Store) GetResourceByUploadKey(userID, uploadKey string) (storagedto.Resource, error) {
	db := store.DB()
	var err error
	var row storagemodel.Resource
	err = db.First(&row, "user_id = ? AND upload_key = ?", userID, uploadKey).Error
	return storagedto.Resource(row), err
}

// DeleteResourceRow 硬删资源行（失败重传前清幂等键占用）。
func (store *Store) DeleteResourceRow(id string) error {
	db := store.DB()
	return db.Delete(&storagemodel.Resource{}, "id = ?", id).Error
}

// ListStaleUnreadyResources 按 (updated_at, id) 稳定游标列出超过截止时间仍未就绪（pending/failed）的僵尸资源。
// 调用方必须把游标推进到本页最后一条之后，持续被引用/活跃上传占用的条目不会阻塞后续可清理条目。
func (store *Store) ListStaleUnreadyResources(cutoff, afterUpdatedAt time.Time, afterID string, limit int) ([]storagedto.Resource, error) {
	if limit <= 0 {
		limit = 64
	}
	query := store.DB().
		Where("status IN ? AND updated_at < ?", []storagedto.ResourceStatus{storagedto.ResourceStatusPending, storagedto.ResourceStatusFailed}, cutoff)
	if !afterUpdatedAt.IsZero() {
		query = query.Where("(updated_at > ? OR (updated_at = ? AND id > ?))", afterUpdatedAt, afterUpdatedAt, afterID)
	}
	var rows []storagemodel.Resource
	err := query.Order("updated_at ASC, id ASC").Limit(limit).Find(&rows).Error
	items := make([]storagedto.Resource, len(rows))
	for i := range rows {
		items[i] = storagedto.Resource(rows[i])
	}
	return items, err
}

// LockResourceOwnerTx 获取与素材/画布写入相同的账号级 owner 锁（事务级咨询锁），
// 用于串行化资源完成/回收与新增素材引用。
func LockResourceOwnerTx(tx *gorm.DB, ownerKey string) error {
	if tx == nil {
		return kernel.NewAppError(500, "缺失资源写事务")
	}
	ownerKey = strings.TrimSpace(ownerKey)
	if ownerKey == "" {
		return kernel.NewAppError(500, "资源归属键无效")
	}
	return database.AdvisoryXactLockKey(tx, workspace.CanvasOwnerAdvisoryLockKey(ownerKey))
}

// ClaimStaleUnreadyResourceWithJobs 以单事务条件更新认领一条僵尸未就绪资源：
// 只有仍处于 pending/failed、更新时间早于 cutoff 且不存在关联活跃上传预留时才标记 deleted，
// 同事务登记物理删除 outbox 并取消挂起的补传任务；条件不满足（如已推进为 ready）返回 false 且不产生副作用。
func (store *Store) ClaimStaleUnreadyResourceWithJobs(resourceID string, cutoff, now time.Time, jobs []storagemodel.ResourceDeletionJob) (bool, error) {
	claimed := false
	err := store.DB().Transaction(func(tx *gorm.DB) error {
		var claimErr error
		claimed, claimErr = store.ClaimStaleUnreadyResourceWithJobsTx(tx, resourceID, cutoff, now, jobs)
		return claimErr
	})
	return claimed, err
}

// ClaimStaleUnreadyResourceWithJobsTx 在调用方事务内（已持有 owner 锁并完成最终引用检查）认领僵尸资源并登记删除 outbox。
func (store *Store) ClaimStaleUnreadyResourceWithJobsTx(tx *gorm.DB, resourceID string, cutoff, now time.Time, jobs []storagemodel.ResourceDeletionJob) (bool, error) {
	resourceID = strings.TrimSpace(resourceID)
	if resourceID == "" {
		return false, nil
	}
	result := tx.Model(&storagemodel.Resource{}).
		Where("id = ? AND status IN ? AND updated_at < ?", resourceID,
			[]storagedto.ResourceStatus{storagedto.ResourceStatusPending, storagedto.ResourceStatusFailed}, cutoff).
		Where("NOT EXISTS (SELECT 1 FROM upload_reservations WHERE resource_id = ? AND status = ? AND consumed_at = '' AND expires_at > ?)",
			resourceID, storagedto.UploadReservationStatusActive, now.UTC().Format(time.RFC3339)).
		Updates(map[string]any{"status": storagedto.ResourceStatusDeleted, "updated_at": now})
	if result.Error != nil {
		return false, result.Error
	}
	if result.RowsAffected == 0 {
		return false, nil
	}
	if len(jobs) > 0 {
		if err := tx.Create(&jobs).Error; err != nil {
			return false, err
		}
	}
	if err := tx.Model(&storagemodel.ResourceOffloadJob{}).
		Where("resource_id = ? AND status IN ?", resourceID, []storagedto.ResourceOffloadStatus{
			storagedto.ResourceOffloadPending, storagedto.ResourceOffloadProcessing, storagedto.ResourceOffloadFailed,
		}).
		Updates(map[string]any{"status": storagedto.ResourceOffloadCancelled, "updated_at": now}).Error; err != nil {
		return false, err
	}
	return true, nil
}

// SumResourceBytesByUser 按用户汇总就绪资源字节数（配额真相源）。
func (store *Store) SumResourceBytesByUser(userID string) (int64, error) {
	db := store.DB()
	var err error
	var total int64
	query := db.Model(&storagemodel.Resource{}).Where("status = ?", storagedto.ResourceStatusReady)
	if userID != "" {
		query = query.Where("user_id = ?", userID)
	}
	err = query.Select("COALESCE(SUM(size), 0)").Scan(&total).Error
	return total, err
}

// ListResources 管理端分页列出资源。status 为空时包含全部状态；配额汇总仍只计 ready。
func (store *Store) ListResources(query kernel.Query, offsetOverride ...int) ([]storagedto.Resource, int64, error) {
	query.Normalize()
	db := store.DB()
	var err error
	tx := db.Model(&storagemodel.Resource{})
	if status := strings.ToLower(strings.TrimSpace(query.Status)); status != "" {
		tx = tx.Where("status = ?", status)
	} else {
		// 软删资源默认从管理列表隐藏。
		tx = tx.Where("status <> ?", storagedto.ResourceStatusDeleted)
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
	var rows []storagemodel.Resource
	err = tx.Order("created_at DESC").Offset(offset).Limit(query.PageSize).Find(&rows).Error
	items := make([]storagedto.Resource, len(rows))
	for i := range rows {
		items[i] = storagedto.Resource(rows[i])
	}
	return items, total, err
}

// resourceProviderSQL 把空 provider 折叠成 local，便于物理字节去重。
const resourceProviderSQL = "CASE WHEN COALESCE(provider, '') IN ('', 'local') THEN 'local' ELSE provider END"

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
func (store *Store) ResourceStorageSummaryStats() (ResourceStorageSummary, error) {
	db := store.DB()
	var err error
	var summary ResourceStorageSummary
	err = db.Model(&storagemodel.Resource{}).Select(`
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
func (store *Store) ResourceKindStats() ([]ResourceKindStat, error) {
	db := store.DB()
	var err error
	var stats []ResourceKindStat
	err = db.Model(&storagemodel.Resource{}).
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
func (store *Store) ResourceProviderStats() ([]ResourceProviderStat, error) {
	db := store.DB()
	var err error
	var stats []ResourceProviderStat
	err = db.Model(&storagemodel.Resource{}).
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
	args := []any{storagedto.ResourceStatusReady}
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
	err := db.Raw(query, storagedto.ResourceStatusReady).Scan(&rows).Error
	result := map[string]int64{}
	for _, row := range rows {
		result[row.Dimension] = row.Bytes
	}
	return result, err
}

// GetResource 按 ID 取资源。
func (store *Store) GetResource(id string) (storagedto.Resource, error) {
	db := store.DB()
	var err error
	var row storagemodel.Resource
	err = db.First(&row, "id = ? AND status <> ?", id, storagedto.ResourceStatusDeleted).Error
	return storagedto.Resource(row), err
}

// GetResourcesByIDs 按 ID 批次一次性读取未软删资源，供批量回收消除循环单条查询。
func (store *Store) GetResourcesByIDs(ids []string) (map[string]storagedto.Resource, error) {
	cleaned := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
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
	out := make(map[string]storagedto.Resource, len(cleaned))
	if len(cleaned) == 0 {
		return out, nil
	}
	var rows []storagemodel.Resource
	if err := store.DB().Where("id IN ? AND status <> ?", cleaned, storagedto.ResourceStatusDeleted).Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.ID] = storagedto.Resource(row)
	}
	return out, nil
}

func (store *Store) ResourcesForUserIDsTx(tx *gorm.DB, userID string, ids []string) ([]storagedto.Resource, error) {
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
		db := store.DB()
		tx = db
	}
	var rows []storagemodel.Resource
	// 批量资源 ID 查询限制 1000 条，配合上层批量接口上限。
	err := tx.Where("user_id = ? AND id IN ?", userID, cleaned).Limit(1000).Find(&rows).Error
	items := make([]storagedto.Resource, len(rows))
	for i := range rows {
		items[i] = storagedto.Resource(rows[i])
	}
	return items, err
}

// GetResourceForUpdateTx 在调用方事务内以 FOR UPDATE 行锁读取未软删资源，防止删除前 TOCTOU 竞态。
func (store *Store) GetResourceForUpdateTx(tx *gorm.DB, id string) (storagedto.Resource, error) {
	db, err := store.queryDB(tx)
	if err != nil {
		return storagedto.Resource{}, err
	}
	var row storagemodel.Resource
	err = db.Clauses(clause.Locking{Strength: "UPDATE"}).
		First(&row, "id = ? AND status <> ?", id, storagedto.ResourceStatusDeleted).Error
	return storagedto.Resource(row), err
}

// LockResourcesByIDsForUpdateTx 在调用方事务内按字典序 ID 批量加 FOR UPDATE 行锁读取未软删资源，
// 固定加锁顺序避免并发批量删除死锁，并保证与后续引用检查及软删在同一事务快照内完成。
func (store *Store) LockResourcesByIDsForUpdateTx(tx *gorm.DB, ids []string) (map[string]storagedto.Resource, error) {
	db, err := store.queryDB(tx)
	if err != nil {
		return nil, err
	}
	cleaned := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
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
	sort.Strings(cleaned)
	out := make(map[string]storagedto.Resource, len(cleaned))
	if len(cleaned) == 0 {
		return out, nil
	}
	var rows []storagemodel.Resource
	if err := db.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("id IN ? AND status <> ?", cleaned, storagedto.ResourceStatusDeleted).
		Order("id ASC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.ID] = storagedto.Resource(row)
	}
	return out, nil
}

// GetResourceForUser 按用户取资源。
func (store *Store) GetResourceForUser(userID, id string) (storagedto.Resource, error) {
	db := store.DB()
	var err error
	var row storagemodel.Resource
	err = db.First(&row, "id = ? AND user_id = ? AND status <> ?", id, userID, storagedto.ResourceStatusDeleted).Error
	return storagedto.Resource(row), err
}

// ListStaleOrphanReadyResources 按 (created_at, id) 稳定游标列出创建与更新均早于 cutoff、
// 状态为 ready 且在 storage 自有 resource_references 表中零引用的无主孤儿候选资源。
// 仅查询本模块表（resources + resource_references），绝不跨层 JOIN 其他业务表。
func (store *Store) ListStaleOrphanReadyResources(cutoff, afterCreatedAt time.Time, afterID string, limit int) ([]storagedto.Resource, error) {
	if limit <= 0 {
		limit = 64
	}
	query := store.DB().
		Where("status = ? AND created_at < ? AND updated_at < ?", storagedto.ResourceStatusReady, cutoff, cutoff).
		Where("NOT EXISTS (SELECT 1 FROM resource_references rr WHERE rr.resource_id = resources.id)")
	if !afterCreatedAt.IsZero() {
		query = query.Where("(created_at > ? OR (created_at = ? AND id > ?))", afterCreatedAt, afterCreatedAt, afterID)
	}
	var rows []storagemodel.Resource
	err := query.Order("created_at ASC, id ASC").Limit(limit).Find(&rows).Error
	items := make([]storagedto.Resource, len(rows))
	for i := range rows {
		items[i] = storagedto.Resource(rows[i])
	}
	return items, err
}
