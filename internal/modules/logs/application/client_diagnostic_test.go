package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	logsdto "mfncanvas/internal/modules/logs/dto"
	logsmodel "mfncanvas/internal/modules/logs/model"
	logssvc "mfncanvas/internal/modules/logs/service"
	audit "mfncanvas/internal/platform/audit"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/testutil/testdb"
)

func TestClientDiagnosticSanitizationTruncationAnd64KiBLimit(t *testing.T) {
	db := testdb.OpenTestDB(t)
	svc := New(db, Deps{})
	ctx := context.Background()

	user := Actor{
		ID:       "user-diag-" + strings.Repeat("a", 80), // 超出 64 列宽，验证安全截断防 SQLSTATE 22001
		Username: "alice_" + strings.Repeat("名", 140),    // 超出 128 列宽
		Role:     "user",
	}
	admin := Actor{ID: "admin-1", Username: "root", Role: "admin"}

	// 构造 320 条事件（超出 300 上限）并掺入敏感凭据、URL query 与超长 detail。
	events := make([]logsdto.ClientDiagnosticEvent, 0, 320)
	for i := 0; i < 319; i++ {
		events = append(events, logsdto.ClientDiagnosticEvent{
			ID:       "ev-info",
			Level:    "info",
			Category: "sync",
			Message:  "ok",
			Detail:   "info-" + strings.Repeat("x", 20),
		})
	}
	longDetail := "Request https://cdn.example.com/file.png?X-Amz-Signature=topsecret&token=abc123 " +
		"failed with Authorization: Bearer sk-live-999999 token=tok_888 secret=sec_777 apiKey=ak_666 " +
		"/api/v1/files?sig=priv999 " + strings.Repeat("堆栈", 900)
	events = append(events, logsdto.ClientDiagnosticEvent{
		ID:         "ev-err-last",
		Timestamp:  time.Now().UTC().Format(time.RFC3339),
		Level:      "error",
		Category:   "request",
		Code:       "HTTP_502",
		Message:    "Failed GET https://api.example.com/v1/canvas?token=leak123 Bearer eyJabc123\nsecond line",
		Route:      "/canvas/proj-1?token=routeSecret#frag",
		HTTPStatus: 502,
		DurationMs: 4210,
		RequestID:  "req-diag-1",
		ProjectID:  "proj-1",
		NodeID:     "node-9",
		Detail:     longDetail,
	})

	created, err := svc.CreateClientDiagnosticReport(ctx, user, logsdto.CreateClientDiagnosticReportRequest{
		ProjectID: "proj-" + strings.Repeat("p", 80),
		Route:     "https://app.example.com/canvas/proj-1/?token=shouldStrip&secret=abc#hash",
		Summary:   "同步失败 Bearer secretToken123 secret=rawSecret " + strings.Repeat("长", 300),
		UserAgent: "Mozilla/5.0 " + strings.Repeat("U", 600),
		Context: map[string]any{
			"authorization": "Bearer must-redact",
			"apiKey":        "ak-must-redact",
			"nested": map[string]any{
				"secret": "nested-secret",
				"url":    "https://oss.example.com/a.mp4?X-Amz-Credential=cred&sig=123",
			},
			"release": "v5.1.0",
		},
		Events: events,
	})
	if err != nil {
		t.Fatalf("CreateClientDiagnosticReport failed: %v", err)
	}
	if created.ID == "" || len(created.Fingerprint) != 16 || created.CreatedAt.IsZero() {
		t.Fatalf("unexpected created result: %+v", created)
	}

	detail, err := svc.GetClientDiagnosticReport(ctx, admin, created.ID)
	if err != nil {
		t.Fatalf("GetClientDiagnosticReport failed: %v", err)
	}
	if detail.Route != "/canvas/proj-1" {
		t.Fatalf("normalized route = %q, want /canvas/proj-1", detail.Route)
	}
	if detail.ErrorCount != 1 {
		t.Fatalf("errorCount = %d, want 1", detail.ErrorCount)
	}
	if len(detail.Payload.Events) > logssvc.MaxClientDiagnosticEvents {
		t.Fatalf("events count = %d, want <= %d", len(detail.Payload.Events), logssvc.MaxClientDiagnosticEvents)
	}
	if utf8.RuneCountInString(detail.Summary) > 255 || utf8.RuneCountInString(detail.UserAgent) > 512 {
		t.Fatalf("scalar columns not truncated: summary=%d ua=%d", utf8.RuneCountInString(detail.Summary), utf8.RuneCountInString(detail.UserAgent))
	}

	// 验证所有敏感片段已被二次脱敏，且 detail 被截断至 <= 1500 runes。
	rawAll, _ := json.Marshal(detail)
	rawStr := string(rawAll)
	for _, leak := range []string{"topsecret", "abc123", "sk-live-999999", "tok_888", "sec_777", "ak_666", "priv999", "leak123", "eyJabc123", "routeSecret", "shouldStrip", "secretToken123", "rawSecret", "must-redact", "nested-secret", "X-Amz-Credential"} {
		if strings.Contains(rawStr, leak) {
			t.Fatalf("sanitized detail leaked sensitive token %q", leak)
		}
	}
	lastEvent := detail.Payload.Events[len(detail.Payload.Events)-1]
	if lastEvent.ID != "ev-err-last" {
		t.Fatalf("expected newest error event to be retained, got %q", lastEvent.ID)
	}
	if lastEvent.Route != "/canvas/proj-1" {
		t.Fatalf("event route = %q, want /canvas/proj-1", lastEvent.Route)
	}
	if utf8.RuneCountInString(lastEvent.Detail) > logssvc.MaxClientDiagnosticDetailRunes {
		t.Fatalf("event detail runes = %d, want <= %d", utf8.RuneCountInString(lastEvent.Detail), logssvc.MaxClientDiagnosticDetailRunes)
	}
	if detail.Payload.Context["authorization"] != "[REDACTED]" || detail.Payload.Context["apiKey"] != "[REDACTED]" || detail.Payload.Context["release"] != "v5.1.0" {
		t.Fatalf("unexpected sanitized context: %+v", detail.Payload.Context)
	}

	// 验证 64 KiB 硬上限：先裁剪旧 info 事件并保留 error 事件。
	oversizedInfoEvents := make([]logsdto.ClientDiagnosticEvent, 0, 120)
	for i := 0; i < 115; i++ {
		oversizedInfoEvents = append(oversizedInfoEvents, logsdto.ClientDiagnosticEvent{
			ID:      "old-info",
			Level:   "info",
			Message: "verbose info " + strings.Repeat("i", 100),
			Detail:  strings.Repeat("D", 900),
		})
	}
	oversizedInfoEvents = append(oversizedInfoEvents, logsdto.ClientDiagnosticEvent{
		ID:       "critical-err",
		Level:    "error",
		Category: "canvas",
		Code:     "RENDER_CRASH",
		Message:  "Node crash",
		Detail:   strings.Repeat("E", 900),
	})
	recInfoTrim := logssvc.BuildClientDiagnosticReport("u1", "u1", logsdto.CreateClientDiagnosticReportRequest{
		Route:  "/canvas/p2",
		Events: oversizedInfoEvents,
	}, time.Now().UTC())
	if len(recInfoTrim.PayloadJSON) > logssvc.MaxClientDiagnosticPayloadBytes {
		t.Fatalf("payload_json len = %d > 64 KiB", len(recInfoTrim.PayloadJSON))
	}
	decodedInfoTrim := logssvc.DecodeClientDiagnosticPayload(recInfoTrim.PayloadJSON)
	hasCritical := false
	for _, ev := range decodedInfoTrim.Events {
		if ev.ID == "critical-err" {
			hasCritical = true
		}
	}
	if !hasCritical {
		t.Fatalf("expected error event to survive info-first trimming, got %d events", len(decodedInfoTrim.Events))
	}

	// 验证全部为大 error 事件超过 64 KiB 时丢弃头部陈旧事件、保留尾部最新事件，保证 <= 64 KiB。
	oversizedErrors := make([]logsdto.ClientDiagnosticEvent, 0, 100)
	for i := 0; i < 100; i++ {
		oversizedErrors = append(oversizedErrors, logsdto.ClientDiagnosticEvent{
			ID:       fmt.Sprintf("err-%03d", i),
			Level:    "error",
			Category: "runtime",
			Code:     "BOOM",
			Message:  "Crash",
			Detail:   strings.Repeat("Z", 1200),
		})
	}
	recErrTrim := logssvc.BuildClientDiagnosticReport("u1", "u1", logsdto.CreateClientDiagnosticReportRequest{
		Route:  "/canvas/p2",
		Events: oversizedErrors,
	}, time.Now().UTC())
	if len(recErrTrim.PayloadJSON) > logssvc.MaxClientDiagnosticPayloadBytes {
		t.Fatalf("error-only payload_json len = %d > 64 KiB", len(recErrTrim.PayloadJSON))
	}
	trimmedErrEvents := logssvc.DecodeClientDiagnosticPayload(recErrTrim.PayloadJSON).Events
	if len(trimmedErrEvents) == 0 {
		t.Fatal("expected latest tail error events to remain after head truncation")
	}
	if trimmedErrEvents[0].ID == "err-000" {
		t.Fatalf("expected oldest head event err-000 to be dropped, got first=%q", trimmedErrEvents[0].ID)
	}
	if trimmedErrEvents[len(trimmedErrEvents)-1].ID != "err-099" {
		t.Fatalf("expected newest tail event err-099 to be retained, got last=%q", trimmedErrEvents[len(trimmedErrEvents)-1].ID)
	}
}

func TestClientDiagnosticFingerprintAggregationFilteringAndCleanupAudit(t *testing.T) {
	db := testdb.OpenTestDB(t)
	svc := New(db, Deps{})
	ctx := context.Background()

	userA := Actor{ID: "u-a", Username: "alpha_100%", Role: "user"}
	userB := Actor{ID: "u-b", Username: "beta", Role: "user"}
	admin := Actor{ID: "admin-diag", Username: "ops", Role: "admin"}

	// 1. 确定性指纹：不同 query、不同堆栈二行 -> 同指纹；无 error 回退 warning；均无回退 summary。
	fp1 := logssvc.ComputeDiagnosticFingerprint("/canvas/p1?a=1", "sum1", []logsdto.ClientDiagnosticEvent{
		{Level: "info", Category: "sync", Message: "ignored"},
		{Level: "error", Category: "Canvas", Code: "ERR_NODE", Message: "Cannot read properties\nat line 10"},
	})
	fp2 := logssvc.ComputeDiagnosticFingerprint("/canvas/p1/?b=2", "sum2", []logsdto.ClientDiagnosticEvent{
		{Level: "error", Category: "canvas", Code: "ERR_NODE", Message: "Cannot read properties\nat line 99"},
	})
	if fp1 != fp2 || len(fp1) != 16 {
		t.Fatalf("expected deterministic 16-hex fingerprint: %q vs %q", fp1, fp2)
	}
	fpWarn := logssvc.ComputeDiagnosticFingerprint("/canvas/p1", "fallback", []logsdto.ClientDiagnosticEvent{
		{Level: "warning", Category: "sync", Code: "SLOW", Message: "Outbox stalled"},
	})
	fpSummary := logssvc.ComputeDiagnosticFingerprint("/canvas/p1", "Only summary", nil)
	if fpWarn == fp1 || fpSummary == fpWarn || len(fpSummary) != 16 {
		t.Fatalf("unexpected fallback fingerprints: err=%s warn=%s summary=%s", fp1, fpWarn, fpSummary)
	}

	// 2. 写入两条同指纹近期报告、一条同指纹 10 天前旧报告、一条不同指纹近期报告。
	r1, err := svc.CreateClientDiagnosticReport(ctx, userA, logsdto.CreateClientDiagnosticReportRequest{
		ProjectID: "proj-alpha",
		Route:     "/canvas/p1?x=1",
		Summary:   "节点崩溃 100%",
		Events: []logsdto.ClientDiagnosticEvent{
			{Level: "error", Category: "canvas", Code: "ERR_NODE", Message: "Cannot read properties\nstack A"},
		},
	})
	if err != nil {
		t.Fatalf("create r1: %v", err)
	}
	r2, err := svc.CreateClientDiagnosticReport(ctx, userB, logsdto.CreateClientDiagnosticReportRequest{
		ProjectID: "proj-alpha",
		Route:     "/canvas/p1?y=2",
		Summary:   "节点崩溃重试",
		Events: []logsdto.ClientDiagnosticEvent{
			{Level: "error", Category: "canvas", Code: "ERR_NODE", Message: "Cannot read properties\nstack B"},
		},
	})
	if err != nil {
		t.Fatalf("create r2: %v", err)
	}
	if r1.Fingerprint != r2.Fingerprint || r1.Fingerprint != fp1 {
		t.Fatalf("fingerprints mismatch: r1=%s r2=%s want=%s", r1.Fingerprint, r2.Fingerprint, fp1)
	}

	rOther, err := svc.CreateClientDiagnosticReport(ctx, userB, logsdto.CreateClientDiagnosticReportRequest{
		ProjectID: "proj-beta",
		Route:     "/workspace",
		Summary:   "其他告警",
		Events: []logsdto.ClientDiagnosticEvent{
			{Level: "warning", Category: "request", Code: "SLOW_API", Message: "Slow request"},
		},
	})
	if err != nil {
		t.Fatalf("create rOther: %v", err)
	}

	// 写入一条 10 天前同指纹旧记录，验证近 7 天聚合计数不计入且 7 天定时清理会清除它。
	oldRow := logsmodel.ClientDiagnosticReport{
		ID:          "diag_old_10d",
		UserID:      "u-old",
		Username:    "olduser",
		ProjectID:   "proj-alpha",
		Route:       "/canvas/p1",
		Fingerprint: fp1,
		Summary:     "10 天前旧故障",
		ErrorCount:  1,
		UserAgent:   "OldBrowser",
		PayloadJSON: `{"events":[]}`,
		CreatedAt:   time.Now().UTC().AddDate(0, 0, -10),
	}
	if err := db.Create(&oldRow).Error; err != nil {
		t.Fatalf("seed old report: %v", err)
	}

	// 3. 普通用户禁止访问管理端接口。
	if _, err := svc.ListClientDiagnosticReports(ctx, userA, logsdto.ClientDiagnosticReportFilter{}); err == nil {
		t.Fatal("expected non-admin list to be forbidden")
	}
	if _, err := svc.GetClientDiagnosticReport(ctx, userA, r1.ID); err == nil {
		t.Fatal("expected non-admin detail to be forbidden")
	}
	if _, err := svc.CleanupClientDiagnosticReports(ctx, userA, 7); err == nil {
		t.Fatal("expected non-admin cleanup to be forbidden")
	}

	// 4. 不存在详情返回 ReasonNotFound。
	_, err = svc.GetClientDiagnosticReport(ctx, admin, "diag_nonexistent")
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonNotFound {
		t.Fatalf("missing report err = %v, want ReasonNotFound", err)
	}

	// 5. 列表查询：校验近 7 天 sameFingerprintCount 聚合（2 vs 1），以及 fingerprint/keyword/projectId 筛选与 ILIKE 转义。
	page, err := svc.ListClientDiagnosticReports(ctx, admin, logsdto.ClientDiagnosticReportFilter{
		Page:     1,
		PageSize: 10,
	})
	if err != nil {
		t.Fatalf("list all: %v", err)
	}
	if page.Total != 4 || len(page.Items) != 4 {
		t.Fatalf("list total=%d len=%d, want 4", page.Total, len(page.Items))
	}
	countsByID := map[string]int64{}
	for _, item := range page.Items {
		countsByID[item.ID] = item.SameFingerprintCount
	}
	if countsByID[r1.ID] != 2 || countsByID[r2.ID] != 2 || countsByID[rOther.ID] != 1 {
		t.Fatalf("unexpected sameFingerprintCount map: %+v", countsByID)
	}

	byFP, err := svc.ListClientDiagnosticReports(ctx, admin, logsdto.ClientDiagnosticReportFilter{
		Fingerprint: fp1,
		ProjectID:   "proj-alpha",
	})
	if err != nil {
		t.Fatalf("list by fingerprint: %v", err)
	}
	if byFP.Total != 3 {
		t.Fatalf("fingerprint filter total = %d, want 3 (2 recent + 1 old)", byFP.Total)
	}

	// 验证 % 在 keyword ILIKE 中被安全转义，只匹配字面含 "100%" 的 r1，不误匹配其他行。
	byEscapedKeyword, err := svc.ListClientDiagnosticReports(ctx, admin, logsdto.ClientDiagnosticReportFilter{
		Keyword: "100%",
	})
	if err != nil {
		t.Fatalf("list by escaped keyword: %v", err)
	}
	if byEscapedKeyword.Total != 1 || byEscapedKeyword.Items[0].ID != r1.ID {
		t.Fatalf("escaped keyword filter got total=%d items=%+v, want only %s", byEscapedKeyword.Total, byEscapedKeyword.Items, r1.ID)
	}

	// 6. 定时 7 天清理：只删 10 天前记录，保留近 7 天 3 条。
	sysRemoved, err := svc.CleanupExpiredClientDiagnosticReportsSystem(ctx, 7)
	if err != nil {
		t.Fatalf("system cleanup failed: %v", err)
	}
	if sysRemoved != 1 {
		t.Fatalf("system cleanup removed = %d, want 1", sysRemoved)
	}

	// 7. 手动清理参数边界校验与审计日志验证。
	for _, invalidDays := range []int{-1, 366} {
		if _, err := svc.CleanupClientDiagnosticReports(ctx, admin, invalidDays); err == nil {
			t.Fatalf("expected retentionDays=%d to be rejected", invalidDays)
		}
	}
	manualRes, err := svc.CleanupClientDiagnosticReports(ctx, admin, 0)
	if err != nil {
		t.Fatalf("manual cleanup(0) failed: %v", err)
	}
	if manualRes.RetentionDays != 0 || manualRes.Removed != 3 {
		t.Fatalf("manual cleanup result = %+v, want retentionDays=0 removed=3", manualRes)
	}

	var auditRow audit.AdminAuditEvent
	if err := db.Where("action = ?", "client_diagnostic.cleanup").First(&auditRow).Error; err != nil {
		t.Fatalf("expected admin audit event for client_diagnostic.cleanup: %v", err)
	}
	if auditRow.ActorUserID != admin.ID || auditRow.TargetType != string(audit.TargetTypeClientDiagnosticReport) {
		t.Fatalf("unexpected audit event: %+v", auditRow)
	}
	if !audit.ValidTargetType(auditRow.TargetType) {
		t.Fatalf("audit target_type %q not in authoritative 23 enum", auditRow.TargetType)
	}
	if !strings.Contains(auditRow.MetadataJSON, `"removed":3`) {
		t.Fatalf("unexpected audit metadata: %s", auditRow.MetadataJSON)
	}
}

func TestRunClientDiagnosticCleanupLoopRunsImmediatelyPeriodicallyAndExitsOnCancel(t *testing.T) {
	db := testdb.OpenTestDB(t)
	svc := New(db, Deps{})

	now := time.Now().UTC()
	seed := []logsmodel.ClientDiagnosticReport{
		{
			ID:          "diag_worker_expired_1",
			UserID:      "u1",
			Username:    "u1",
			Route:       "/canvas/w1",
			Fingerprint: "0123456789abcdef",
			Summary:     "8天前旧报告",
			PayloadJSON: `{"events":[]}`,
			CreatedAt:   now.AddDate(0, 0, -8),
		},
		{
			ID:          "diag_worker_fresh_1",
			UserID:      "u1",
			Username:    "u1",
			Route:       "/canvas/w1",
			Fingerprint: "0123456789abcdef",
			Summary:     "近2天报告",
			PayloadJSON: `{"events":[]}`,
			CreatedAt:   now.AddDate(0, 0, -2),
		},
	}
	for i := range seed {
		if err := db.Create(&seed[i]).Error; err != nil {
			t.Fatalf("seed diagnostic %s: %v", seed[i].ID, err)
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- svc.runClientDiagnosticCleanupLoop(ctx, 25*time.Millisecond, logssvc.DefaultClientDiagnosticRetentionDays)
	}()

	// 1. 启动即清理第一条过期报告。
	deadline := time.Now().Add(2 * time.Second)
	for {
		var cnt int64
		if err := db.Model(&logsmodel.ClientDiagnosticReport{}).Where("id = ?", "diag_worker_expired_1").Count(&cnt).Error; err != nil {
			t.Fatalf("count expired_1: %v", err)
		}
		if cnt == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("initial cleanup run did not remove expired diagnostic report")
		}
		time.Sleep(10 * time.Millisecond)
	}

	// 2. 运行期内新增一条过期报告，验证 ticker 周期继续自动清理且不误删新鲜报告。
	if err := db.Create(&logsmodel.ClientDiagnosticReport{
		ID:          "diag_worker_expired_2",
		UserID:      "u2",
		Username:    "u2",
		Route:       "/canvas/w2",
		Fingerprint: "fedcba9876543210",
		Summary:     "9天前周期清理测试",
		PayloadJSON: `{"events":[]}`,
		CreatedAt:   now.AddDate(0, 0, -9),
	}).Error; err != nil {
		t.Fatalf("seed expired_2: %v", err)
	}
	deadline = time.Now().Add(2 * time.Second)
	for {
		var cnt int64
		if err := db.Model(&logsmodel.ClientDiagnosticReport{}).Where("id = ?", "diag_worker_expired_2").Count(&cnt).Error; err != nil {
			t.Fatalf("count expired_2: %v", err)
		}
		if cnt == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("periodic cleanup tick did not remove expired diagnostic report")
		}
		time.Sleep(10 * time.Millisecond)
	}

	var freshCount int64
	if err := db.Model(&logsmodel.ClientDiagnosticReport{}).Where("id = ?", "diag_worker_fresh_1").Count(&freshCount).Error; err != nil || freshCount != 1 {
		t.Fatalf("fresh diagnostic report must be retained, count=%d err=%v", freshCount, err)
	}

	// 3. 取消上下文后立即优雅退出返回 nil。
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("cleanup worker returned unexpected error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cleanup worker did not exit gracefully on ctx cancel")
	}
}
