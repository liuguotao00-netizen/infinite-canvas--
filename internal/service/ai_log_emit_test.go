package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"mfncanvas/internal/generation"
	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

func TestEmitAICallLogUsesContextMetaAndSaves(t *testing.T) {
	db := openAdmissionTestDB(t)
	user := model.User{ID: "u-log", Username: "tester", Role: model.UserRoleUser, Status: model.UserStatusActive}
	if err := db.Where("id = ?", user.ID).FirstOrCreate(&user).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Where("task_id = ?", "task-log").Delete(&model.AICallLog{}).Error; err != nil {
		t.Fatal(err)
	}
	ctx := withAICallLogMeta(context.Background(), AICallLogMeta{
		UserID:          "u-log",
		UserDisplayName: "tester",
		TaskID:          "task-log",
		BillingOrderID:  "order-log",
		ChannelID:       "channel-log",
		ChannelName:     "测试渠道",
		Model:           "demo-model",
		Capability:      "image",
		Credits:         1.5,
	})
	ctx = withProviderRequestKind(ctx, model.AICallRequestKindCreate)
	billable := false
	EmitAICallLog(ctx, AICallLogInput{
		Endpoint:     "/images/generations",
		Method:       http.MethodPost,
		StatusCode:   200,
		DurationMs:   12,
		RequestBody:  `{"prompt":"hi"}`,
		ResponseBody: `{"data":[]}`,
		Billable:     &billable,
	})
	list, err := ListAICallLogs(model.Query{Keyword: "task-log", Page: 1, PageSize: 10})
	if err != nil {
		t.Fatal(err)
	}
	if list.Total != 1 || len(list.Items) != 1 {
		t.Fatalf("total=%d items=%+v", list.Total, list.Items)
	}
	item := list.Items[0]
	if item.UserID != "u-log" || item.UserDisplayName != "tester" || item.TaskID != "task-log" || item.BillingOrderID != "order-log" {
		t.Fatalf("meta not applied: %+v", item)
	}
	if item.ChannelName != "测试渠道" || item.Model != "demo-model" || item.Capability != "image" || item.RequestKind != "create" {
		t.Fatalf("fields mismatch: %+v", item)
	}
	if item.Billable || item.Credits != 1.5 {
		t.Fatalf("billable/credits mismatch: %+v", item)
	}
}

func TestHandwrittenOutboundWritesLog(t *testing.T) {
	t.Setenv("CANVAS_ALLOW_PRIVATE_UPSTREAMS", "true")
	db := openAdmissionTestDB(t)
	if err := db.Where("task_id = ?", "task-hand").Delete(&model.AICallLog{}).Error; err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer server.Close()

	ctx := withAICallLogMeta(context.Background(), AICallLogMeta{
		UserID: "u-hand", TaskID: "task-hand", ChannelID: "c-hand", ChannelName: "手写渠道", Model: "hand-model", Capability: "image",
	})
	var target map[string]any
	cfg := generation.Config{BaseURL: server.URL, APIKey: "test-key"}
	if err := postJSON(ctx, cfg, "/images/generations", map[string]any{"prompt": "test"}, &target); err != nil {
		t.Fatal(err)
	}
	list, err := ListAICallLogs(model.Query{Keyword: "task-hand", Page: 1, PageSize: 10})
	if err != nil {
		t.Fatal(err)
	}
	if list.Total != 1 || len(list.Items) != 1 {
		t.Fatalf("total=%d items=%+v", list.Total, list.Items)
	}
	item := list.Items[0]
	if item.Endpoint != "/v1/images/generations" || item.Method != http.MethodPost || item.StatusCode != 200 {
		t.Fatalf("outbound log mismatch: %+v", item)
	}
	if item.RequestKind != model.AICallRequestKindCreate || !strings.Contains(item.RequestBody, "test") {
		t.Fatalf("request log mismatch: %+v", item)
	}
}

func TestHandwrittenOutboundFailureLogs(t *testing.T) {
	t.Setenv("CANVAS_ALLOW_PRIVATE_UPSTREAMS", "true")
	db := openAdmissionTestDB(t)
	if err := db.Where("task_id = ?", "task-fail").Delete(&model.AICallLog{}).Error; err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":{"message":"bad key"}}`, http.StatusUnauthorized)
	}))
	defer server.Close()

	ctx := withAICallLogMeta(context.Background(), AICallLogMeta{UserID: "u-fail", TaskID: "task-fail", ChannelID: "c-fail", Model: "fail-model", Capability: "video"})
	var target map[string]any
	cfg := generation.Config{BaseURL: server.URL, APIKey: "test-key"}
	if err := postJSON(ctx, cfg, "/videos", map[string]any{"model": "fail-model"}, &target); err == nil {
		t.Fatal("expected error")
	}
	list, err := ListAICallLogs(model.Query{Keyword: "task-fail", Page: 1, PageSize: 10})
	if err != nil {
		t.Fatal(err)
	}
	if list.Total != 1 || len(list.Items) != 1 {
		t.Fatalf("total=%d items=%+v", list.Total, list.Items)
	}
	item := list.Items[0]
	if !item.Failed || item.StatusCode != http.StatusUnauthorized || item.Status != model.AICallStatusFailed || item.Error == "" {
		t.Fatalf("failure log mismatch: %+v", item)
	}
}

var _ = repository.DB
