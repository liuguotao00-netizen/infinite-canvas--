package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"mfncanvas/internal/shared/userprincipal"
)

func decodeEnvelope(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode response: %v body=%s", err, rec.Body.String())
	}
	return payload
}

func asUser(endpoints Endpoints, id, role string) Endpoints {
	endpoints.UserFromContext = func(context.Context) (userprincipal.AuthUser, bool) {
		return userprincipal.AuthUser{ID: id, Role: userprincipal.UserRole(role)}, true
	}
	return endpoints
}

func TestMemoryHandlerLifecycleProfileAndAuth(t *testing.T) {
	_, endpoints := newHandlerTestService(t)
	userEndpoints := asUser(endpoints, "u1", "user")

	rec := httptest.NewRecorder()
	userEndpoints.GetMemory(rec, httptest.NewRequest(http.MethodGet, "/api/v1/agent/memory", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("get memory status=%d body=%s", rec.Code, rec.Body.String())
	}
	payload := decodeEnvelope(t, rec)
	data := payload["data"].(map[string]any)
	if data["mode"] != "auto" || data["capacity"] != float64(5000) {
		t.Fatalf("default memory payload wrong: %+v", data)
	}

	// 缺 entries 必须 400。
	rec = httptest.NewRecorder()
	userEndpoints.SaveMemory(rec, httptest.NewRequest(http.MethodPut, "/api/v1/agent/memory", strings.NewReader(`{"expectedRevision":1}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("missing entries should 400, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	userEndpoints.SaveMemory(rec, httptest.NewRequest(http.MethodPut, "/api/v1/agent/memory", strings.NewReader(`{"expectedRevision":1,"entries":[{"section":"user","text":"用户喜欢冷色调电影感"},{"section":"notes","text":"默认 16:9"}]}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("save memory status=%d body=%s", rec.Code, rec.Body.String())
	}
	payload = decodeEnvelope(t, rec)
	data = payload["data"].(map[string]any)
	if data["revision"] != float64(2) || len(data["entries"].([]any)) != 2 {
		t.Fatalf("save memory payload wrong: %+v", data)
	}
	// 过期 revision 409。
	rec = httptest.NewRecorder()
	userEndpoints.SaveMemory(rec, httptest.NewRequest(http.MethodPut, "/api/v1/agent/memory", strings.NewReader(`{"expectedRevision":1,"entries":[]}`)))
	if rec.Code != http.StatusConflict {
		t.Fatalf("stale revision should 409, got %d body=%s", rec.Code, rec.Body.String())
	}
	// 模式切换与校验。
	rec = httptest.NewRecorder()
	userEndpoints.UpdateMemorySettings(rec, httptest.NewRequest(http.MethodPatch, "/api/v1/agent/memory/settings", strings.NewReader(`{"mode":"review"}`)))
	if rec.Code != http.StatusOK || decodeEnvelope(t, rec)["data"].(map[string]any)["mode"] != "review" {
		t.Fatalf("update mode failed: %d body=%s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	userEndpoints.UpdateMemorySettings(rec, httptest.NewRequest(http.MethodPatch, "/api/v1/agent/memory/settings", strings.NewReader(`{"mode":"invalid"}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid mode should 400, got %d", rec.Code)
	}

	// 修订历史初始为空。
	rec = httptest.NewRecorder()
	userEndpoints.MemoryRevisions(rec, httptest.NewRequest(http.MethodGet, "/api/v1/agent/memory/revisions", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("revisions status=%d", rec.Code)
	}

	// Profile 用户层与画布层保存，canvas 归属由 CanvasPort 校验。
	rec = httptest.NewRecorder()
	userEndpoints.UpdateAgentProfile(rec, httptest.NewRequest(http.MethodPatch, "/api/v1/agent/profile", strings.NewReader(`{"scope":"user","content":"回答先给结论","expectedRevision":0}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("save user profile status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	userEndpoints.UpdateAgentProfile(rec, httptest.NewRequest(http.MethodPatch, "/api/v1/agent/profile", strings.NewReader(`{"scope":"canvas","canvasId":"p1","content":"16:9 横版","expectedRevision":0}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("save canvas profile status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	userEndpoints.UpdateAgentProfile(rec, httptest.NewRequest(http.MethodPatch, "/api/v1/agent/profile", strings.NewReader(`{"scope":"user","content":"覆盖","expectedRevision":0}`)))
	if rec.Code != http.StatusConflict {
		t.Fatalf("stale profile should 409, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	userEndpoints.AgentProfile(rec, httptest.NewRequest(http.MethodGet, "/api/v1/agent/profile?canvasId=p1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("get profile status=%d", rec.Code)
	}
	profileData := decodeEnvelope(t, rec)["data"].(map[string]any)
	if len(profileData["layers"].([]any)) != 2 {
		t.Fatalf("profile layers wrong: %+v", profileData)
	}

	// 未登录 401；后台只读接口非管理员 403、管理员 200。
	unauth := endpoints
	unauth.UserFromContext = nil
	rec = httptest.NewRecorder()
	unauth.GetMemory(rec, httptest.NewRequest(http.MethodGet, "/api/v1/agent/memory", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauth status=%d", rec.Code)
	}
	rec = httptest.NewRecorder()
	userEndpoints.AdminMemoryDocuments(rec, httptest.NewRequest(http.MethodGet, "/api/admin/agent/memory-documents?userId=u1", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin memory admin status=%d", rec.Code)
	}
	adminEndpoints := asUser(endpoints, "admin-1", "admin")
	rec = httptest.NewRecorder()
	adminEndpoints.AdminMemoryDocuments(rec, httptest.NewRequest(http.MethodGet, "/api/admin/agent/memory-documents?userId=u1&page=1&pageSize=10", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("admin memory documents status=%d body=%s", rec.Code, rec.Body.String())
	}
	adminData := decodeEnvelope(t, rec)["data"].(map[string]any)
	docs := adminData["documents"].([]any)
	if len(docs) != 1 || len(docs[0].(map[string]any)["profiles"].([]any)) != 2 ||
		adminData["total"] != float64(1) || adminData["page"] != float64(1) || adminData["pageSize"] != float64(10) {
		t.Fatalf("admin documents payload wrong: %+v", adminData)
	}

	// 再新增两位用户记忆，验证全量服务端分页 page/pageSize/total。
	for _, uid := range []string{"u2", "u3"} {
		ue := asUser(endpoints, uid, "user")
		r := httptest.NewRecorder()
		ue.SaveMemory(r, httptest.NewRequest(http.MethodPut, "/api/v1/agent/memory", strings.NewReader(`{"expectedRevision":1,"entries":[{"section":"notes","text":"偏好记录"}]}`)))
		if r.Code != http.StatusOK {
			t.Fatalf("seed memory for %s failed: %d %s", uid, r.Code, r.Body.String())
		}
	}
	rec = httptest.NewRecorder()
	adminEndpoints.AdminMemoryDocuments(rec, httptest.NewRequest(http.MethodGet, "/api/admin/agent/memory-documents?page=1&pageSize=2", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("page 1 status=%d body=%s", rec.Code, rec.Body.String())
	}
	page1 := decodeEnvelope(t, rec)["data"].(map[string]any)
	if page1["total"] != float64(3) || page1["page"] != float64(1) || page1["pageSize"] != float64(2) || len(page1["documents"].([]any)) != 2 {
		t.Fatalf("page 1 wrong: %+v", page1)
	}
	rec = httptest.NewRecorder()
	adminEndpoints.AdminMemoryDocuments(rec, httptest.NewRequest(http.MethodGet, "/api/admin/agent/memory-documents?page=2&pageSize=2", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("page 2 status=%d body=%s", rec.Code, rec.Body.String())
	}
	page2 := decodeEnvelope(t, rec)["data"].(map[string]any)
	if page2["total"] != float64(3) || page2["page"] != float64(2) || page2["pageSize"] != float64(2) || len(page2["documents"].([]any)) != 1 {
		t.Fatalf("page 2 wrong: %+v", page2)
	}

	// 按画布记忆治理三开关与记忆候选卡 HTTP 端点闭环验证。
	rec = httptest.NewRecorder()
	userEndpoints.CanvasMemorySettings(rec, httptest.NewRequest(http.MethodGet, "/api/v1/agent/memory/canvas-settings?canvasId=p1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("get canvas memory settings status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	userEndpoints.UpdateCanvasMemorySettings(rec, httptest.NewRequest(http.MethodPatch, "/api/v1/agent/memory/canvas-settings", strings.NewReader(`{"canvasId":"p1","crossCanvasRecallEnabled":false}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("patch canvas memory settings status=%d body=%s", rec.Code, rec.Body.String())
	}
	settingsData := decodeEnvelope(t, rec)["data"].(map[string]any)
	if settingsData["crossCanvasRecallEnabled"] != false || settingsData["candidateCardsEnabled"] != true {
		t.Fatalf("unexpected patched canvas settings: %+v", settingsData)
	}
	rec = httptest.NewRecorder()
	userEndpoints.MemoryCandidates(rec, httptest.NewRequest(http.MethodGet, "/api/v1/agent/memory/candidates?canvasId=p1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("get memory candidates status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	userEndpoints.DecideMemoryCandidates(rec, httptest.NewRequest(http.MethodPost, "/api/v1/agent/memory/candidates/decide", strings.NewReader(`{"canvasId":"p1","action":"dismiss"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("dismiss memory candidates status=%d body=%s", rec.Code, rec.Body.String())
	}
}
