package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	channelssvc "mfncanvas/internal/modules/channels/service"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/userprincipal"
)

func TestAdminChannelsHTTPHandlersAndConflictStatus(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Microsecond)
	endpoints := Endpoints{
		UserFromContext: func(context.Context) (AuthUser, bool) {
			return userprincipal.AuthUser{ID: "admin-1", Username: "admin", Role: "admin"}, true
		},
		AdminChannelModelsUseCases: AdminChannelModelsUseCases{
			AdminListChannels: func(actor userprincipal.Actor) ([]channelssvc.AdminChannelView, error) {
				return []channelssvc.AdminChannelView{{ID: "ch-1", Name: "主渠道", HasAPIKey: true, UpdatedAt: now}}, nil
			},
			AdminUpdateChannel: func(actor userprincipal.Actor, id string, input channelssvc.AdminChannelUpdateInput) (channelssvc.AdminChannelView, error) {
				return channelssvc.AdminChannelView{}, kernel.NewBusinessError(kernel.ReasonConflict, "该渠道已被其他管理员修改，请刷新后重试")
			},
			AdminModelGroupOrder: func(actor userprincipal.Actor) (channelssvc.ModelGroupOrderConfig, error) {
				return channelssvc.ModelGroupOrderConfig{ModelGroupOrder: []string{"A"}, DisplayGroupOrder: []string{"B"}}, nil
			},
			SaveAdminDisplayGroupOrder: func(actor userprincipal.Actor, order []string) (channelssvc.ModelGroupOrderConfig, error) {
				return channelssvc.ModelGroupOrderConfig{ModelGroupOrder: []string{"A"}, DisplayGroupOrder: order}, nil
			},
		},
	}

	// GET /api/admin/channels
	rec := httptest.NewRecorder()
	endpoints.AdminListChannels(rec, httptest.NewRequest(http.MethodGet, "/api/admin/channels", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"hasApiKey":true`) {
		t.Fatalf("list channels status=%d body=%s", rec.Code, rec.Body.String())
	}

	// PATCH /api/admin/channels/:id 返回 409 conflict
	patchRec := httptest.NewRecorder()
	patchReq := httptest.NewRequest(http.MethodPatch, "/api/admin/channels/ch-1", strings.NewReader(`{"expectedUpdatedAt":"`+now.Format(time.RFC3339Nano)+`","name":"改名"}`))
	endpoints.AdminUpdateChannel(patchRec, patchReq, "ch-1")
	if patchRec.Code != http.StatusConflict || !strings.Contains(patchRec.Body.String(), `"reason":"conflict"`) {
		t.Fatalf("expected 409 conflict, got status=%d body=%s", patchRec.Code, patchRec.Body.String())
	}

	// PUT /api/admin/channels/display-group-order
	orderRec := httptest.NewRecorder()
	orderReq := httptest.NewRequest(http.MethodPut, "/api/admin/channels/display-group-order", strings.NewReader(`{"order":["GPT","Flux"]}`))
	endpoints.AdminSaveDisplayGroupOrder(orderRec, orderReq)
	if orderRec.Code != http.StatusOK || !strings.Contains(orderRec.Body.String(), `"displayGroupOrder":["GPT","Flux"]`) {
		t.Fatalf("save display group order status=%d body=%s", orderRec.Code, orderRec.Body.String())
	}
}
