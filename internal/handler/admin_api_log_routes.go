package handler

import (
	"mfncanvas/internal/service/analytics"
	"net/http"
	"strconv"
	"strings"
	"time"

	"mfncanvas/internal/service"
)

func AdminAPICallLogs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	pageSize, _ := strconv.Atoi(r.URL.Query().Get("pageSize"))
	result, err := service.AdminAPICallLogs(actor, service.APICallLogQuery{
		AnalyticsQuery: analyticsQueryFromRequest(r),
		RecordType:     r.URL.Query().Get("recordType"),
		Keyword:        r.URL.Query().Get("keyword"),
		Status:         r.URL.Query().Get("status"),
		Page:           page,
		PageSize:       pageSize,
	})
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func AdminAPICallLog(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodGet {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	logItem, err := service.AdminAPICallLog(actor, id)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, adminAPICallLogResponse{Log: logItem})
}

func AdminAPICallLogMedia(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	resource, err := service.AdminAPICallLogMediaResource(actor, id)
	if err != nil {
		FailError(w, err)
		return
	}
	writeResourceFile(w, r, *resource, "private, no-cache")
}

func AdminAPICallLogReferenceMedia(w http.ResponseWriter, r *http.Request, id, refID string) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	resource, err := service.PrepareAdminAPICallLogReferenceDelivery(actor, id, refID)
	if err != nil {
		FailError(w, err)
		return
	}
	writeResourceFile(w, r, *resource, "private, no-store")
}

func AdminAPICallLogsCSV(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	selectedIDs := []string(nil)
	if value := strings.TrimSpace(r.URL.Query().Get("ids")); value != "" {
		for _, part := range strings.Split(value, ",") {
			selectedIDs = append(selectedIDs, strings.TrimSpace(part))
		}
	}
	data, err := service.AdminAPICallLogsCSV(actor, service.APICallLogQuery{
		AnalyticsQuery: analyticsQueryFromRequest(r),
		RecordType:     r.URL.Query().Get("recordType"),
		Keyword:        r.URL.Query().Get("keyword"),
		Status:         r.URL.Query().Get("status"),
		IDs:            selectedIDs,
	})
	if err != nil {
		FailError(w, err)
		return
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", "attachment; filename=api-calls-"+time.Now().UTC().Format("20060102-150405")+".csv")
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	_, _ = w.Write(data)
}

func AdminDeleteAPICallLogs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	days, _ := strconv.Atoi(r.URL.Query().Get("olderThanDays"))
	removed, err := service.AdminDeleteAPICallLogs(actor, days)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, apiLogCleanupResponse{Removed: removed})
}

func AdminQueryAPICallLogTask(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPost {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	var req struct {
		ProviderRequestID string `json:"providerRequestId"`
		Charge            bool   `json:"charge"`
	}
	if err := decodeJSONBody(r, &req, true); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	result, err := service.AdminQueryFailedVideoTask(r.Context(), actor, id, req.ProviderRequestID, req.Charge)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func AdminRecoverAPICallLogVideoByURL(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPost {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	var req struct {
		URL               string `json:"url"`
		ProviderRequestID string `json:"providerRequestId"`
		Charge            bool   `json:"charge"`
	}
	if err := decodeJSONBody(r, &req, false); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	result, err := service.AdminRecoverVideoByURL(r.Context(), actor, id, req.URL, req.ProviderRequestID, req.Charge)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func AdminRecoverAPICallLogMedia(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPost {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	var req struct {
		RefundedBilling string `json:"refundedBilling"`
	}
	if err := decodeJSONBody(r, &req, true); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	task, err := service.AdminRecoverTaskMedia(actor, id, req.RefundedBilling)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, taskResponse{Task: service.TaskSummaryForOutput(task)})
}

func AdminBatchRecoverAPICallLogs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	var req struct {
		IDs []string `json:"ids"`
	}
	if err := decodeJSONBody(r, &req, false); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	result, err := service.AdminBatchQueryFailedVideoTasks(r.Context(), actor, req.IDs)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func analyticsQueryFromRequest(r *http.Request) analytics.Query {
	q := r.URL.Query()
	return analytics.Query{
		From:       q.Get("from"),
		To:         q.Get("to"),
		TZ:         q.Get("tz"),
		UserID:     q.Get("userId"),
		Model:      q.Get("model"),
		ChannelID:  q.Get("channelId"),
		Capability: q.Get("capability"),
	}
}
