package repository

import (
	logsdto "mfncanvas/internal/modules/logs/dto"
	database "mfncanvas/internal/platform/database"

	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type APICallLogFilter struct {
	logsdto.AnalyticsFilter
	RecordType string
	Keyword    string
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
	var item logsdto.ApiCallLog
	err = db.Where("id = ?", id).First(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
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

// saveAPICallLog 是 API 日志唯一写入口：统一补齐时间戳纪元并在同事务计算数据配额字节列。
func (store *Store) saveAPICallLog(item logsdto.ApiCallLog, save bool) error {
	db := store.DB()
	if item.CreatedAtEpoch == 0 {
		if item.CreatedAt.IsZero() {
			item.CreatedAtEpoch = time.Now().Unix()
		} else {
			item.CreatedAtEpoch = item.CreatedAt.Unix()
		}
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if save {
			if err := tx.Save(&item).Error; err != nil {
				return err
			}
		} else if err := tx.Create(&item).Error; err != nil {
			return err
		}
		return recomputeAPICallLogStorageBytes(tx, item.ID)
	})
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
	if err := listQuery.Model(&logsdto.ApiCallLog{}).Distinct("api_call_logs.id").Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var logs []logsdto.ApiCallLog
	dataQuery, err := store.filteredAPICallLogQuery(filter)
	if err != nil {
		return nil, 0, err
	}
	err = orderAPICallLogs(dataQuery, "desc").Omit("RequestBody", "ResponseBody", "GenerationContentJSON").Offset((filter.Page - 1) * filter.Limit).Limit(filter.Limit).Find(&logs).Error
	return logs, total, err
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
		query = db.Model(&logsdto.ApiCallLog{}).Where("api_call_logs.id IN ?", filter.IDs)
	} else {
		query, err = store.filteredAPICallLogQuery(filter)
		if err != nil {
			return nil, err
		}
	}
	var logs []logsdto.ApiCallLog
	err = orderAPICallLogs(query, "desc").Omit("RequestBody", "ResponseBody", "GenerationContentJSON").Limit(limit).Find(&logs).Error
	return logs, err
}

func orderAPICallLogs(query *gorm.DB, direction string) *gorm.DB {
	if query == nil {
		return nil
	}
	if query.Dialector.Name() == "sqlite" {
		return query.Order("api_call_logs.created_at " + direction + ", api_call_logs.rowid " + direction)
	}
	return query.Order("api_call_logs.created_at " + direction + ", api_call_logs.id " + direction)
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
		query = visibleAPICallLogQuery(query).Where("COALESCE(api_call_logs.request_kind, '') NOT IN ?", []string{"download", "upload", "local_save", "local_fallback", "offload", "register"})
	}
	if value := strings.TrimSpace(filter.Keyword); value != "" {
		if filter.UserDirectory == nil || filter.ChannelDirectory == nil {
			return nil, errors.New("日志检索目录投影未配置")
		}
		pattern := "%" + strings.ToLower(value) + "%"
		query = query.
			Joins("LEFT JOIN (?) AS user_directory ON user_directory.id = api_call_logs.user_id", filter.UserDirectory).
			Joins("LEFT JOIN (?) AS channel_directory ON channel_directory.id = api_call_logs.channel_id", filter.ChannelDirectory).
			Where(
				"lower(api_call_logs.user_id) LIKE ? OR lower(user_directory.username) LIKE ? OR lower(api_call_logs.channel_id) LIKE ? OR lower(channel_directory.name) LIKE ? OR lower(api_call_logs.model) LIKE ? OR lower(api_call_logs.path) LIKE ? OR lower(api_call_logs.provider_request_id) LIKE ? OR lower(api_call_logs.error_code) LIKE ? OR lower(api_call_logs.error) LIKE ? OR lower(api_call_logs.task_id) LIKE ? OR lower(api_call_logs.request_body) LIKE ? OR lower(api_call_logs.response_body) LIKE ? OR lower(api_call_logs.status) LIKE ? OR lower(api_call_logs.method) LIKE ? OR lower(api_call_logs.request_kind) LIKE ?",
				pattern, pattern, pattern, pattern, pattern, pattern, pattern, pattern, pattern, pattern, pattern, pattern, pattern, pattern, pattern,
			)
	}
	if filter.Status != "" {
		query = query.Where("api_call_logs.status = ?", filter.Status)
	}
	return query, nil
}

func (store *Store) BuildAPICallLogQuery(filter logsdto.AnalyticsFilter) (*gorm.DB, error) {
	db := store.DB()
	query := database.CreatedRange(db.Model(&logsdto.ApiCallLog{}), "api_call_logs.created_at", filter.From, filter.To)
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

func (store *Store) DeleteAPICallLogsBefore(cutoff time.Time) (int, error) {
	db := store.DB()
	res := db.Where("created_at_epoch < ? OR (created_at_epoch = 0 AND created_at < ?)", cutoff.Unix(), cutoff).Delete(&logsdto.ApiCallLog{})
	if res.Error != nil {
		return 0, res.Error
	}
	return int(res.RowsAffected), nil
}

func (store *Store) AsyncMediaAPICallRoot(call logsdto.ApiCallLog) (*logsdto.ApiCallLog, error) {
	db := store.DB()
	var root logsdto.ApiCallLog
	query := db.Where("capability = ? AND request_kind = ? AND method <> ? AND user_id = ?", call.Capability, logsdto.ApiCallRequestKindCreate, "INTERNAL", call.UserID)
	if strings.TrimSpace(call.TaskID) != "" {
		query = query.Where("task_id = ?", call.TaskID)
	} else {
		query = query.Where("channel_id = ? AND provider_request_id = ?", call.ChannelID, call.ProviderRequestID)
	}
	if call.RouteRun > 0 {
		query = query.Where("route_run = ?", call.RouteRun)
	}
	if err := query.Order("created_at desc").First(&root).Error; err != nil {
		return nil, err
	}
	return &root, nil
}

// UpdateAsyncMediaAPICallRoot 在事务内锁定根日志并只更新指定列，避免全行覆盖和并发丢更新。
func (store *Store) UpdateAsyncMediaAPICallRoot(rootID string, mutate func(root *logsdto.ApiCallLog) map[string]any) error {
	db := store.DB()
	return db.Transaction(func(tx *gorm.DB) error {
		var root logsdto.ApiCallLog
		query := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", rootID).First(&root)
		if query.Error != nil {
			return query.Error
		}
		updates := mutate(&root)
		if len(updates) == 0 {
			return nil
		}
		if err := tx.Model(&logsdto.ApiCallLog{}).Where("id = ?", rootID).Updates(updates).Error; err != nil {
			return err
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
	err = db.Model(&logsdto.ApiCallLog{}).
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
	query := db.Model(&logsdto.ApiCallLog{}).
		Where("task_id = ? AND status = ? AND COALESCE(request_kind, '') NOT IN ?", taskID, logsdto.ApiCallStatusFailed, []string{"poll", "download", "upload", "local_save", "local_fallback", "offload", "register"})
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
