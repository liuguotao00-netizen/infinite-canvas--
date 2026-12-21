package application

import (
	storagedto "mfncanvas/internal/modules/storage/dto"
	"strings"

	"gorm.io/gorm"

	logsdto "mfncanvas/internal/modules/logs/dto"
	logsrepository "mfncanvas/internal/modules/logs/repository"
	logssvc "mfncanvas/internal/modules/logs/service"
	settingssvc "mfncanvas/internal/modules/settings/service"
	audit "mfncanvas/internal/platform/audit"
)

func (svc Service) apiCallLogListFilter(query APICallLogQuery, recordType string, page, pageSize int, ids []string) logsrepository.APICallLogFilter {
	filter := logsrepository.APICallLogFilter{
		AnalyticsFilter: svc.normalizeAnalyticsFilter(query.AnalyticsQuery),
		RecordType:      recordType,
		Keyword:         query.Keyword,
		Status:          strings.TrimSpace(query.Status),
		IDs:             ids,
		Page:            page,
		Limit:           pageSize,
	}
	if svc.deps.UserDirectory != nil {
		filter.UserDirectory = svc.deps.UserDirectory(svc.store)
	}
	if svc.deps.ChannelDirectory != nil {
		filter.ChannelDirectory = svc.deps.ChannelDirectory(svc.store)
	}
	return filter
}

// AdminAPICallLogs 分页查询请求明细。
func (svc Service) AdminAPICallLogs(actor Actor, query APICallLogQuery) (*logssvc.APICallLogPage, error) {
	store := svc.store
	if err := requireAdminActor(actor); err != nil {
		return nil, err
	}
	recordType, err := logssvc.NormalizeAPICallRecordType(query.RecordType)
	if err != nil {
		return nil, err
	}
	page := query.Page
	if page <= 0 {
		page = 1
	}
	pageSize := query.PageSize
	if pageSize <= 0 || pageSize > 200 {
		pageSize = 20
	}
	rows, total, err := logsrepository.NewStore(store).QueryAPICallLogs(svc.apiCallLogListFilter(query, recordType, page, pageSize, nil))
	if err != nil {
		return nil, err
	}
	logs := logsdto.APICallLogViews(rows)
	if err := svc.decorateAPICallLogs(store, logs); err != nil {
		return nil, err
	}
	for i := range logs {
		logs[i].RequestBody = ""
		logs[i].ResponseBody = ""
	}
	return &logssvc.APICallLogPage{Logs: logs, Total: total, Page: page, PageSize: pageSize}, nil
}

// AdminAPICallLog 请求明细详情（含原始报文与生成内容）。
func (svc Service) AdminAPICallLog(actor Actor, id string) (*logsdto.APICallLogView, error) {
	store := svc.store
	if err := requireAdminActor(actor); err != nil {
		return nil, err
	}
	logItem, err := logsrepository.NewStore(store).APICallLog(strings.TrimSpace(id))
	if err != nil {
		return nil, err
	}
	if logItem == nil {
		return nil, settingssvc.BadRequest("请求日志不存在")
	}
	logs := []logsdto.APICallLogView{logItem.View()}
	if err := svc.decorateAPICallLogs(store, logs); err != nil {
		return nil, err
	}
	svc.decorateAPILogGeneration(store, &logs[0])
	return &logs[0], nil
}

// AdminAPICallLogMediaResource 校验管理员与归属，返回日志对应结果媒体资源。
func (svc Service) AdminAPICallLogMediaResource(actor Actor, logID string) (*storagedto.Resource, error) {
	store := svc.store
	if err := requireAdminActor(actor); err != nil {
		return nil, err
	}
	logItem, err := logsrepository.NewStore(store).APICallLog(strings.TrimSpace(logID))
	if err != nil {
		return nil, err
	}
	if logItem == nil {
		return nil, settingssvc.BadRequest("请求日志不存在")
	}
	if logItem.TaskID == "" || (logItem.Capability != "image" && logItem.Capability != "video" && logItem.Capability != "audio") {
		return nil, settingssvc.BadRequest("该请求没有可预览媒体")
	}
	if svc.deps.TaskSnapshotByID == nil {
		return nil, settingssvc.BadRequest("该请求没有可预览媒体")
	}
	task, err := svc.deps.TaskSnapshotByID(store, logItem.TaskID)
	if err != nil {
		return nil, err
	}
	if task == nil || task.UserID != logItem.UserID {
		return nil, settingssvc.BadRequest("请求与媒体归属不一致")
	}
	previewURL, _ := taskMediaPreview(*task)
	if svc.deps.ResourceIDFromReference == nil {
		return nil, settingssvc.BadRequest("该请求没有已持久化媒体")
	}
	resourceID := svc.deps.ResourceIDFromReference(previewURL)
	if resourceID == "" {
		return nil, settingssvc.BadRequest("该请求没有已持久化媒体")
	}
	if svc.deps.ResourceForUser == nil {
		return nil, settingssvc.BadRequest("该请求没有已持久化媒体")
	}
	resource, err := svc.deps.ResourceForUser(store, logItem.UserID, resourceID)
	if err != nil {
		return nil, err
	}
	return &resource, nil
}

// AdminAPICallLogsCSV 导出当前筛选（或选中）的请求明细 CSV。
func (svc Service) AdminAPICallLogsCSV(actor Actor, query APICallLogQuery) ([]byte, error) {
	store := svc.store
	if err := requireAdminActor(actor); err != nil {
		return nil, err
	}
	recordType, err := logssvc.NormalizeAPICallRecordType(query.RecordType)
	if err != nil {
		return nil, err
	}
	ids := logssvc.UniqueStrings(query.IDs)
	if len(query.IDs) > 0 && len(ids) == 0 {
		return nil, settingssvc.BadRequest("请选择要导出的请求明细")
	}
	if len(ids) > 200 {
		return nil, settingssvc.BadRequest("单次最多导出 200 条已选请求明细")
	}
	rows, err := logsrepository.NewStore(store).ExportAPICallLogs(svc.apiCallLogListFilter(query, recordType, 0, 0, ids), 10_000)
	if err != nil {
		return nil, err
	}
	logs := logsdto.APICallLogViews(rows)
	if err := svc.decorateAPICallLogSummaries(store, logs); err != nil {
		return nil, err
	}
	return logssvc.EncodeAPICallLogsCSV(logs), nil
}

// AdminDeleteAPICallLogs 手动按天清理旧请求日志。
func (svc Service) AdminDeleteAPICallLogs(actor Actor, days int) (int, error) {
	store := svc.store
	if err := requireAdminActor(actor); err != nil {
		return 0, err
	}
	if days <= 0 {
		return 0, settingssvc.BadRequest("清理天数必须大于 0")
	}
	var removed int
	err := store.Transaction(func(tx *gorm.DB) error {
		deleted, deleteErr := logssvc.DeleteAPICallLogsOlderThan(tx, days)
		if deleteErr != nil {
			return deleteErr
		}
		if err := audit.AppendAdminAudit(tx, actor.ID, "api_log.cleanup", "api_call_log", "", "手动清理请求明细", map[string]any{"days": days, "removed": deleted}); err != nil {
			return err
		}
		removed = deleted
		return nil
	})
	if err != nil {
		return 0, err
	}
	return removed, nil
}
