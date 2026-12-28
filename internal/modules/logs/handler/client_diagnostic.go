package logs

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	logsdto "mfncanvas/internal/modules/logs/dto"
	logssvc "mfncanvas/internal/modules/logs/service"
	"mfncanvas/internal/platform/httpx"
	"mfncanvas/internal/platform/kernel"
	userprincipal "mfncanvas/internal/shared/userprincipal"
)

func (endpoints Endpoints) requireActor(w http.ResponseWriter, r *http.Request) (userprincipal.Actor, bool) {
	if endpoints.UserFromContext == nil {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录或权限不足")
		return userprincipal.Actor{}, false
	}
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录或权限不足")
		return userprincipal.Actor{}, false
	}
	return user.Actor(), true
}

// CreateClientDiagnosticReport 接收已登录用户上报的客户端诊断报告（严格 64 KiB 体积上限）。
func (endpoints Endpoints) CreateClientDiagnosticReport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	actor, ok := endpoints.requireActor(w, r)
	if !ok {
		return
	}
	if endpoints.ClientDiagnosticUseCases.CreateClientDiagnosticReport == nil {
		httpx.FailWithStatus(w, http.StatusServiceUnavailable, "客户端诊断服务未初始化")
		return
	}
	var req logsdto.CreateClientDiagnosticReportRequest
	if err := httpx.DecodeJSONWithLimit(w, r, &req, logssvc.MaxClientDiagnosticPayloadBytes); err != nil {
		return
	}
	if strings.TrimSpace(req.UserAgent) == "" {
		req.UserAgent = r.UserAgent()
	}
	result, err := endpoints.ClientDiagnosticUseCases.CreateClientDiagnosticReport(r.Context(), actor, req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.WriteJSONWithStatus(w, http.StatusCreated, httpx.Response{
		Code: kernel.CodeOK,
		Data: result,
		Msg:  "ok",
	})
}

// AdminListClientDiagnosticReports 管理端分页查询客户端诊断列表。
func (endpoints Endpoints) AdminListClientDiagnosticReports(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	actor, ok := endpoints.requireActor(w, r)
	if !ok {
		return
	}
	if endpoints.ClientDiagnosticUseCases.ListClientDiagnosticReports == nil {
		httpx.FailWithStatus(w, http.StatusServiceUnavailable, "客户端诊断服务未初始化")
		return
	}
	filter, err := parseClientDiagnosticFilter(r)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	page, err := endpoints.ClientDiagnosticUseCases.ListClientDiagnosticReports(r.Context(), actor, filter)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, page)
}

// AdminGetClientDiagnosticReport 管理端查看单条客户端诊断完整详情。
func (endpoints Endpoints) AdminGetClientDiagnosticReport(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodGet {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	actor, ok := endpoints.requireActor(w, r)
	if !ok {
		return
	}
	if endpoints.ClientDiagnosticUseCases.GetClientDiagnosticReport == nil {
		httpx.FailWithStatus(w, http.StatusServiceUnavailable, "客户端诊断服务未初始化")
		return
	}
	detail, err := endpoints.ClientDiagnosticUseCases.GetClientDiagnosticReport(r.Context(), actor, id)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, detail)
}

// AdminCleanupClientDiagnosticReports 管理端按保留天数手动清理客户端诊断报告。
func (endpoints Endpoints) AdminCleanupClientDiagnosticReports(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	actor, ok := endpoints.requireActor(w, r)
	if !ok {
		return
	}
	if endpoints.ClientDiagnosticUseCases.CleanupClientDiagnosticReports == nil {
		httpx.FailWithStatus(w, http.StatusServiceUnavailable, "客户端诊断服务未初始化")
		return
	}
	retentionDays, err := parseClientDiagnosticRetentionDays(w, r)
	if err != nil {
		return
	}
	result, err := endpoints.ClientDiagnosticUseCases.CleanupClientDiagnosticReports(r.Context(), actor, retentionDays)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

func parseClientDiagnosticFilter(r *http.Request) (logsdto.ClientDiagnosticReportFilter, error) {
	q := r.URL.Query()
	loc := time.UTC
	if tz := strings.TrimSpace(q.Get("tz")); tz != "" {
		parsedLoc, err := time.LoadLocation(tz)
		if err != nil {
			return logsdto.ClientDiagnosticReportFilter{}, kernel.BadRequest("tz 时区格式非法")
		}
		loc = parsedLoc
	}
	from, err := parseDiagnosticTimeBound("from", q.Get("from"), false, loc)
	if err != nil {
		return logsdto.ClientDiagnosticReportFilter{}, err
	}
	to, err := parseDiagnosticTimeBound("to", q.Get("to"), true, loc)
	if err != nil {
		return logsdto.ClientDiagnosticReportFilter{}, err
	}
	page, _ := strconv.Atoi(strings.TrimSpace(q.Get("page")))
	pageSize, _ := strconv.Atoi(strings.TrimSpace(q.Get("pageSize")))
	return logsdto.ClientDiagnosticReportFilter{
		Keyword:     strings.TrimSpace(q.Get("keyword")),
		UserID:      strings.TrimSpace(q.Get("userId")),
		ProjectID:   strings.TrimSpace(q.Get("projectId")),
		Fingerprint: strings.TrimSpace(q.Get("fingerprint")),
		From:        from,
		To:          to,
		Page:        page,
		PageSize:    pageSize,
	}, nil
}

func parseDiagnosticTimeBound(field, raw string, endOfDay bool, loc *time.Location) (time.Time, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return time.Time{}, nil
	}
	if parsed, err := time.Parse(time.RFC3339Nano, trimmed); err == nil {
		return parsed.UTC(), nil
	}
	if parsed, err := time.ParseInLocation("2006-01-02", trimmed, loc); err == nil {
		if endOfDay {
			parsed = parsed.Add(24*time.Hour - time.Nanosecond)
		}
		return parsed.UTC(), nil
	}
	return time.Time{}, kernel.BadRequest(field + " 时间格式非法，请使用 RFC3339 或 YYYY-MM-DD")
}

func parseClientDiagnosticRetentionDays(w http.ResponseWriter, r *http.Request) (int, error) {
	q := r.URL.Query()
	raw := strings.TrimSpace(q.Get("retentionDays"))
	if raw == "" {
		raw = strings.TrimSpace(q.Get("olderThanDays"))
	}
	if raw != "" {
		days, err := strconv.Atoi(raw)
		if err != nil {
			appErr := kernel.BadRequest("retentionDays 必须为整数")
			httpx.FailError(w, appErr)
			return 0, appErr
		}
		return days, nil
	}
	var body logsdto.DeleteClientDiagnosticReportsRequest
	if err := httpx.DecodeOptionalJSON(w, r, &body); err != nil {
		return 0, err
	}
	if body.RetentionDays != nil {
		return *body.RetentionDays, nil
	}
	return logssvc.DefaultClientDiagnosticRetentionDays, nil
}
