package application

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"gorm.io/gorm"

	channelssvc "mfncanvas/internal/modules/channels/service"
	generationapp "mfncanvas/internal/modules/generation/application"
	generationsvc "mfncanvas/internal/modules/generation/service"
	logsdto "mfncanvas/internal/modules/logs/dto"
	logssvc "mfncanvas/internal/modules/logs/service"
	storagedto "mfncanvas/internal/modules/storage/dto"
	storagesvc "mfncanvas/internal/modules/storage/service"
	userssvc "mfncanvas/internal/modules/users/service"
	"mfncanvas/internal/platform/audit"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/pluginruntime"
	userprincipal "mfncanvas/internal/shared/userprincipal"
)

// AnalyticsQuery 是管理端请求日志筛选的日期与维度入参。
type AnalyticsQuery struct {
	From       string
	To         string
	TZ         string
	UserID     string
	Model      string
	ChannelID  string
	Capability string
}

// APICallLogQuery 是管理端 API 请求日志分页/导出查询。
type APICallLogQuery struct {
	AnalyticsQuery AnalyticsQuery
	RecordType     string
	Keyword        string
	SearchBody     bool
	Status         string
	IDs            []string
	Page           int
	PageSize       int
}

// APILogs 归口顶层 admin 模块，承担需要跨 users / channels / billing / generation / storage 水合的
// 管理端 API 请求明细查询、详情预览、CSV 导出与手动清理，彻底解除 base 层 logs 对高层模块的反向依赖。
type APILogs struct {
	store                        *gorm.DB
	protocolMeta                 generationapp.ProtocolMetaResolver
	releaseUnreferencedResources func(ctx context.Context, userID string, resourceIDs []string) error
}

// NewAPILogs 构造管理端 API 请求日志应用服务。
func NewAPILogs(
	store *gorm.DB,
	plugins *pluginruntime.Center,
	releaseUnreferencedResources func(ctx context.Context, userID string, resourceIDs []string) error,
) APILogs {
	return APILogs{
		store:                        store,
		protocolMeta:                 generationapp.NewProtocolMetaResolver(plugins),
		releaseUnreferencedResources: releaseUnreferencedResources,
	}
}

func requireAdminAPILogActor(actor userprincipal.Actor) error {
	if !actor.IsAdmin() {
		return kernel.Forbidden("权限不足")
	}
	return nil
}

func normalizeAdminLogFilter(query AnalyticsQuery) logsdto.AnalyticsFilter {
	tz := strings.TrimSpace(query.TZ)
	loc := time.UTC
	if tz != "" {
		if parsedLoc, err := time.LoadLocation(tz); err == nil {
			loc = parsedLoc
		}
	}
	now := time.Now().In(loc)
	to := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc).AddDate(0, 0, 1)
	from := to.AddDate(0, 0, -30)
	if parsed, err := time.ParseInLocation(time.DateOnly, strings.TrimSpace(query.From), loc); err == nil {
		from = parsed
	}
	if parsed, err := time.ParseInLocation(time.DateOnly, strings.TrimSpace(query.To), loc); err == nil {
		to = parsed.AddDate(0, 0, 1)
	}
	if !to.After(from) {
		from = to.AddDate(0, 0, -30)
	}
	if from.Before(to.AddDate(0, 0, -366)) {
		from = to.AddDate(0, 0, -366)
	}
	return logsdto.AnalyticsFilter{
		From:       from,
		To:         to,
		Location:   loc,
		UserID:     strings.TrimSpace(query.UserID),
		Model:      strings.TrimSpace(query.Model),
		ChannelID:  strings.TrimSpace(query.ChannelID),
		Capability: strings.TrimSpace(query.Capability),
	}
}

func (svc APILogs) apiCallLogListFilter(store *gorm.DB, query APICallLogQuery, recordType string, page, pageSize int, ids []string) logssvc.APICallLogQueryFilter {
	return logssvc.APICallLogQueryFilter{
		AnalyticsFilter:  normalizeAdminLogFilter(query.AnalyticsQuery),
		RecordType:       recordType,
		Keyword:          query.Keyword,
		SearchBody:       query.SearchBody,
		Status:           strings.TrimSpace(query.Status),
		IDs:              ids,
		Page:             page,
		Limit:            pageSize,
		UserDirectory:    userssvc.Directory(store),
		ChannelDirectory: channelssvc.Directory(store),
	}
}

// AdminAPICallLogs 分页查询请求明细并按需跨模块水合用户、渠道、账单与任务预览元数据。
func (svc APILogs) AdminAPICallLogs(ctx context.Context, actor userprincipal.Actor, query APICallLogQuery) (*logssvc.APICallLogPage, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := requireAdminAPILogActor(actor); err != nil {
		return nil, err
	}
	store := svc.store.WithContext(ctx)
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
	rows, total, err := logssvc.QueryAPICallLogs(store, svc.apiCallLogListFilter(store, query, recordType, page, pageSize, nil))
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

// AdminAPICallLog 读取请求明细详情（含原始报文与生成输入快照水合）。
func (svc APILogs) AdminAPICallLog(ctx context.Context, actor userprincipal.Actor, id string) (*logsdto.APICallLogView, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := requireAdminAPILogActor(actor); err != nil {
		return nil, err
	}
	store := svc.store.WithContext(ctx)
	logItem, err := logssvc.GetAPICallLog(store, strings.TrimSpace(id))
	if err != nil {
		return nil, err
	}
	if logItem == nil {
		return nil, kernel.BadRequest("请求日志不存在")
	}
	logs := []logsdto.APICallLogView{logItem.View()}
	if err := svc.decorateAPICallLogs(store, logs); err != nil {
		return nil, err
	}
	svc.decorateAPILogGeneration(store, &logs[0])
	return &logs[0], nil
}

// AdminAPICallLogMediaResource 校验管理员与归属，返回日志对应的结果媒体资源。
func (svc APILogs) AdminAPICallLogMediaResource(ctx context.Context, actor userprincipal.Actor, logID string) (*storagedto.Resource, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := requireAdminAPILogActor(actor); err != nil {
		return nil, err
	}
	store := svc.store.WithContext(ctx)
	logItem, err := logssvc.GetAPICallLog(store, strings.TrimSpace(logID))
	if err != nil {
		return nil, err
	}
	if logItem == nil {
		return nil, kernel.BadRequest("请求日志不存在")
	}
	if logItem.TaskID == "" || (logItem.Capability != "image" && logItem.Capability != "video" && logItem.Capability != "audio") {
		return nil, kernel.BadRequest("该请求没有可预览媒体")
	}
	task, err := generationsvc.TaskLogSnapshotByID(store, logItem.TaskID)
	if err != nil {
		return nil, err
	}
	if task == nil || task.UserID != logItem.UserID {
		return nil, kernel.BadRequest("请求与媒体归属不一致")
	}
	previewURL, _ := taskMediaPreview(*task)
	resourceID := storagesvc.ResourceIDFromLogReference(previewURL)
	if resourceID == "" {
		return nil, kernel.BadRequest("该请求没有已持久化媒体")
	}
	resource, err := storagesvc.ResourceForLogUser(store, logItem.UserID, resourceID)
	if err != nil {
		return nil, err
	}
	return &resource, nil
}

// PrepareAdminAPICallLogReferenceDelivery 返回原始参考素材资源（handler 负责流式输出）。
func (svc APILogs) PrepareAdminAPICallLogReferenceDelivery(ctx context.Context, actor userprincipal.Actor, logID, referenceID string) (*storagedto.Resource, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := requireAdminAPILogActor(actor); err != nil {
		return nil, err
	}
	store := svc.store.WithContext(ctx)
	logItem, err := logssvc.GetAPICallLog(store, strings.TrimSpace(logID))
	if err != nil {
		return nil, err
	}
	if logItem == nil {
		return nil, kernel.BadRequest("请求日志不存在")
	}
	view := logItem.View()
	snapshot, _ := svc.apiLogGenerationSnapshotFor(store, &view)
	if snapshot == nil {
		return nil, kernel.BadRequest("原始媒体不存在或不可访问")
	}
	for _, ref := range snapshot.References {
		if ref.ID != referenceID {
			continue
		}
		return svc.apiLogReferenceResource(store, &view, ref)
	}
	return nil, kernel.BadRequest("原始媒体不存在或不可访问")
}

// AdminAPICallLogsCSV 导出当前筛选（或选中）的请求明细 CSV。
func (svc APILogs) AdminAPICallLogsCSV(ctx context.Context, actor userprincipal.Actor, query APICallLogQuery) ([]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := requireAdminAPILogActor(actor); err != nil {
		return nil, err
	}
	store := svc.store.WithContext(ctx)
	recordType, err := logssvc.NormalizeAPICallRecordType(query.RecordType)
	if err != nil {
		return nil, err
	}
	ids := logssvc.UniqueStrings(query.IDs)
	if len(query.IDs) > 0 && len(ids) == 0 {
		return nil, kernel.BadRequest("请选择要导出的请求明细")
	}
	if len(ids) > 200 {
		return nil, kernel.BadRequest("单次最多导出 200 条已选请求明细")
	}
	rows, err := logssvc.ExportAPICallLogs(store, svc.apiCallLogListFilter(store, query, recordType, 0, 0, ids), 10_000)
	if err != nil {
		return nil, err
	}
	logs := logsdto.APICallLogViews(rows)
	if err := svc.decorateAPICallLogSummaries(store, logs); err != nil {
		return nil, err
	}
	return logssvc.EncodeAPICallLogsCSV(logs), nil
}

// AdminDeleteAPICallLogs 手动按天清理旧请求日志，与定时清理共用咨询锁并回收脱引资源。
func (svc APILogs) AdminDeleteAPICallLogs(ctx context.Context, actor userprincipal.Actor, days int) (int, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := requireAdminAPILogActor(actor); err != nil {
		return 0, err
	}
	if days <= 0 {
		return 0, kernel.BadRequest("清理天数必须大于 0")
	}
	store := svc.store.WithContext(ctx)
	var releaseFn func(context.Context, string, []string) error
	if svc.releaseUnreferencedResources != nil {
		releaseFn = func(batchCtx context.Context, uid string, resourceIDs []string) error {
			if releaseErr := svc.releaseUnreferencedResources(batchCtx, uid, resourceIDs); releaseErr != nil {
				slog.Warn("手动清理请求日志后回收脱引资源失败", "user_id", uid, "resource_count", len(resourceIDs), "err", releaseErr)
			}
			return nil
		}
	}
	removed, acquired, err := logssvc.DeleteAPICallLogsOlderThanWithLock(store, days, releaseFn)
	if err != nil {
		return 0, err
	}
	if !acquired {
		return 0, kernel.Conflict("日志清理任务正在执行中，请稍后重试")
	}
	if auditErr := audit.AppendAdminAudit(store, actor.ID, "api_log.cleanup", string(audit.TargetTypeAPICallLog), "", "手动清理请求明细", map[string]any{"days": days, "removed": removed}); auditErr != nil {
		slog.Warn("手动清理请求日志后写审计失败", "actor_id", actor.ID, "days", days, "removed", removed, "err", auditErr)
	}
	return removed, nil
}
