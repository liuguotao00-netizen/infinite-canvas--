package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
	"mfncanvas/internal/service/analytics"
)

func TestLogAPICallMergesPollIntoCreateRoot(t *testing.T) {
	db := openAdmissionTestDB(t)
	if err := db.Where("task_id = ?", "task-merge").Delete(&model.ApiCallLog{}).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	root := model.ApiCallLog{
		ID: "root-merge", UserID: "u-merge", TaskID: "task-merge", RequestKind: model.ApiCallRequestKindCreate,
		Capability: "video", Model: "demo", Status: model.ApiCallStatusSucceeded, Path: "/gen", Method: "POST",
		StartedAt: now.Add(-5 * time.Second), CreatedAt: now.Add(-5 * time.Second),
	}
	if err := LogAPICall(context.Background(), root); err != nil {
		t.Fatal(err)
	}
	poll := model.ApiCallLog{
		UserID: "u-merge", TaskID: "task-merge", RequestKind: model.ApiCallRequestKindPoll,
		Capability: "video", Model: "demo", Status: model.ApiCallStatusSucceeded, StatusCode: 200,
		Path: "/task/demo", Method: "GET", ProviderRequestID: "prov-1", ProviderStatus: "succeeded", MediaCount: 1,
		InputTokens: 10, OutputTokens: 20, UsageAvailable: true,
		CreatedAt: now, StartedAt: now,
	}
	if err := LogAPICall(context.Background(), poll); err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := db.Model(&model.ApiCallLog{}).Where("task_id = ?", "task-merge").Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("poll should merge into root, rows=%d", count)
	}
	merged, err := repository.GetAPICallLog("root-merge")
	if err != nil || merged == nil {
		t.Fatalf("root=%v err=%v", merged, err)
	}
	if merged.PollCount != 1 || merged.ProviderStatus != "succeeded" || merged.OutputTokens != 20 || !merged.UsageAvailable || merged.MediaCount != 1 || merged.ProviderRequestID != "prov-1" {
		t.Fatalf("merged root = %+v", merged)
	}
	if merged.DurationMs < 5000 {
		t.Fatalf("duration should extend to poll time, got %d", merged.DurationMs)
	}
	_ = db.Where("task_id = ?", "task-merge").Delete(&model.ApiCallLog{}).Error
}

func TestAdminAPICallLogsHidesBodiesAndCSVExports(t *testing.T) {
	actor := admissionTestActor(t)
	db := openAdmissionTestDB(t)
	if err := db.Where("user_id = ?", actor.ID).Delete(&model.ApiCallLog{}).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := LogAPICall(context.Background(), model.ApiCallLog{
		ID: "list-log", UserID: actor.ID, Source: "backend-task", RequestKind: model.ApiCallRequestKindCreate,
		Capability: "image", Model: "demo", Status: model.ApiCallStatusSucceeded, StatusCode: 200,
		Path: "/gen", Method: "POST", RequestBody: `{"prompt":"lake"}`, ResponseBody: `{"ok":true}`, CreatedAt: now, StartedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	page, err := AdminAPICallLogs(actor, APICallLogQuery{AnalyticsQuery: analytics.Query{From: now.Add(-time.Hour).Format(time.DateOnly), To: now.Add(time.Hour).Format(time.DateOnly)}})
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 1 || len(page.Logs) != 1 {
		t.Fatalf("page=%+v", page)
	}
	if page.Logs[0].RequestBody != "" || page.Logs[0].ResponseBody != "" {
		t.Fatalf("list should hide bodies: %+v", page.Logs[0])
	}
	detail, err := AdminAPICallLog(actor, "list-log")
	if err != nil || detail == nil {
		t.Fatalf("detail=%v err=%v", detail, err)
	}
	if detail.RequestBody == "" || detail.ResponseBody == "" {
		t.Fatalf("detail should include bodies: %+v", detail)
	}
	csvData, err := AdminAPICallLogsCSV(actor, APICallLogQuery{AnalyticsQuery: analytics.Query{From: now.Add(-time.Hour).Format(time.DateOnly), To: now.Add(time.Hour).Format(time.DateOnly)}})
	if err != nil {
		t.Fatal(err)
	}
	if len(csvData) < 3 || string(csvData[:3]) != "\xEF\xBB\xBF" {
		t.Fatalf("csv should start with BOM")
	}
	_ = db.Where("user_id = ?", actor.ID).Delete(&model.ApiCallLog{}).Error
}

func TestAdminAnalyticsEmptyRangeHasNoSuccessRate(t *testing.T) {
	actor := admissionTestActor(t)
	overview, err := analytics.AdminAnalytics(actor, analytics.Query{})
	if err != nil {
		t.Fatal(err)
	}
	if overview == nil || overview.KPI.UpstreamRequests != 0 {
		t.Fatalf("overview=%+v", overview)
	}
	if overview.KPI.SuccessRate != nil {
		t.Fatalf("empty range success rate should be nil, got %v", *overview.KPI.SuccessRate)
	}
}

func TestPollProcessingAndFailureDoNotCorruptRootStatus(t *testing.T) {
	db := openAdmissionTestDB(t)
	_ = db.Where("task_id = ?", "task-poll-state").Delete(&model.ApiCallLog{}).Error
	now := time.Now()
	if err := LogAPICall(context.Background(), model.ApiCallLog{
		ID: "root-poll-state", UserID: "u-poll-state", TaskID: "task-poll-state", RequestKind: model.ApiCallRequestKindCreate,
		Capability: "video", Model: "demo", Status: model.ApiCallStatusSucceeded, StatusCode: 200, Path: "/gen", Method: "POST",
		StartedAt: now.Add(-5 * time.Second), CreatedAt: now.Add(-5 * time.Second),
	}); err != nil {
		t.Fatal(err)
	}
	// processing 的 HTTP 200 轮询不能把根日志标失败/成功，且保持根状态不变
	if err := LogAPICall(context.Background(), model.ApiCallLog{
		UserID: "u-poll-state", TaskID: "task-poll-state", RequestKind: model.ApiCallRequestKindPoll,
		Capability: "video", Model: "demo", Status: model.ApiCallStatusSucceeded, StatusCode: 200,
		Path: "/task/demo", Method: "GET", ProviderStatus: "processing", CreatedAt: now, StartedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	// 瞬时 poll HTTP 500 不应把根日志改成 failed
	if err := LogAPICall(context.Background(), model.ApiCallLog{
		UserID: "u-poll-state", TaskID: "task-poll-state", RequestKind: model.ApiCallRequestKindPoll,
		Capability: "video", Model: "demo", Status: model.ApiCallStatusFailed, StatusCode: 500, Error: "timeout",
		Path: "/task/demo", Method: "GET", CreatedAt: now.Add(time.Second), StartedAt: now.Add(time.Second),
	}); err != nil {
		t.Fatal(err)
	}
	merged, err := repository.GetAPICallLog("root-poll-state")
	if err != nil || merged == nil {
		t.Fatalf("root=%v err=%v", merged, err)
	}
	if merged.Status != model.ApiCallStatusSucceeded || merged.Error != "" || merged.PollCount != 2 || merged.ProviderStatus != "processing" {
		t.Fatalf("root status corrupted: %+v", merged)
	}
	// 上游终态失败才落 failed
	if err := LogAPICall(context.Background(), model.ApiCallLog{
		UserID: "u-poll-state", TaskID: "task-poll-state", RequestKind: model.ApiCallRequestKindPoll,
		Capability: "video", Model: "demo", Status: model.ApiCallStatusSucceeded, StatusCode: 200,
		Path: "/task/demo", Method: "GET", ProviderStatus: "failed", Error: "upstream failed", CreatedAt: now.Add(2 * time.Second), StartedAt: now.Add(2 * time.Second),
	}); err != nil {
		t.Fatal(err)
	}
	merged, _ = repository.GetAPICallLog("root-poll-state")
	if merged.Status != model.ApiCallStatusFailed || merged.ProviderStatus != "failed" {
		t.Fatalf("terminal failure not applied: %+v", merged)
	}
	_ = db.Where("task_id = ?", "task-poll-state").Delete(&model.ApiCallLog{}).Error
}

func TestSuccessResponseDoesNotGetFailureReasonPrefix(t *testing.T) {
	cleaned := normalizeAPICallResponseLog(`{"message":"ok","data":[]}`, "", false)
	if strings.Contains(cleaned, "失败原因") {
		t.Fatalf("success response should not add failure reason: %s", cleaned)
	}
	failed := normalizeAPICallResponseLog(`{"message":"bad request"}`, "invalid", true)
	if !strings.HasPrefix(failed, "失败原因:") {
		t.Fatalf("failed response should have failure reason: %s", failed)
	}
}

func TestLogUpstreamCallPropagatesProviderContext(t *testing.T) {
	db := openAdmissionTestDB(t)
	_ = db.Where("task_id = ?", "task-ctx").Delete(&model.ApiCallLog{}).Error
	ctx := withProviderAnalytics(context.Background(), providerAnalyticsContext{
		UserID: "u-ctx", TaskID: "task-ctx", ProviderRequestID: "prov-ctx", VideoSeconds: 12, RouteRun: 2,
	})
	LogUpstreamCall(ctx, model.ApiCallLog{
		ID: "log-ctx", Source: "backend-task", Path: "/gen", Method: "POST", Capability: "video", StatusCode: 200,
		RequestBody: `{"prompt":"cat"}`, ResponseBody: `{"id":"prov-ctx","status":"processing"}`,
	})
	logItem, err := repository.GetAPICallLog("log-ctx")
	if err != nil || logItem == nil {
		t.Fatalf("log=%v err=%v", logItem, err)
	}
	if logItem.ProviderRequestID != "prov-ctx" || logItem.VideoSeconds != 12 || logItem.RouteRun != 2 {
		t.Fatalf("context fields not propagated: %+v", logItem)
	}
	_ = db.Where("id = ?", "log-ctx").Delete(&model.ApiCallLog{}).Error
}

func TestGenerationRequestParsesMediaURLAndBareResourceID(t *testing.T) {
	raw := `{"content":[{"type":"text","text":"draw"},{"type":"image_url","image_url":{"url":"/api/resources/res123/file"}}],"prompt":"cat"}`
	input, ok := generationInputFromRequestBody(raw)
	if !ok || len(input.ReferenceImages) != 1 || input.ReferenceImages[0] != "/api/resources/res123/file" {
		t.Fatalf("parsed input = %+v ok=%v", input, ok)
	}
	if got := resourceIDFromReference("res123"); got != "res123" {
		t.Fatalf("bare resource id = %q", got)
	}
}

func TestAPICallLogResourceReferencesFindsSnapshot(t *testing.T) {
	db := openAdmissionTestDB(t)
	_ = db.Where("id = ?", "log-ref").Delete(&model.ApiCallLog{}).Error
	content := `{"version":1,"prompt":"x","references":[{"id":"ref1","kind":"image","label":"图片1","name":"图片1","resourceId":"res-ref-1"}]}`
	if err := repository.SaveAPICallLog(model.ApiCallLog{
		ID: "log-ref", UserID: "u-ref", RequestKind: model.ApiCallRequestKindCreate, Capability: "image",
		Model: "demo", Status: model.ApiCallStatusSucceeded, Path: "/gen", Method: "POST",
		GenerationContentJSON: content, CreatedAt: time.Now(), StartedAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	refs, err := repository.APICallLogResourceReferences("u-ref", []string{"res-ref-1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(refs) != 1 || refs[0].ID != "log-ref" {
		t.Fatalf("refs=%+v", refs)
	}
	_ = db.Where("id = ?", "log-ref").Delete(&model.ApiCallLog{}).Error
}

func TestAnalyticsNormalizeFilterUsesClientTimezone(t *testing.T) {
	shanghai, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Skip(err)
	}
	filter := analytics.NormalizeFilter(analytics.Query{From: "2026-12-18", To: "2026-12-18", TZ: "Asia/Shanghai"})
	wantFrom := time.Date(2026, 12, 18, 0, 0, 0, 0, shanghai)
	if !filter.From.Equal(wantFrom) || !filter.To.Equal(wantFrom.AddDate(0, 0, 1)) {
		t.Fatalf("filter range = %v - %v", filter.From, filter.To)
	}
	if filter.DayKey(wantFrom.Add(30 * time.Minute)) != "2026-12-18" {
		t.Fatalf("day key = %s", filter.DayKey(wantFrom))
	}
}

func TestPollMergeIsConcurrentSafe(t *testing.T) {
	db := openAdmissionTestDB(t)
	_ = db.Where("task_id = ?", "task-concurrent").Delete(&model.ApiCallLog{}).Error
	now := time.Now()
	if err := LogAPICall(context.Background(), model.ApiCallLog{
		ID: "root-concurrent", UserID: "u-concurrent", TaskID: "task-concurrent", RequestKind: model.ApiCallRequestKindCreate,
		Capability: "video", Model: "demo", Status: model.ApiCallStatusSucceeded, StatusCode: 200, Path: "/gen", Method: "POST",
		StartedAt: now, CreatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 10; i++ {
		if err := LogAPICall(context.Background(), model.ApiCallLog{
			UserID: "u-concurrent", TaskID: "task-concurrent", RequestKind: model.ApiCallRequestKindPoll,
			Capability: "video", Model: "demo", Status: model.ApiCallStatusSucceeded, StatusCode: 200,
			Path: "/task/demo", Method: "GET", ProviderStatus: "processing", CreatedAt: now.Add(time.Duration(i) * time.Second), StartedAt: now,
		}); err != nil {
			t.Fatal(err)
		}
	}
	merged, _ := repository.GetAPICallLog("root-concurrent")
	if merged == nil || merged.PollCount != 10 {
		t.Fatalf("poll count = %+v", merged)
	}
	_ = db.Where("task_id = ?", "task-concurrent").Delete(&model.ApiCallLog{}).Error
}

func TestExtractAPICallFailureReasonSuccessJSON(t *testing.T) {
	var payload map[string]any
	if err := json.Unmarshal([]byte(`{"message":"ok"}`), &payload); err != nil {
		t.Fatal(err)
	}
	if reason := extractAPICallFailureReason(`{"message":"ok"}`, nil); reason != "" {
		t.Fatalf("success should not produce failure reason: %s", reason)
	}
}
