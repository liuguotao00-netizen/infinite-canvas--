package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"mfncanvas/internal/testutil/testdb"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
	"time"

	"mfncanvas/internal/modules/agent/application"
	agentdto "mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/userprincipal"
)

type handlerFakeToolPolicy struct {
	revision int64
	disabled []string
}

func (f *handlerFakeToolPolicy) ReadToolPolicy(context.Context) (agentdto.ToolPolicy, error) {
	return agentdto.ToolPolicy{Revision: f.revision, DisabledTools: append([]string(nil), f.disabled...)}, nil
}

func (f *handlerFakeToolPolicy) SaveToolPolicy(_ context.Context, _ string, expectedRevision int64, disabledTools []string) (agentdto.ToolPolicy, error) {
	if f.revision != expectedRevision {
		return agentdto.ToolPolicy{}, kernel.Conflict("Agent 工具配置已被其他管理员修改，请刷新后重新确认")
	}
	unique := map[string]bool{}
	normalized := make([]string, 0, len(disabledTools))
	for _, name := range disabledTools {
		if !unique[name] {
			unique[name] = true
			normalized = append(normalized, name)
		}
	}
	sort.Strings(normalized)
	f.revision++
	f.disabled = normalized
	return agentdto.ToolPolicy{Revision: f.revision, DisabledTools: append([]string(nil), f.disabled...)}, nil
}

func newAdminToolsEndpoints(t *testing.T, policy *handlerFakeToolPolicy, user userprincipal.AuthUser) Endpoints {
	t.Helper()
	db := testdb.OpenTestDB(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := application.NewService(db, application.Ports{
		Workspace:  application.WorkspacePorts{Canvas: handlerFakeCanvas{}},
		Media:      application.MediaPorts{Catalog: handlerFakeCatalog{}},
		Governance: application.GovernancePorts{ToolPolicy: policy},
	}, application.Config{InstanceID: "handler-admin-test"}, logger, nil)
	t.Cleanup(func() { svc.Close(time.Second) })
	return Endpoints{
		Runs:        svc,
		Actions:     svc,
		Works:       svc,
		Undo:        svc,
		AdminPolicy: svc,
		Memory:      svc.Memory(),
		UserFromContext: func(context.Context) (userprincipal.AuthUser, bool) {
			return user, true
		},
	}
}

func TestAdminToolsHandlerAuthGetAndValidation(t *testing.T) {
	policy := &handlerFakeToolPolicy{revision: 2, disabled: []string{"get_node"}}
	admin := userprincipal.AuthUser{ID: "admin-1", Role: userprincipal.UserRole("admin")}
	endpoints := newAdminToolsEndpoints(t, policy, admin)

	// 未登录 401。
	unauthorized := endpoints
	unauthorized.UserFromContext = nil
	rec := httptest.NewRecorder()
	unauthorized.AdminListTools(rec, httptest.NewRequest(http.MethodGet, "/api/admin/agent/tools", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthorized status = %d body=%s", rec.Code, rec.Body.String())
	}
	// 非管理员 403。
	normal := newAdminToolsEndpoints(t, policy, userprincipal.AuthUser{ID: "u1", Role: userprincipal.UserRole("user")})
	rec = httptest.NewRecorder()
	normal.AdminListTools(rec, httptest.NewRequest(http.MethodGet, "/api/admin/agent/tools", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin status = %d body=%s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	endpoints.AdminListTools(rec, httptest.NewRequest(http.MethodGet, "/api/admin/agent/tools", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("list status = %d body=%s", rec.Code, rec.Body.String())
	}
	if cc := rec.Header().Get("Cache-Control"); !strings.Contains(cc, "private") || !strings.Contains(cc, "no-store") {
		t.Fatalf("admin tools must disable caching: %q", cc)
	}
	var envelope struct {
		Code int `json:"code"`
		Data struct {
			Revision      int64                    `json:"revision"`
			DisabledTools []string                 `json:"disabledTools"`
			Tools         []agentdto.AdminToolItem `json:"tools"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil || envelope.Code != 0 {
		t.Fatalf("bad list response: err=%v body=%s", err, rec.Body.String())
	}
	if envelope.Data.Revision != 2 || len(envelope.Data.Tools) != 49 || len(envelope.Data.DisabledTools) != 1 {
		t.Fatalf("unexpected list payload: %+v", envelope.Data)
	}
	byName := map[string]agentdto.AdminToolItem{}
	for _, item := range envelope.Data.Tools {
		byName[item.Name] = item
	}
	if byName["get_node"].Enabled || !byName["read_skill_file"].Enabled || len(byName["read_skill_file"].Conditions) != 1 {
		t.Fatalf("unexpected tool item: get_node=%+v read_skill_file=%+v", byName["get_node"], byName["read_skill_file"])
	}

	// 字段缺失、未知字段、未知工具、超大请求体均应拒绝。
	badBodies := []string{
		`{"expectedRevision":2}`,
		`{"disabledTools":[]}`,
		`{"expectedRevision":0,"disabledTools":[]}`,
		`{"expectedRevision":2,"disabledTools":[],"unknown":true}`,
		`{"expectedRevision":2,"disabledTools":["hack_tool"]}`,
	}
	for _, body := range badBodies {
		rec = httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPut, "/api/admin/agent/tools", strings.NewReader(body))
		endpoints.AdminSaveToolPolicy(rec, req)
		if rec.Code < 400 || rec.Code >= 500 {
			t.Fatalf("body %s should reject 4xx, got %d %s", body, rec.Code, rec.Body.String())
		}
	}
	huge := fmt.Sprintf(`{"expectedRevision":2,"disabledTools":["%s"]}`, strings.Repeat("x", 20<<10))
	rec = httptest.NewRecorder()
	endpoints.AdminSaveToolPolicy(rec, httptest.NewRequest(http.MethodPut, "/api/admin/agent/tools", strings.NewReader(huge)))
	if rec.Code < 400 || rec.Code >= 500 {
		t.Fatalf("oversized body should reject, got %d", rec.Code)
	}

	// 保存成功并返回完整新视图。
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/api/admin/agent/tools", strings.NewReader(`{"expectedRevision":2,"disabledTools":["generate_image","get_node","generate_image"]}`))
	endpoints.AdminSaveToolPolicy(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("save status = %d body=%s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil || envelope.Data.Revision != 3 || len(envelope.Data.DisabledTools) != 2 {
		t.Fatalf("unexpected save payload: err=%v body=%s", err, rec.Body.String())
	}

	// 旧版本输出 409，不覆盖配置。
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPut, "/api/admin/agent/tools", strings.NewReader(`{"expectedRevision":2,"disabledTools":["get_node"]}`))
	endpoints.AdminSaveToolPolicy(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("stale revision should 409, got %d body=%s", rec.Code, rec.Body.String())
	}
	// 确认冲突请求未修改已有策略。
	rec = httptest.NewRecorder()
	endpoints.AdminListTools(rec, httptest.NewRequest(http.MethodGet, "/api/admin/agent/tools", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("reload after conflict failed: %d", rec.Code)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil || envelope.Data.Revision != 3 || len(envelope.Data.DisabledTools) != 2 {
		t.Fatalf("conflict changed policy: err=%v body=%s", err, rec.Body.String())
	}
}
