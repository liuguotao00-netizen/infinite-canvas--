package admin

import (
	adminapp "mfncanvas/internal/modules/admin/application"
	authdto "mfncanvas/internal/modules/auth/dto"

	// 复用存储子包的资源文件响应实现，统一日志媒体预览的缓存头与下载语义。
	"mfncanvas/internal/platform/httpx"

	"net/http"
	"strconv"
	"strings"
	"time"
)

func (endpoints Endpoints) AdminAPICallLogs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录或权限不足")
		return
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	pageSize, _ := strconv.Atoi(r.URL.Query().Get("pageSize"))
	result, err := endpoints.LogsUseCases.AdminAPICallLogs(r.Context(), actor.Actor(), adminapp.APICallLogQuery{
		AnalyticsQuery: analyticsQueryFromRequest(r),
		RecordType:     r.URL.Query().Get("recordType"),
		Keyword:        r.URL.Query().Get("keyword"),
		SearchBody:     r.URL.Query().Get("searchBody") == "true",
		Status:         r.URL.Query().Get("status"),
		Page:           page,
		PageSize:       pageSize,
	})
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

func (endpoints Endpoints) AdminAPICallLog(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodGet {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录或权限不足")
		return
	}
	logItem, err := endpoints.LogsUseCases.AdminAPICallLog(r.Context(), actor.Actor(), id)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, adminAPICallLogResponse{Log: logItem})
}

func (endpoints Endpoints) AdminAPICallLogMedia(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录或权限不足")
		return
	}
	resource, err := endpoints.LogsUseCases.AdminAPICallLogMediaResource(r.Context(), actor.Actor(), id)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	endpoints.WriteResourceFile(w, r, *resource, "private, no-cache")
}

func (endpoints Endpoints) AdminAPICallLogReferenceMedia(w http.ResponseWriter, r *http.Request, id, refID string) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录或权限不足")
		return
	}
	resource, err := endpoints.LogsUseCases.PrepareAdminAPICallLogReferenceDelivery(r.Context(), actor.Actor(), id, refID)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	endpoints.WriteResourceFile(w, r, *resource, "private, no-store")
}

func (endpoints Endpoints) AdminAPICallLogsCSV(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录或权限不足")
		return
	}
	selectedIDs := []string(nil)
	if value := strings.TrimSpace(r.URL.Query().Get("ids")); value != "" {
		for _, part := range strings.Split(value, ",") {
			selectedIDs = append(selectedIDs, strings.TrimSpace(part))
		}
	}
	data, err := endpoints.LogsUseCases.AdminAPICallLogsCSV(r.Context(), actor.Actor(), adminapp.APICallLogQuery{
		AnalyticsQuery: analyticsQueryFromRequest(r),
		RecordType:     r.URL.Query().Get("recordType"),
		Keyword:        r.URL.Query().Get("keyword"),
		SearchBody:     r.URL.Query().Get("searchBody") == "true",
		Status:         r.URL.Query().Get("status"),
		IDs:            selectedIDs,
	})
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", "attachment; filename=api-calls-"+time.Now().UTC().Format("20060102-150405")+".csv")
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	_, _ = w.Write(data)
}

func (endpoints Endpoints) AdminDeleteAPICallLogs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录或权限不足")
		return
	}
	days, _ := strconv.Atoi(r.URL.Query().Get("olderThanDays"))
	removed, err := endpoints.LogsUseCases.AdminDeleteAPICallLogs(r.Context(), actor.Actor(), days)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, apiLogCleanupResponse{Removed: removed})
}

func (endpoints Endpoints) AdminQueryAPICallLogTask(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPost {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录或权限不足")
		return
	}
	var req struct {
		ProviderRequestID string `json:"providerRequestId"`
		Charge            bool   `json:"charge"`
	}
	if err := httpx.DecodeOptionalJSON(w, r, &req); err != nil {
		return
	}
	result, err := endpoints.LogsUseCases.AdminQueryFailedVideoTask(r.Context(), actor.Actor(), id, req.ProviderRequestID, req.Charge)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

func (endpoints Endpoints) AdminRecoverAPICallLogVideoByURL(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPost {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录或权限不足")
		return
	}
	var req struct {
		URL               string `json:"url"`
		ProviderRequestID string `json:"providerRequestId"`
		Charge            bool   `json:"charge"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	result, err := endpoints.LogsUseCases.AdminRecoverVideoByURL(r.Context(), actor.Actor(), id, req.URL, req.ProviderRequestID, req.Charge)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

func (endpoints Endpoints) AdminRecoverAPICallLogMedia(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPost {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录或权限不足")
		return
	}
	var req struct {
		RefundedBilling string `json:"refundedBilling"`
	}
	if err := httpx.DecodeOptionalJSON(w, r, &req); err != nil {
		return
	}
	task, err := endpoints.LogsUseCases.AdminRecoverTaskMedia(actor.Actor(), id, req.RefundedBilling)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, taskResponse{Task: endpoints.LogsUseCases.TaskSummaryForOutput(task)})
}

func (endpoints Endpoints) AdminBatchRecoverAPICallLogs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录或权限不足")
		return
	}
	var req struct {
		IDs []string `json:"ids"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	result, err := endpoints.LogsUseCases.AdminBatchQueryFailedVideoTasks(r.Context(), actor.Actor(), req.IDs)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

func analyticsQueryFromRequest(r *http.Request) adminapp.AnalyticsQuery {
	q := r.URL.Query()
	return adminapp.AnalyticsQuery{
		From:       q.Get("from"),
		To:         q.Get("to"),
		TZ:         q.Get("tz"),
		UserID:     q.Get("userId"),
		Model:      q.Get("model"),
		ChannelID:  q.Get("channelId"),
		Capability: q.Get("capability"),
	}
}

func (endpoints Endpoints) AdminSmsLogs(w http.ResponseWriter, r *http.Request) {
	items, total, err := endpoints.LogsUseCases.ListAdminSmsLogs(r.Context(), httpx.ParseQuery(r))
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, itemsTotalResponse[authdto.SmsSendRecord]{Items: items, Total: total})
}

func (endpoints Endpoints) AdminSmsStats(w http.ResponseWriter, r *http.Request) {
	day := r.URL.Query().Get("date")
	var (
		stats authdto.SmsSendStats
		err   error
	)
	if endpoints.LogsUseCases.AdminSmsStatsContext != nil {
		stats, err = endpoints.LogsUseCases.AdminSmsStatsContext(r.Context(), day)
	} else {
		stats, err = endpoints.LogsUseCases.AdminSmsStats(day)
	}
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, stats)
}

func (endpoints Endpoints) AdminLoginLogs(w http.ResponseWriter, r *http.Request) {
	items, total, err := endpoints.LogsUseCases.ListAdminLoginLogs(r.Context(), httpx.ParseQuery(r))
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, itemsTotalResponse[authdto.LoginLog]{Items: items, Total: total})
}

func (endpoints Endpoints) AdminRiskEvents(w http.ResponseWriter, r *http.Request) {
	items, total, err := endpoints.LogsUseCases.ListAdminRiskEvents(r.Context(), httpx.ParseQuery(r))
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, itemsTotalResponse[authdto.RiskEvent]{Items: items, Total: total})
}
