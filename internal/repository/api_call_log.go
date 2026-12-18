package repository

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"mfncanvas/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type AnalyticsFilter struct {
	From       time.Time
	To         time.Time
	Location   *time.Location
	UserID     string
	Model      string
	ChannelID  string
	Capability string
}

func (f AnalyticsFilter) Loc() *time.Location {
	if f.Location != nil {
		return f.Location
	}
	return time.UTC
}

func (f AnalyticsFilter) DayKey(value time.Time) string {
	return value.In(f.Loc()).Format(time.DateOnly)
}

type APICallLogFilter struct {
	AnalyticsFilter
	RecordType string
	Keyword    string
	Status     string
	IDs        []string
	Page       int
	Limit      int
}

func GetAPICallLog(id string) (*model.ApiCallLog, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, nil
	}
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var item model.ApiCallLog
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
func APICallLog(id string) (*model.ApiCallLog, error) {
	return GetAPICallLog(id)
}

func SaveAPICallLog(item model.ApiCallLog) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Create(&item).Error
}

func SaveAPICallLogRow(item model.ApiCallLog) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Save(&item).Error
}

func QueryAPICallLogs(filter APICallLogFilter) ([]model.ApiCallLog, int64, error) {
	if filter.Page <= 0 {
		filter.Page = 1
	}
	if filter.Limit <= 0 || filter.Limit > 200 {
		filter.Limit = 50
	}
	var total int64
	listQuery, err := filteredAPICallLogQuery(filter)
	if err != nil {
		return nil, 0, err
	}
	if err := listQuery.Model(&model.ApiCallLog{}).Distinct("api_call_logs.id").Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var logs []model.ApiCallLog
	dataQuery, err := filteredAPICallLogQuery(filter)
	if err != nil {
		return nil, 0, err
	}
	err = orderAPICallLogs(dataQuery, "desc").Omit("RequestBody", "ResponseBody", "GenerationContentJSON").Offset((filter.Page - 1) * filter.Limit).Limit(filter.Limit).Find(&logs).Error
	return logs, total, err
}

func ExportAPICallLogs(filter APICallLogFilter, limit int) ([]model.ApiCallLog, error) {
	if limit <= 0 || limit > 10_000 {
		limit = 10_000
	}
	var (
		query *gorm.DB
		err   error
	)
	if len(filter.IDs) > 0 {
		db, dbErr := DB()
		if dbErr != nil {
			return nil, dbErr
		}
		query = db.Model(&model.ApiCallLog{}).Where("api_call_logs.id IN ?", filter.IDs)
	} else {
		query, err = filteredAPICallLogQuery(filter)
		if err != nil {
			return nil, err
		}
	}
	var logs []model.ApiCallLog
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

func filteredAPICallLogQuery(filter APICallLogFilter) (*gorm.DB, error) {
	query, err := apiCallLogAnalyticsQuery(filter.AnalyticsFilter)
	if err != nil {
		return nil, err
	}
	switch filter.RecordType {
	case "download":
		query = query.Where("api_call_logs.request_kind = ?", model.ApiCallRequestKindDownload)
	case "all":
	default:
		query = visibleAPICallLogQuery(query).Where("COALESCE(api_call_logs.request_kind, '') NOT IN ?", []string{"download", "upload", "local_save", "local_fallback", "offload", "register"})
	}
	if value := strings.TrimSpace(filter.Keyword); value != "" {
		pattern := "%" + strings.ToLower(value) + "%"
		query = query.
			Joins("LEFT JOIN users ON users.id = api_call_logs.user_id").
			Joins("LEFT JOIN model_channels ON model_channels.id = api_call_logs.channel_id").
			Where(
				"lower(api_call_logs.user_id) LIKE ? OR lower(users.username) LIKE ? OR lower(api_call_logs.channel_id) LIKE ? OR lower(model_channels.name) LIKE ? OR lower(api_call_logs.model) LIKE ? OR lower(api_call_logs.path) LIKE ? OR lower(api_call_logs.provider_request_id) LIKE ? OR lower(api_call_logs.error_code) LIKE ? OR lower(api_call_logs.error) LIKE ? OR lower(api_call_logs.task_id) LIKE ? OR lower(api_call_logs.request_body) LIKE ? OR lower(api_call_logs.response_body) LIKE ? OR lower(api_call_logs.status) LIKE ? OR lower(api_call_logs.method) LIKE ? OR lower(api_call_logs.request_kind) LIKE ?",
				pattern, pattern, pattern, pattern, pattern, pattern, pattern, pattern, pattern, pattern, pattern, pattern, pattern, pattern, pattern,
			)
	}
	if filter.Status != "" {
		query = query.Where("api_call_logs.status = ?", filter.Status)
	}
	return query, nil
}

func BuildAPICallLogQuery(filter AnalyticsFilter) (*gorm.DB, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	query := whereTimeRange(db.Model(&model.ApiCallLog{}), "api_call_logs.created_at", filter.From, filter.To)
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

func apiCallLogAnalyticsQuery(filter AnalyticsFilter) (*gorm.DB, error) {
	return BuildAPICallLogQuery(filter)
}

func visibleAPICallLogQuery(query *gorm.DB) *gorm.DB {
	// 轮询属于一次生成调用的内部状态查询，管理端不单独展示。
	return query.Where("api_call_logs.request_kind <> ?", model.ApiCallRequestKindPoll)
}

func DeleteAPICallLogsBefore(cutoff time.Time) (int, error) {
	db, err := DB()
	if err != nil {
		return 0, err
	}
	res := db.Where("created_at_epoch < ? OR (created_at_epoch = 0 AND created_at < ?)", cutoff.Unix(), cutoff).Delete(&model.ApiCallLog{})
	if res.Error != nil {
		return 0, res.Error
	}
	return int(res.RowsAffected), nil
}

func AsyncMediaAPICallRoot(call model.ApiCallLog) (*model.ApiCallLog, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var root model.ApiCallLog
	query := db.Where("capability = ? AND request_kind = ? AND method <> ? AND user_id = ?", call.Capability, model.ApiCallRequestKindCreate, "INTERNAL", call.UserID)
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
func UpdateAsyncMediaAPICallRoot(rootID string, mutate func(root *model.ApiCallLog) map[string]any) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var root model.ApiCallLog
		query := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", rootID).First(&root)
		if query.Error != nil {
			return query.Error
		}
		updates := mutate(&root)
		if len(updates) == 0 {
			return nil
		}
		if err := tx.Model(&model.ApiCallLog{}).Where("id = ?", rootID).Updates(updates).Error; err != nil {
			return err
		}
		return recomputeAPICallLogStorageBytes(tx, rootID)
	})
}

func APICallLogTasks(ids []string) ([]model.Task, error) {
	if len(ids) == 0 {
		return []model.Task{}, nil
	}
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var tasks []model.Task
	err = db.Select("id", "user_id", "type", "status", "result_json", "media_stage", "protocol_binding_json").Where("id IN ?", ids).Find(&tasks).Error
	return tasks, err
}

func ResourcesByIDs(resourceIDs []string) ([]model.Resource, error) {
	if len(resourceIDs) == 0 {
		return []model.Resource{}, nil
	}
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var resources []model.Resource
	err = db.Where("id IN ?", resourceIDs).Find(&resources).Error
	return resources, err
}

func HistoricalSystemChannelReferences() ([]model.ModelChannel, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var channels []model.ModelChannel
	err = db.Unscoped().Select("id", "name").Find(&channels).Error
	return channels, err
}

func UsersByIDsList(ids []string) ([]model.User, error) {
	if len(ids) == 0 {
		return []model.User{}, nil
	}
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var users []model.User
	err = db.Select("id", "username", "role", "status").Where("id IN ?", ids).Find(&users).Error
	return users, err
}

func UsersByIDsFromAll() (map[string]model.User, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var users []model.User
	if err := db.Select("id", "username").Find(&users).Error; err != nil {
		return nil, err
	}
	result := make(map[string]model.User, len(users))
	for _, user := range users {
		result[user.ID] = user
	}
	return result, nil
}

func UpdateBillingOrderProviderRequestID(orderID, providerRequestID string) error {
	orderID = strings.TrimSpace(orderID)
	providerRequestID = strings.TrimSpace(providerRequestID)
	if orderID == "" || providerRequestID == "" {
		return nil
	}
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Model(&model.BillingOrder{}).Where("id = ? AND (provider_request_id = '' OR provider_request_id IS NULL)", orderID).Updates(map[string]any{
		"provider_request_id": providerRequestID,
		"updated_at":          time.Now().UTC().Format(time.RFC3339),
	}).Error
}

// BillingOrderHasSuccessfulCreate 报告该账单是否已有成功的创建调用。
func BillingOrderHasSuccessfulCreate(orderID string) (bool, error) {
	orderID = strings.TrimSpace(orderID)
	if orderID == "" {
		return false, nil
	}
	db, err := DB()
	if err != nil {
		return false, err
	}
	var count int64
	err = db.Model(&model.ApiCallLog{}).
		Where("billing_order_id = ? AND status = ? AND request_kind = ?", orderID, model.ApiCallStatusSucceeded, model.ApiCallRequestKindCreate).
		Count(&count).Error
	return count > 0, err
}

func HasVisibleFailedAPICallLogForTask(taskID string) (bool, error) {
	return HasVisibleFailedAPICallLogForAttempt(model.Task{ID: taskID})
}

func HasVisibleFailedAPICallLogForAttempt(task model.Task) (bool, error) {
	if strings.TrimSpace(task.ID) == "" {
		return false, nil
	}
	db, err := DB()
	if err != nil {
		return false, err
	}
	var count int64
	query := db.Model(&model.ApiCallLog{}).
		Where("task_id = ? AND status = ? AND COALESCE(request_kind, '') NOT IN ?", task.ID, model.ApiCallStatusFailed, []string{"poll", "download", "upload", "local_save", "local_fallback", "offload", "register"})
	if task.BillingOrderID != "" {
		query = query.Where("(billing_order_id = ? OR COALESCE(billing_order_id, '') = '')", task.BillingOrderID)
	}
	if task.RouteRun > 0 {
		query = query.Where("(route_run = ? OR route_run = 0)", task.RouteRun)
	}
	if task.StartedAt != nil && !task.StartedAt.IsZero() {
		query = query.Where("created_at >= ?", task.StartedAt.Add(-time.Second))
	}
	err = query.Count(&count).Error
	return count > 0, err
}

func whereTimeRange(query *gorm.DB, column string, from, to time.Time) *gorm.DB {
	if query == nil {
		return nil
	}
	switch column {
	case "created_at", "api_call_logs.created_at":
	default:
		return query.Where("1 = 0")
	}
	if query.Dialector.Name() == "sqlite" {
		epochColumn := column + "_epoch"
		switch {
		case !from.IsZero() && !to.IsZero():
			return query.Where(epochColumn+" >= ? AND "+epochColumn+" < ?", from.Unix(), to.Unix())
		case !from.IsZero():
			return query.Where(epochColumn+" >= ?", from.Unix())
		case !to.IsZero():
			return query.Where(epochColumn+" < ?", to.Unix())
		default:
			return query
		}
	}
	switch {
	case !from.IsZero() && !to.IsZero():
		return query.Where(column+" >= ? AND "+column+" < ?", from, to)
	case !from.IsZero():
		return query.Where(column+" >= ?", from)
	case !to.IsZero():
		return query.Where(column+" < ?", to)
	default:
		return query
	}
}

func TotalCreditBalance() (int64, error) {
	db, err := DB()
	if err != nil {
		return 0, err
	}
	var total int64
	err = db.Model(&model.CreditAccount{}).
		Where("kind = ? OR kind = '' OR kind IS NULL", model.CreditAccountPersonal).
		Select("COALESCE(SUM(available_microcredits + image_available_microcredits + video_available_microcredits), 0)").Scan(&total).Error
	return total, err
}

func CurrentQueuedTaskCount() (int64, error) {
	db, err := DB()
	if err != nil {
		return 0, err
	}
	var total int64
	err = db.Model(&model.Task{}).Where("status = ?", model.TaskStatusQueued).Count(&total).Error
	return total, err
}

func AnalyticsTasks(filter AnalyticsFilter) ([]model.Task, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	query := whereTimeRange(db.Model(&model.Task{}), "created_at", filter.From, filter.To)
	if filter.UserID != "" {
		query = query.Where("user_id = ?", filter.UserID)
	}
	if filter.Model != "" {
		query = query.Where("model = ?", filter.Model)
	}
	if filter.Capability != "" {
		query = query.Where("type LIKE ?", "%"+filter.Capability+"%")
	}
	var tasks []model.Task
	err = query.Find(&tasks).Error
	return tasks, err
}

func AnalyticsAPICallLogs(filter AnalyticsFilter) ([]model.ApiCallLog, error) {
	query, err := apiCallLogAnalyticsQuery(filter)
	if err != nil {
		return nil, err
	}
	var logs []model.ApiCallLog
	err = query.Select("request_kind", "channel_id", "model", "capability", "status", "status_code", "error_code", "error", "duration_ms", "input_tokens", "output_tokens", "cached_tokens", "usage_available", "media_count", "video_seconds", "billing_order_id", "user_id", "created_at").Order("created_at asc").Find(&logs).Error
	return logs, err
}

// AnalyticsSettledBillingOrders 按筛选条件返回已结算账单，财务统计不再全量截断。
func AnalyticsSettledBillingOrders(filter AnalyticsFilter) ([]model.BillingOrder, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	query := db.Model(&model.BillingOrder{}).Where("status = ?", model.BillingStatusSettled)
	if filter.UserID != "" {
		query = query.Where("user_id = ?", filter.UserID)
	}
	if filter.Model != "" {
		query = query.Where("model_key = ?", filter.Model)
	}
	if filter.ChannelID != "" {
		query = query.Where("channel_id = ?", filter.ChannelID)
	}
	if filter.Capability != "" {
		query = query.Where("capability = ?", filter.Capability)
	}
	var orders []model.BillingOrder
	if err := query.Find(&orders).Error; err != nil {
		return nil, err
	}
	if filter.From.IsZero() && filter.To.IsZero() {
		return orders, nil
	}
	filtered := make([]model.BillingOrder, 0, len(orders))
	for _, order := range orders {
		atText := order.SettledAt
		if strings.TrimSpace(atText) == "" {
			atText = order.CreatedAt
		}
		at, ok := parseAnalyticsStoredTime(atText)
		if ok {
			if !filter.From.IsZero() && at.Before(filter.From) {
				continue
			}
			if !filter.To.IsZero() && !at.Before(filter.To) {
				continue
			}
		}
		filtered = append(filtered, order)
	}
	return filtered, nil
}

type AnalyticsUserExtra struct {
	AgentMessages int
	CanvasDays    int
	Assets        int64
	Resources     int64
}

// AnalyticsUserExtras 聚合用户侧扩展指标：文本/Agent 消息、画布活跃天数、素材数、资源数。
func AnalyticsUserExtras(filter AnalyticsFilter, userIDs []string) (map[string]AnalyticsUserExtra, error) {
	result := map[string]AnalyticsUserExtra{}
	ids := make([]string, 0, len(userIDs))
	seen := map[string]bool{}
	for _, id := range userIDs {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return result, nil
	}
	db, err := DB()
	if err != nil {
		return nil, err
	}
	loc := filter.Loc()
	// Agent/文本消息数
	type countRow struct {
		UserID string
		Total  int64
	}
	var textRows []countRow
	textQuery := whereTimeRange(db.Model(&model.Task{}), "created_at", filter.From, filter.To).
		Select("user_id, COUNT(*) AS total").
		Where("user_id IN ? AND type = ?", ids, "canvas_text").
		Group("user_id")
	if err := textQuery.Scan(&textRows).Error; err != nil {
		return nil, err
	}
	for _, row := range textRows {
		extra := result[row.UserID]
		extra.AgentMessages = int(row.Total)
		result[row.UserID] = extra
	}
	// 画布活跃天数（按筛选时区本地日）
	var canvasRows []struct {
		UserID    string
		UpdatedAt string
	}
	if err := db.Model(&model.CanvasProject{}).
		Select("user_id, updated_at").
		Where("user_id IN ? AND deleted_at = ''", ids).
		Find(&canvasRows).Error; err != nil {
		return nil, err
	}
	canvasDays := map[string]map[string]bool{}
	for _, row := range canvasRows {
		parsed, ok := parseAnalyticsStoredTime(row.UpdatedAt)
		if !ok || parsed.Before(filter.From) || !parsed.Before(filter.To) {
			continue
		}
		if canvasDays[row.UserID] == nil {
			canvasDays[row.UserID] = map[string]bool{}
		}
		canvasDays[row.UserID][parsed.In(loc).Format(time.DateOnly)] = true
	}
	for userID, days := range canvasDays {
		extra := result[userID]
		extra.CanvasDays = len(days)
		result[userID] = extra
	}
	// 素材数
	var assetRows []struct {
		UserID    string
		CreatedAt string
	}
	if err := db.Model(&model.Asset{}).
		Select("user_id, created_at").
		Where("user_id IN ?", ids).
		Find(&assetRows).Error; err == nil {
		counts := map[string]int64{}
		for _, row := range assetRows {
			parsed, ok := parseAnalyticsStoredTime(row.CreatedAt)
			if ok && (parsed.Before(filter.From) || !parsed.Before(filter.To)) {
				continue
			}
			counts[row.UserID]++
		}
		for userID, count := range counts {
			extra := result[userID]
			extra.Assets = count
			result[userID] = extra
		}
	}
	// 资源数
	var resourceRows []countRow
	if err := db.Model(&model.Resource{}).
		Select("user_id, COUNT(*) AS total").
		Where("user_id IN ? AND created_at >= ? AND created_at < ?", ids, filter.From, filter.To).
		Group("user_id").Scan(&resourceRows).Error; err == nil {
		for _, row := range resourceRows {
			extra := result[row.UserID]
			extra.Resources = row.Total
			result[row.UserID] = extra
		}
	}
	return result, nil
}

func parseAnalyticsStoredTime(value string) (time.Time, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05"} {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed, true
		}
	}
	return time.Time{}, false
}

// APICallLogResourceReferences 查找被日志生成内容快照引用的资源。
func APICallLogResourceReferences(userID string, resourceIDs []string) ([]StorageObjectRef, error) {
	if len(resourceIDs) == 0 {
		return []StorageObjectRef{}, nil
	}
	valid := make([]string, 0, len(resourceIDs))
	for _, id := range resourceIDs {
		if trimmed := strings.TrimSpace(id); trimmed != "" {
			valid = append(valid, trimmed)
		}
	}
	if len(valid) == 0 {
		return []StorageObjectRef{}, nil
	}
	db, err := DB()
	if err != nil {
		return nil, err
	}
	query := db.Model(&model.ApiCallLog{}).Select("id", "user_id", "task_id", "model", "path", "generation_content_json")
	if userID != "" {
		query = query.Where("user_id = ?", userID)
	}
	query = query.Where("generation_content_json LIKE ?", "%resourceId%").Order("created_at desc, id desc")
	refs := make([]StorageObjectRef, 0)
	seen := map[string]bool{}
	page := 0
	const pageSize = 500
	for {
		var batch []model.ApiCallLog
		if err := query.Offset(page * pageSize).Limit(pageSize).Find(&batch).Error; err != nil {
			return nil, err
		}
		if len(batch) == 0 {
			break
		}
		for _, logItem := range batch {
			if !apiCallLogReferencesAny(logItem.GenerationContentJSON, valid) {
				continue
			}
			if seen[logItem.ID] {
				continue
			}
			seen[logItem.ID] = true
			title := "生成请求快照引用"
			if label := strings.TrimSpace(logItem.Model); label != "" {
				title = label + " · 生成请求快照引用"
			}
			refs = append(refs, StorageObjectRef{Kind: "请求日志", ID: logItem.ID, Title: title})
		}
		if len(batch) < pageSize {
			break
		}
		page++
	}
	return refs, nil
}

func apiCallLogReferencesAny(raw string, resourceIDs []string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return false
	}
	var snapshot struct {
		References []struct {
			ResourceID string `json:"resourceId"`
		} `json:"references"`
	}
	if json.Unmarshal([]byte(raw), &snapshot) == nil && len(snapshot.References) > 0 {
		for _, ref := range snapshot.References {
			if ref.ResourceID == "" {
				continue
			}
			for _, resourceID := range resourceIDs {
				if ref.ResourceID == resourceID {
					return true
				}
			}
		}
		return false
	}
	for _, resourceID := range resourceIDs {
		if strings.Contains(raw, `"resourceId":"`+resourceID+`"`) {
			return true
		}
	}
	return false
}

func BillingOrdersByIDs(ids []string) (map[string]model.BillingOrder, error) {
	unique := make([]string, 0, len(ids))
	seen := map[string]bool{}
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		unique = append(unique, id)
	}
	result := map[string]model.BillingOrder{}
	if len(unique) == 0 {
		return result, nil
	}
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var orders []model.BillingOrder
	if err := db.Where("id IN ?", unique).Find(&orders).Error; err != nil {
		return nil, err
	}
	for _, order := range orders {
		result[order.ID] = order
	}
	return result, nil
}
