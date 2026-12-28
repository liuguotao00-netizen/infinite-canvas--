package logs

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	logsdto "mfncanvas/internal/modules/logs/dto"
	logssvc "mfncanvas/internal/modules/logs/service"
	"mfncanvas/internal/platform/kernel"
	userprincipal "mfncanvas/internal/shared/userprincipal"
)

func TestClientDiagnosticHandlersHTTPContracts(t *testing.T) {
	actorUser := userprincipal.AuthUser{ID: "u-http-1", Username: "tester", Role: "admin"}
	var capturedReq logsdto.CreateClientDiagnosticReportRequest
	var capturedFilter logsdto.ClientDiagnosticReportFilter
	var capturedRetention int

	ep := Endpoints{
		UserFromContext: func(context.Context) (userprincipal.AuthUser, bool) {
			return actorUser, true
		},
		ClientDiagnosticUseCases: ClientDiagnosticUseCases{
			CreateClientDiagnosticReport: func(_ context.Context, _ userprincipal.Actor, req logsdto.CreateClientDiagnosticReportRequest) (*logsdto.CreateClientDiagnosticReportResult, error) {
				capturedReq = req
				return &logsdto.CreateClientDiagnosticReportResult{
					ID:          "diag_test_1",
					Fingerprint: "0123456789abcdef",
					CreatedAt:   time.Date(2026, 4, 1, 10, 0, 0, 0, time.UTC),
				}, nil
			},
			ListClientDiagnosticReports: func(_ context.Context, _ userprincipal.Actor, filter logsdto.ClientDiagnosticReportFilter) (*logsdto.ClientDiagnosticReportPage, error) {
				capturedFilter = filter
				return &logsdto.ClientDiagnosticReportPage{Items: []logsdto.ClientDiagnosticReportSummary{}, Total: 0, Page: 1, PageSize: 20}, nil
			},
			GetClientDiagnosticReport: func(_ context.Context, _ userprincipal.Actor, id string) (*logsdto.ClientDiagnosticReportDetail, error) {
				if id == "missing" {
					return nil, kernel.NewBusinessError(kernel.ReasonNotFound, "诊断报告不存在")
				}
				return &logsdto.ClientDiagnosticReportDetail{ID: id, Fingerprint: "0123456789abcdef"}, nil
			},
			CleanupClientDiagnosticReports: func(_ context.Context, _ userprincipal.Actor, retentionDays int) (*logsdto.DeleteClientDiagnosticReportsResult, error) {
				capturedRetention = retentionDays
				return &logsdto.DeleteClientDiagnosticReportsResult{RetentionDays: retentionDays, Removed: 4}, nil
			},
		},
	}

	// 1. 超过 64 KiB 的上报请求体必须被 DecodeJSONWithLimit 拒绝返回 400。
	oversizeBody := `{"summary":"` + strings.Repeat("a", logssvc.MaxClientDiagnosticPayloadBytes+128) + `"}`
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/diagnostics/client-reports", strings.NewReader(oversizeBody))
	ep.CreateClientDiagnosticReport(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("oversize body status = %d, want 400 body=%s", rec.Code, rec.Body.String())
	}

	// 2. 正常上报返回 HTTP 201 + 标准信封，且空 userAgent 自动回填请求头 User-Agent。
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/diagnostics/client-reports", strings.NewReader(`{"projectId":"p-1","route":"/canvas/p-1","summary":"boom","events":[]}`))
	req.Header.Set("User-Agent", "CanvasBrowser/1.0")
	ep.CreateClientDiagnosticReport(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, want 201 body=%s", rec.Code, rec.Body.String())
	}
	if capturedReq.UserAgent != "CanvasBrowser/1.0" || capturedReq.ProjectID != "p-1" {
		t.Fatalf("unexpected captured req: %+v", capturedReq)
	}
	var createEnv struct {
		Code int                                        `json:"code"`
		Data logsdto.CreateClientDiagnosticReportResult `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &createEnv); err != nil || createEnv.Code != 0 || createEnv.Data.ID != "diag_test_1" {
		t.Fatalf("unexpected create response: %s", rec.Body.String())
	}

	// 3. 管理端列表筛选参数解析。
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/admin/client-diagnostics?keyword=crash&userId=u1&projectId=p1&fingerprint=abcdef0123456789&from=2026-04-01&to=2026-04-02&page=2&pageSize=30", nil)
	ep.AdminListClientDiagnosticReports(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("list status = %d, want 200 body=%s", rec.Code, rec.Body.String())
	}
	if capturedFilter.Keyword != "crash" || capturedFilter.Fingerprint != "abcdef0123456789" || capturedFilter.Page != 2 || capturedFilter.PageSize != 30 || capturedFilter.From.IsZero() || capturedFilter.To.IsZero() {
		t.Fatalf("unexpected parsed filter: %+v", capturedFilter)
	}

	// 4. 管理端详情不存在返回 404。
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/admin/client-diagnostics/missing", nil)
	ep.AdminGetClientDiagnosticReport(rec, req, "missing")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing detail status = %d, want 404 body=%s", rec.Code, rec.Body.String())
	}

	// 5. 管理端清理支持 JSON body 与默认 7 天。
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodDelete, "/api/admin/client-diagnostics", strings.NewReader(`{"retentionDays":0}`))
	ep.AdminCleanupClientDiagnosticReports(rec, req)
	if rec.Code != http.StatusOK || capturedRetention != 0 {
		t.Fatalf("cleanup(body=0) status=%d retention=%d body=%s", rec.Code, capturedRetention, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodDelete, "/api/admin/client-diagnostics", nil)
	ep.AdminCleanupClientDiagnosticReports(rec, req)
	if rec.Code != http.StatusOK || capturedRetention != logssvc.DefaultClientDiagnosticRetentionDays {
		t.Fatalf("cleanup(default) status=%d retention=%d body=%s", rec.Code, capturedRetention, rec.Body.String())
	}
}
