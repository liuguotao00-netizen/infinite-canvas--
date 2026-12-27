package repository

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	logsdto "mfncanvas/internal/modules/logs/dto"
	logsmodel "mfncanvas/internal/modules/logs/model"
	database "mfncanvas/internal/platform/database"
	"mfncanvas/internal/platform/kernel"
)

const apiCallLogResourceRefOwnerType = "api_call_log"

// BodySearchMaxWindow 是按报文内容检索允许的最大时间窗口。
const BodySearchMaxWindow = 7 * 24 * time.Hour

type APICallLogFilter struct {
	logsdto.AnalyticsFilter
	RecordType string
	Keyword    string
	// SearchBody 为 true 时关键字才检索 request_body/response_body（大文本 LIKE 全表扫描），且时间窗口不得超过 BodySearchMaxWindow。
	SearchBody bool
	Status     string
	IDs        []string
	Page       int
	Limit      int
	// UserDirectory / ChannelDirectory 由 users/channels 提供的只读投影，关键字检索时在同一 SQL 组合。
	UserDirectory    *gorm.DB
	ChannelDirectory *gorm.DB
}

func (store *Store) GetAPICallLog(id string) (*logsdto.ApiCallLog, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, nil
	}
	db := store.DB()
	var err error
	var row logsmodel.ApiCallLog
	err = db.Where("id = ?", id).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	item := logsdto.ApiCallLog(row)
	return &item, nil
}

// APICallLog 返回单条完整日志（含报文字段）。
func (store *Store) APICallLog(id string) (*logsdto.ApiCallLog, error) {
	return store.GetAPICallLog(id)
}

// TrimFailedAPICallLogsByUser 已移除：失败审计日志不再滚动删除，统一由时间清理策略保留。

func (store *Store) SaveAPICallLog(item logsdto.ApiCallLog) error {
	return store.saveAPICallLog(item, false)
}

// saveAPICallLog 是 API 日志唯一写入口：在 Go 写入前一次性计算 StorageBytes 避免 INSERT 后二次 UPDATE，
// 并在包含生成快照资源引用时于同事务维护 resource_references 结构化索引表。
func (store *Store) saveAPICallLog(item logsdto.ApiCallLog, save bool) error {
	db := store.DB()
	if item.CreatedAtEpoch == 0 {
		if item.CreatedAt.IsZero() {
			item.CreatedAtEpoch = time.Now().Unix()
		} else {
			item.CreatedAtEpoch = item.CreatedAt.Unix()
		}
	}
	item.StorageBytes = computeAPICallLogStorageBytes(item)
	row := logsmodel.ApiCallLog(item)
	resourceIDs := extractAPICallLogResourceIDs(row.GenerationContentJSON)
	if !save && len(resourceIDs) == 0 {
		return db.Create(&row).Error
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if save {
			if err := tx.Save(&row).Error; err != nil {
				return err
			}
		} else if err := tx.Create(&row).Error; err != nil {
			return err
		}
		return syncAPICallLogResourceReferencesTx(tx, row.ID, row.UserID, resourceIDs, row.CreatedAt)
	})
}

func extractAPICallLogResourceIDs(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var snapshot struct {
		References []struct {
			ResourceID string `json:"resourceId"`
		} `json:"references"`
	}
	if json.Unmarshal([]byte(raw), &snapshot) != nil || len(snapshot.References) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(snapshot.References))
	out := make([]string, 0, len(snapshot.References))
	for _, ref := range snapshot.References {
		id := strings.TrimSpace(ref.ResourceID)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

func syncAPICallLogResourceReferencesTx(tx *gorm.DB, logID, userID string, resourceIDs []string, createdAt time.Time) error {
	logID = strings.TrimSpace(logID)
	if logID == "" {
		return nil
	}
	if err := tx.Exec(`DELETE FROM resource_references WHERE owner_type = ? AND owner_id = ?`, apiCallLogResourceRefOwnerType, logID).Error; err != nil {
		return err
	}
	if len(resourceIDs) == 0 {
		return nil
	}
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	type refRow struct {
		ID         string    `gorm:"column:id"`
		ResourceID string    `gorm:"column:resource_id"`
		OwnerType  string    `gorm:"column:owner_type"`
		OwnerID    string    `gorm:"column:owner_id"`
		UserID     string    `gorm:"column:user_id"`
		CreatedAt  time.Time `gorm:"column:created_at"`
	}
	rows := make([]refRow, 0, len(resourceIDs))
	trimmedUser := strings.TrimSpace(userID)
	for _, resID := range resourceIDs {
		rows = append(rows, refRow{
			ID:         "rref_" + uuid.NewString(),
			ResourceID: resID,
			OwnerType:  apiCallLogResourceRefOwnerType,
			OwnerID:    logID,
			UserID:     trimmedUser,
			CreatedAt:  createdAt,
		})
	}
	return tx.Table("resource_references").Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "owner_type"}, {Name: "owner_id"}, {Name: "resource_id"}},
		DoNothing: true,
	}).Create(&rows).Error
}

func (store *Store) QueryAPICallLogs(filter APICallLogFilter) ([]logsdto.ApiCallLog, int64, error) {
	if filter.Page <= 0 {
		filter.Page = 1
	}
	if filter.Limit <= 0 || filter.Limit > 200 {
		filter.Limit = 50
	}
	var total int64
	listQuery, err := store.filteredAPICallLogQuery(filter)
	if err != nil {
		return nil, 0, err
	}
	if err := listQuery.Model(&logsmodel.ApiCallLog{}).Distinct("api_call_logs.id").Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []logsmodel.ApiCallLog
	dataQuery, err := store.filteredAPICallLogQuery(filter)
	if err != nil {
		return nil, 0, err
	}
	err = orderAPICallLogs(dataQuery, "desc").Omit("RequestBody", "ResponseBody", "GenerationContentJSON").Offset((filter.Page - 1) * filter.Limit).Limit(filter.Limit).Find(&rows).Error
	return apiCallLogsToDTO(rows), total, err
}

func (store *Store) ExportAPICallLogs(filter APICallLogFilter, limit int) ([]logsdto.ApiCallLog, error) {
	if limit <= 0 || limit > 10_000 {
		limit = 10_000
	}
	var (
		query *gorm.DB
		err   error
	)
	if len(filter.IDs) > 0 {
		db := store.DB()
		query = db.Model(&logsmodel.ApiCallLog{}).Where("api_call_logs.id IN ?", filter.IDs)
	} else {
		query, err = store.filteredAPICallLogQuery(filter)
		if err != nil {
			return nil, err
		}
	}
	var rows []logsmodel.ApiCallLog
	err = orderAPICallLogs(query, "desc").Omit("RequestBody", "ResponseBody", "GenerationContentJSON").Limit(limit).Find(&rows).Error
	return apiCallLogsToDTO(rows), err
}

func orderAPICallLogs(query *gorm.DB, direction string) *gorm.DB {
	if query == nil {
		return nil
	}
	return query.Order("api_call_logs.created_at " + direction + ", api_call_logs.id " + direction)
}

// escapeLikePattern 转义 LIKE 中的通配符与转义符，防止用户输入 %/_/\ 导致通配失真。
func escapeLikePattern(value string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(value)
}

func (store *Store) filteredAPICallLogQuery(filter APICallLogFilter) (*gorm.DB, error) {
	query, err := store.apiCallLogAnalyticsQuery(filter.AnalyticsFilter)
	if err != nil {
		return nil, err
	}
	switch filter.RecordType {
	case "download":
		query = query.Where("api_call_logs.request_kind = ?", logsdto.ApiCallRequestKindDownload)
	case "all":
	default:
		query = visibleAPICallLogQuery(query).Where("COALESCE(api_call_logs.request_kind, '') NOT IN ?", []string{"download", "upload", "offload", "register"})
	}
	if value := strings.TrimSpace(filter.Keyword); value != "" {
		if filter.UserDirectory == nil || filter.ChannelDirectory == nil {
			return nil, errors.New("日志检索目录投影未配置")
		}
		pattern := "%" + escapeLikePattern(strings.ToLower(value)) + "%"
		bodyClause := ""
		if filter.SearchBody {
			if filter.From.IsZero() || filter.To.IsZero() || filter.To.Sub(filter.From) > BodySearchMaxWindow {
				return nil, kernel.BadRequest("按报文内容检索时，时间范围不能超过 7 天")
			}
			bodyClause = ` OR lower(api_call_logs.request_body) LIKE ? ESCAPE '\' OR lower(api_call_logs.response_body) LIKE ? ESCAPE '\'`
		}
		args := []any{pattern, pattern, pattern, pattern, pattern, pattern, pattern, pattern, pattern, pattern, pattern, pattern, pattern, pattern}
		if filter.SearchBody {
			args = append(args, pattern, pattern)
		}
		query = query.
			Joins("LEFT JOIN (?) AS user_directory ON user_directory.id = api_call_logs.user_id", filter.UserDirectory).
			Joins("LEFT JOIN (?) AS channel_directory ON channel_directory.id = api_call_logs.channel_id", filter.ChannelDirectory).
			Where(
				`lower(api_call_logs.user_id) LIKE ? ESCAPE '\' OR lower(user_directory.username) LIKE ? ESCAPE '\' OR lower(COALESCE(user_directory.display_name, '')) LIKE ? ESCAPE '\' OR lower(api_call_logs.channel_id) LIKE ? ESCAPE '\' OR lower(channel_directory.name) LIKE ? ESCAPE '\' OR lower(api_call_logs.model) LIKE ? ESCAPE '\' OR lower(api_call_logs.path) LIKE ? ESCAPE '\' OR lower(api_call_logs.provider_request_id) LIKE ? ESCAPE '\' OR lower(api_call_logs.error_code) LIKE ? ESCAPE '\' OR lower(api_call_logs.error) LIKE ? ESCAPE '\' OR lower(api_call_logs.task_id) LIKE ? ESCAPE '\' OR lower(api_call_logs.status) LIKE ? ESCAPE '\' OR lower(api_call_logs.method) LIKE ? ESCAPE '\' OR lower(api_call_logs.request_kind) LIKE ? ESCAPE '\'`+bodyClause,
				args...,
			)
	}
	if filter.Status != "" {
		query = query.Where("api_call_logs.status = ?", filter.Status)
	}
	return query, nil
}

func (store *Store) BuildAPICallLogQuery(filter logsdto.AnalyticsFilter) (*gorm.DB, error) {
	db := store.DB()
	query := database.CreatedRange(db.Model(&logsmodel.ApiCallLog{}), "api_call_logs.created_at", filter.From, filter.To)
	if filter.UserID != "" {
		query = query.Where("api_call_logs.user_id = ?", filter.UserID)
	}
	if filter.Model != "" {
		query = query.Where("api_call_logs.model = ?", filter.Model)
	}
	if filter.ChannelID != "" {
		query = query.Where("api_call_logs.channel_id = ?", filter.ChannelID)
	}
	if filter.Capability != "" {
		query = query.Where("api_call_logs.capability = ?", filter.Capability)
	}
	return query, nil
}

func (store *Store) apiCallLogAnalyticsQuery(filter logsdto.AnalyticsFilter) (*gorm.DB, error) {
	return store.BuildAPICallLogQuery(filter)
}

func visibleAPICallLogQuery(query *gorm.DB) *gorm.DB {
	// 轮询属于一次生成调用的内部状态查询，管理端不单独展示。
	return query.Where("api_call_logs.request_kind <> ?", logsdto.ApiCallRequestKindPoll)
}

const apiCallLogDeleteBatchSize = 1000

// DeleteAPICallLogsBefore 按每批 1000 行循环清理过期 API 调用日志及关联 resource_references，
// 避免单条大 DELETE 长时间持锁并响应上下文取消。
func (store *Store) DeleteAPICallLogsBefore(cutoff time.Time) (int, error) {
	return store.DeleteAPICallLogsBeforeWithRelease(cutoff, nil)
}

// DeleteAPICallLogsBeforeWithRelease 按每批 1000 行清理过期 API 调用日志并删除对应的 api_call_log 引用；
// 当 onDereferenced 非空时，在每批删除事务提交后按 user_id 排序调用统一资源回收入口，
// 严格遵循跨模块锁序（配额锁在事务外、owner 锁在事务内最前），避免事务内反向等待配额锁。
func (store *Store) DeleteAPICallLogsBeforeWithRelease(
	cutoff time.Time,
	onDereferenced func(ctx context.Context, userID string, resourceIDs []string) error,
) (int, error) {
	db := store.DB()
	ctx := context.Background()
	if db.Statement != nil && db.Statement.Context != nil {
		ctx = db.Statement.Context
	}
	cutoffEpoch := cutoff.Unix()
	totalDeleted := 0
	for {
		if err := ctx.Err(); err != nil {
			return totalDeleted, err
		}
		var (
			deletedCount int
			derefByUser  map[string][]string
		)
		err := db.Transaction(func(tx *gorm.DB) error {
			count, byUser, batchErr := deleteAPICallLogBatchTx(tx, cutoff, cutoffEpoch)
			if batchErr != nil {
				return batchErr
			}
			deletedCount = count
			derefByUser = byUser
			return nil
		})
		if err != nil {
			return totalDeleted, err
		}
		totalDeleted += deletedCount
		if onDereferenced != nil && len(derefByUser) > 0 {
			userIDs := make([]string, 0, len(derefByUser))
			for uid := range derefByUser {
				userIDs = append(userIDs, uid)
			}
			sort.Strings(userIDs)
			for _, uid := range userIDs {
				if err := onDereferenced(ctx, uid, derefByUser[uid]); err != nil {
					return totalDeleted, err
				}
			}
		}
		if deletedCount < apiCallLogDeleteBatchSize {
			return totalDeleted, nil
		}
	}
}

func deleteAPICallLogBatchTx(tx *gorm.DB, cutoff time.Time, cutoffEpoch int64) (int, map[string][]string, error) {
	var deletedIDs []string
	if err := tx.Raw(
		`DELETE FROM api_call_logs
		WHERE ctid IN (
			SELECT ctid FROM api_call_logs
			WHERE created_at_epoch < ? OR (created_at_epoch = 0 AND created_at < ?)
			LIMIT ?
		)
		RETURNING id`,
		cutoffEpoch, cutoff, apiCallLogDeleteBatchSize,
	).Scan(&deletedIDs).Error; err != nil {
		return 0, nil, err
	}
	if len(deletedIDs) == 0 {
		return 0, nil, nil
	}
	type derefRow struct {
		ResourceID string `gorm:"column:resource_id"`
		UserID     string `gorm:"column:user_id"`
	}
	var dereferenced []derefRow
	if err := tx.Raw(
		`DELETE FROM resource_references WHERE owner_type = ? AND owner_id IN ? RETURNING resource_id, user_id`,
		apiCallLogResourceRefOwnerType, deletedIDs,
	).Scan(&dereferenced).Error; err != nil {
		return 0, nil, err
	}
	if len(dereferenced) == 0 {
		return len(deletedIDs), nil, nil
	}
	byUser := make(map[string][]string)
	seen := make(map[string]map[string]struct{})
	for _, row := range dereferenced {
		uid := strings.TrimSpace(row.UserID)
		rid := strings.TrimSpace(row.ResourceID)
		if uid == "" || rid == "" {
			continue
		}
		if seen[uid] == nil {
			seen[uid] = make(map[string]struct{})
		}
		if _, dup := seen[uid][rid]; dup {
			continue
		}
		seen[uid][rid] = struct{}{}
		byUser[uid] = append(byUser[uid], rid)
	}
	return len(deletedIDs), byUser, nil
}

func (store *Store) AsyncMediaAPICallRoot(call logsdto.ApiCallLog) (*logsdto.ApiCallLog, error) {
	db := store.DB()
	var row logsmodel.ApiCallLog
	query := db.Where("capability = ? AND request_kind = ? AND method <> ? AND user_id = ?", call.Capability, logsdto.ApiCallRequestKindCreate, "INTERNAL", call.UserID)
	if strings.TrimSpace(call.TaskID) != "" {
		query = query.Where("task_id = ?", call.TaskID)
	} else {
		query = query.Where("channel_id = ? AND provider_request_id = ?", call.ChannelID, call.ProviderRequestID)
	}
	if call.RouteRun > 0 {
		query = query.Where("route_run = ?", call.RouteRun)
	}
	if err := query.Order("created_at desc").First(&row).Error; err != nil {
		return nil, err
	}
	root := logsdto.ApiCallLog(row)
	return &root, nil
}

// UpdateAsyncMediaAPICallRoot 在事务内锁定根日志并只更新指定列，避免全行覆盖和并发丢更新。
func (store *Store) UpdateAsyncMediaAPICallRoot(rootID string, mutate func(root *logsdto.ApiCallLog) map[string]any) error {
	db := store.DB()
	return db.Transaction(func(tx *gorm.DB) error {
		var row logsmodel.ApiCallLog
		query := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", rootID).First(&row)
		if query.Error != nil {
			return query.Error
		}
		root := logsdto.ApiCallLog(row)
		updates := mutate(&root)
		if len(updates) == 0 {
			return nil
		}
		if err := tx.Model(&logsmodel.ApiCallLog{}).Where("id = ?", rootID).Updates(updates).Error; err != nil {
			return err
		}
		if rawGen, ok := updates["generation_content_json"].(string); ok {
			if err := syncAPICallLogResourceReferencesTx(tx, rootID, root.UserID, extractAPICallLogResourceIDs(rawGen), root.CreatedAt); err != nil {
				return err
			}
		}
		return recomputeAPICallLogStorageBytes(tx, rootID)
	})
}

func (store *Store) BillingOrderHasSuccessfulCreate(orderID string) (bool, error) {
	orderID = strings.TrimSpace(orderID)
	if orderID == "" {
		return false, nil
	}
	db := store.DB()
	var err error
	var count int64
	err = db.Model(&logsmodel.ApiCallLog{}).
		Where("billing_order_id = ? AND status = ? AND request_kind = ?", orderID, logsdto.ApiCallStatusSucceeded, logsdto.ApiCallRequestKindCreate).
		Count(&count).Error
	return count > 0, err
}

func (store *Store) HasVisibleFailedAPICallLogForAttempt(taskID, billingID string, routeRun int, startedAt *time.Time) (bool, error) {
	if strings.TrimSpace(taskID) == "" {
		return false, nil
	}
	db := store.DB()
	var err error
	var count int64
	query := db.Model(&logsmodel.ApiCallLog{}).
		Where("task_id = ? AND status = ? AND COALESCE(request_kind, '') NOT IN ?", taskID, logsdto.ApiCallStatusFailed, []string{"poll", "download", "upload", "offload", "register"})
	if billingID != "" {
		query = query.Where("(billing_order_id = ? OR COALESCE(billing_order_id, '') = '')", billingID)
	}
	if routeRun > 0 {
		query = query.Where("(route_run = ? OR route_run = 0)", routeRun)
	}
	if startedAt != nil && !startedAt.IsZero() {
		query = query.Where("created_at >= ?", startedAt.Add(-time.Second))
	}
	err = query.Count(&count).Error
	return count > 0, err
}

func apiCallLogsToDTO(rows []logsmodel.ApiCallLog) []logsdto.ApiCallLog {
	if rows == nil {
		return nil
	}
	out := make([]logsdto.ApiCallLog, len(rows))
	for i, row := range rows {
		out[i] = logsdto.ApiCallLog(row)
	}
	return out
}
