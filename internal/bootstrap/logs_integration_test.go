package bootstrap

import (
	"context"
	adminapp "mfncanvas/internal/modules/admin/application"
	"mfncanvas/internal/modules/analytics"
	logsapp "mfncanvas/internal/modules/logs/application"
	logssvc "mfncanvas/internal/modules/logs/service"
	storagesvc "mfncanvas/internal/modules/storage/service"
	userprincipal "mfncanvas/internal/shared/userprincipal"

	logsrepository "mfncanvas/internal/modules/logs/repository"

	usersdto "mfncanvas/internal/modules/users/dto"

	logsdto "mfncanvas/internal/modules/logs/dto"
	logsmodel "mfncanvas/internal/modules/logs/model"
	"testing"
	"time"
	_ "time/tzdata"
)

func TestLogAPICallMergesPollIntoCreateRoot(t *testing.T) {
	store := openTestStore(t)
	env := newBootstrapTestEnv(t, store)

	db := openAdmissionTestDB(store, t)
	if err := db.Where("task_id = ?", "task-merge").Delete(&logsmodel.ApiCallLog{}).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	root := logsdto.ApiCallLog{
		ID: "root-merge", UserID: "u-merge", TaskID: "task-merge", RequestKind: logsdto.ApiCallRequestKindCreate,
		Capability: "video", Model: "demo", Status: logsdto.ApiCallStatusSucceeded, Path: "/gen", Method: "POST",
		StartedAt: now.Add(-5 * time.Second), CreatedAt: now.Add(-5 * time.Second),
	}
	if err := env.logs.LogAPICall(store, context.Background(), root); err != nil {
		t.Fatal(err)
	}
	poll := logsdto.ApiCallLog{
		UserID: "u-merge", TaskID: "task-merge", RequestKind: logsdto.ApiCallRequestKindPoll,
		Capability: "video", Model: "demo", Status: logsdto.ApiCallStatusSucceeded, StatusCode: 200,
		Path: "/task/demo", Method: "GET", ProviderRequestID: "prov-1", ProviderStatus: "succeeded", MediaCount: 1,
		InputTokens: 10, OutputTokens: 20, UsageAvailable: true,
		CreatedAt: now, StartedAt: now,
	}
	if err := env.logs.LogAPICall(store, context.Background(), poll); err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := db.Model(&logsmodel.ApiCallLog{}).Where("task_id = ?", "task-merge").Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("poll should merge into root, rows=%d", count)
	}
	merged, err := logsrepository.NewStore(store).GetAPICallLog("root-merge")
	if err != nil || merged == nil {
		t.Fatalf("root=%v err=%v", merged, err)
	}
	if merged.PollCount != 1 || merged.ProviderStatus != "succeeded" || merged.OutputTokens != 20 || !merged.UsageAvailable || merged.MediaCount != 1 || merged.ProviderRequestID != "prov-1" {
		t.Fatalf("merged root = %+v", merged)
	}
	if merged.DurationMs < 5000 {
		t.Fatalf("duration should extend to poll time, got %d", merged.DurationMs)
	}
	_ = db.Where("task_id = ?", "task-merge").Delete(&logsmodel.ApiCallLog{}).Error
}

func TestAdminAPICallLogsHidesBodiesAndCSVExports(t *testing.T) {
	store := openTestStore(t)
	env := newBootstrapTestEnv(t, store)

	actor := admissionTestActor(store, t)
	db := openAdmissionTestDB(store, t)
	if err := db.Where("user_id = ?", actor.ID).Delete(&logsmodel.ApiCallLog{}).Error; err != nil {
		t.Fatal(err)
	}
	// 分析查询按 UTC 日期边界解析，测试写入口径必须同为 UTC，避免本地午夜附近跨日误判。
	now := time.Now().UTC()
	if err := env.logs.LogAPICall(store, context.Background(), logsdto.ApiCallLog{
		ID: "list-log", UserID: actor.ID, Source: "backend-task", RequestKind: logsdto.ApiCallRequestKindCreate,
		Capability: "image", Model: "demo", Status: logsdto.ApiCallStatusSucceeded, StatusCode: 200,
		Path: "/gen", Method: "POST", RequestBody: `{"prompt":"lake"}`, ResponseBody: `{"ok":true}`, CreatedAt: now, StartedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	adminAPILogs := adminapp.NewAPILogs(store, nil, nil)
	adminActor := userprincipal.Actor{ID: actor.ID, Role: string(actor.Role)}
	page, err := adminAPILogs.AdminAPICallLogs(context.Background(), adminActor, adminapp.APICallLogQuery{AnalyticsQuery: adminapp.AnalyticsQuery{From: now.Add(-time.Hour).Format(time.DateOnly), To: now.Add(time.Hour).Format(time.DateOnly)}})
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 1 || len(page.Logs) != 1 {
		t.Fatalf("page=%+v", page)
	}
	if page.Logs[0].RequestBody != "" || page.Logs[0].ResponseBody != "" {
		t.Fatalf("list should hide bodies: %+v", page.Logs[0])
	}
	detail, err := adminAPILogs.AdminAPICallLog(context.Background(), adminActor, "list-log")
	if err != nil || detail == nil {
		t.Fatalf("detail=%v err=%v", detail, err)
	}
	if detail.RequestBody == "" || detail.ResponseBody == "" {
		t.Fatalf("detail should include bodies: %+v", detail)
	}
	csvData, err := adminAPILogs.AdminAPICallLogsCSV(context.Background(), adminActor, adminapp.APICallLogQuery{AnalyticsQuery: adminapp.AnalyticsQuery{From: now.Add(-time.Hour).Format(time.DateOnly), To: now.Add(time.Hour).Format(time.DateOnly)}})
	if err != nil {
		t.Fatal(err)
	}
	if len(csvData) < 3 || string(csvData[:3]) != "\xEF\xBB\xBF" {
		t.Fatalf("csv should start with BOM")
	}
	_ = db.Where("user_id = ?", actor.ID).Delete(&logsmodel.ApiCallLog{}).Error
}

func TestAdminAnalyticsEmptyRangeHasNoSuccessRate(t *testing.T) {
	store := openTestStore(t)

	actor := admissionTestActor(store, t)
	overview, err := newAnalyticsService(store).AdminAnalytics(context.Background(), usersdto.Actor{ID: actor.ID, Role: string(actor.Role)}, analytics.Query{})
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
	store := openTestStore(t)
	env := newBootstrapTestEnv(t, store)

	db := openAdmissionTestDB(store, t)
	_ = db.Where("task_id = ?", "task-poll-state").Delete(&logsmodel.ApiCallLog{}).Error
	now := time.Now()
	if err := env.logs.LogAPICall(store, context.Background(), logsdto.ApiCallLog{
		ID: "root-poll-state", UserID: "u-poll-state", TaskID: "task-poll-state", RequestKind: logsdto.ApiCallRequestKindCreate,
		Capability: "video", Model: "demo", Status: logsdto.ApiCallStatusSucceeded, StatusCode: 200, Path: "/gen", Method: "POST",
		StartedAt: now.Add(-5 * time.Second), CreatedAt: now.Add(-5 * time.Second),
	}); err != nil {
		t.Fatal(err)
	}
	// processing 的 HTTP 200 轮询不能把根日志标失败/成功，且保持根状态不变
	if err := env.logs.LogAPICall(store, context.Background(), logsdto.ApiCallLog{
		UserID: "u-poll-state", TaskID: "task-poll-state", RequestKind: logsdto.ApiCallRequestKindPoll,
		Capability: "video", Model: "demo", Status: logsdto.ApiCallStatusSucceeded, StatusCode: 200,
		Path: "/task/demo", Method: "GET", ProviderStatus: "processing", CreatedAt: now, StartedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	// 瞬时 poll HTTP 500 不应把根日志改成 failed
	if err := env.logs.LogAPICall(store, context.Background(), logsdto.ApiCallLog{
		UserID: "u-poll-state", TaskID: "task-poll-state", RequestKind: logsdto.ApiCallRequestKindPoll,
		Capability: "video", Model: "demo", Status: logsdto.ApiCallStatusFailed, StatusCode: 500, Error: "timeout",
		Path: "/task/demo", Method: "GET", CreatedAt: now.Add(time.Second), StartedAt: now.Add(time.Second),
	}); err != nil {
		t.Fatal(err)
	}
	merged, err := logsrepository.NewStore(store).GetAPICallLog("root-poll-state")
	if err != nil || merged == nil {
		t.Fatalf("root=%v err=%v", merged, err)
	}
	if merged.Status != logsdto.ApiCallStatusSucceeded || merged.Error != "" || merged.PollCount != 2 || merged.ProviderStatus != "processing" {
		t.Fatalf("root status corrupted: %+v", merged)
	}
	// 上游终态失败才落 failed
	if err := env.logs.LogAPICall(store, context.Background(), logsdto.ApiCallLog{
		UserID: "u-poll-state", TaskID: "task-poll-state", RequestKind: logsdto.ApiCallRequestKindPoll,
		Capability: "video", Model: "demo", Status: logsdto.ApiCallStatusSucceeded, StatusCode: 200,
		Path: "/task/demo", Method: "GET", ProviderStatus: "failed", Error: "upstream failed", CreatedAt: now.Add(2 * time.Second), StartedAt: now.Add(2 * time.Second),
	}); err != nil {
		t.Fatal(err)
	}
	merged, _ = logsrepository.NewStore(store).GetAPICallLog("root-poll-state")
	if merged.Status != logsdto.ApiCallStatusFailed || merged.ProviderStatus != "failed" {
		t.Fatalf("terminal failure not applied: %+v", merged)
	}
	_ = db.Where("task_id = ?", "task-poll-state").Delete(&logsmodel.ApiCallLog{}).Error
}

func TestLogUpstreamCallPropagatesProviderContext(t *testing.T) {
	store := openTestStore(t)

	db := openAdmissionTestDB(store, t)
	_ = db.Where("task_id = ?", "task-ctx").Delete(&logsmodel.ApiCallLog{}).Error
	ctx := logsapp.WithProviderAnalytics(context.Background(), logssvc.ProviderAnalyticsContext{
		UserID: "u-ctx", TaskID: "task-ctx", ProviderRequestID: "prov-ctx", VideoSeconds: 12, RouteRun: 2,
	})
	newBootstrapTestEnv(t, store).logs.LogUpstreamCall(ctx, logsdto.ApiCallLog{
		ID: "log-ctx", Source: "backend-task", Path: "/gen", Method: "POST", Capability: "video", StatusCode: 200,
		RequestBody: `{"prompt":"cat"}`, ResponseBody: `{"id":"prov-ctx","status":"processing"}`,
	})
	logItem, err := logsrepository.NewStore(store).GetAPICallLog("log-ctx")
	if err != nil || logItem == nil {
		t.Fatalf("log=%v err=%v", logItem, err)
	}
	if logItem.ProviderRequestID != "prov-ctx" || logItem.VideoSeconds != 12 || logItem.RouteRun != 2 {
		t.Fatalf("context fields not propagated: %+v", logItem)
	}
	_ = db.Where("id = ?", "log-ctx").Delete(&logsmodel.ApiCallLog{}).Error
}

func TestGenerationRequestParsesMediaURLAndBareResourceID(t *testing.T) {
	raw := `{"content":[{"type":"text","text":"draw"},{"type":"image_url","image_url":{"url":"/api/resources/res123/file"}}],"prompt":"cat"}`
	input, ok := logssvc.GenerationInputFromRequestBody(raw)
	if !ok || len(input.ReferenceImages) != 1 || input.ReferenceImages[0] != "/api/resources/res123/file" {
		t.Fatalf("parsed input = %+v ok=%v", input, ok)
	}
	if got := storagesvc.ResourceIDFromLogReference("res123"); got != "res123" {
		t.Fatalf("bare resource id = %q", got)
	}
}

func TestAPICallLogResourceReferencesFindsSnapshot(t *testing.T) {
	store := openTestStore(t)

	db := openAdmissionTestDB(store, t)
	_ = db.Where("id = ?", "log-ref").Delete(&logsmodel.ApiCallLog{}).Error
	content := `{"version":1,"prompt":"x","references":[{"id":"ref1","kind":"image","label":"图片1","name":"图片1","resourceId":"res-ref-1"}]}`
	if err := logsrepository.NewStore(store).SaveAPICallLog(logsdto.ApiCallLog{
		ID: "log-ref", UserID: "u-ref", RequestKind: logsdto.ApiCallRequestKindCreate, Capability: "image",
		Model: "demo", Status: logsdto.ApiCallStatusSucceeded, Path: "/gen", Method: "POST",
		GenerationContentJSON: content, CreatedAt: time.Now(), StartedAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	refs, err := logsrepository.NewStore(store).APICallLogResourceReferences("u-ref", []string{"res-ref-1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(refs) != 1 || refs[0].ID != "log-ref" {
		t.Fatalf("refs=%+v", refs)
	}
	_ = db.Where("id = ?", "log-ref").Delete(&logsmodel.ApiCallLog{}).Error
}

func TestAnalyticsNormalizeFilterUsesClientTimezone(t *testing.T) {
	shanghai, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatalf("load Asia/Shanghai timezone: %v", err)
	}
	filter := analytics.NormalizeFilter(analytics.Query{From: "2026-12-18", To: "2026-12-18", TZ: "Asia/Shanghai"})
	wantFrom := time.Date(2026, 12, 18, 0, 0, 0, 0, shanghai)
	if !filter.From.Equal(wantFrom) || !filter.To.Equal(wantFrom.AddDate(0, 0, 1)) {
		t.Fatalf("filter range = %v - %v", filter.From, filter.To)
	}
	if filter.DayKey(wantFrom.Add(30*time.Minute)) != "2026-12-18" {
		t.Fatalf("day key = %s", filter.DayKey(wantFrom))
	}
}

func TestPollMergeIsConcurrentSafe(t *testing.T) {
	store := openTestStore(t)
	env := newBootstrapTestEnv(t, store)

	db := openAdmissionTestDB(store, t)
	_ = db.Where("task_id = ?", "task-concurrent").Delete(&logsmodel.ApiCallLog{}).Error
	now := time.Now()
	if err := env.logs.LogAPICall(store, context.Background(), logsdto.ApiCallLog{
		ID: "root-concurrent", UserID: "u-concurrent", TaskID: "task-concurrent", RequestKind: logsdto.ApiCallRequestKindCreate,
		Capability: "video", Model: "demo", Status: logsdto.ApiCallStatusSucceeded, StatusCode: 200, Path: "/gen", Method: "POST",
		StartedAt: now, CreatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 10; i++ {
		if err := env.logs.LogAPICall(store, context.Background(), logsdto.ApiCallLog{
			UserID: "u-concurrent", TaskID: "task-concurrent", RequestKind: logsdto.ApiCallRequestKindPoll,
			Capability: "video", Model: "demo", Status: logsdto.ApiCallStatusSucceeded, StatusCode: 200,
			Path: "/task/demo", Method: "GET", ProviderStatus: "processing", CreatedAt: now.Add(time.Duration(i) * time.Second), StartedAt: now,
		}); err != nil {
			t.Fatal(err)
		}
	}
	merged, _ := logsrepository.NewStore(store).GetAPICallLog("root-concurrent")
	if merged == nil || merged.PollCount != 10 {
		t.Fatalf("poll count = %+v", merged)
	}
	_ = db.Where("task_id = ?", "task-concurrent").Delete(&logsmodel.ApiCallLog{}).Error
}

func TestLogAPICallDoesNotInferBillableFromSource(t *testing.T) {
	store := openTestStore(t)
	env := newBootstrapTestEnv(t, store)

	db := openAdmissionTestDB(store, t)
	id := "log-no-auto-billable"
	_ = db.Where("id = ?", id).Delete(&logsmodel.ApiCallLog{}).Error
	now := time.Now()
	if err := env.logs.LogAPICall(store, context.Background(), logsdto.ApiCallLog{
		ID: id, UserID: "u-billable", Source: "backend-task", RequestKind: logsdto.ApiCallRequestKindCreate,
		Capability: "image", Model: "demo", Status: logsdto.ApiCallStatusSucceeded, StatusCode: 200,
		Path: "/gen", Method: "POST", Billable: false, CreatedAt: now, StartedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	stored, err := logsrepository.NewStore(store).GetAPICallLog(id)
	if err != nil || stored == nil {
		t.Fatalf("stored=%v err=%v", stored, err)
	}
	if stored.Billable {
		t.Fatalf("svc.LogAPICall must not auto-toggle Billable based on Source: %+v", stored)
	}
	_ = db.Where("id = ?", id).Delete(&logsmodel.ApiCallLog{}).Error
}
